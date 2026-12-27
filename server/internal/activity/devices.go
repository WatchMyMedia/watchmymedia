package activity

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"net/netip"
	"slices"
	"time"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/netguard"
)

// The devices people play on. A device's row is made when a play is asked
// for, and a play too short to keep leaves none behind, so a row can outlive
// every play it had. Only a device with a viewing still in the history is
// listed, and a row without one goes once it has not been seen for a while.

const (
	// devicesWindow is the period the list's figures are of, in days.
	devicesWindow = 30
	// deviceUnseen is how long a device with no play left in the history
	// keeps its row after it was last seen.
	deviceUnseen = 90 * 24 * time.Hour
	// addressesShown is how many of a device's addresses its page lists.
	addressesShown = 50
)

// webProduct is what the web app calls itself as a device. A browser that
// loses its storage comes back as a new one.
const webProduct = "WatchMyMedia Web"

// DeviceEntry is a device in the list of them.
type DeviceEntry struct {
	Device       Device    `json:"device"`
	User         UserRef   `json:"user" doc:"Whose it is."`
	FirstSeenAt  time.Time `json:"firstSeenAt"`
	LastPlayedAt time.Time `json:"lastPlayedAt" doc:"When its newest viewing in the history started."`
	LastIP       string    `json:"lastIp"`
	// Network is a plain string, so a kind added later can't break decoding.
	Network string `json:"network,omitempty" required:"false" doc:"The network lastIp is on: local (at home), tailnet or remote. Absent without an address."`
	// Near is the API's: a place is looked up as it is read.
	Near       string `json:"near,omitempty" required:"false" doc:"Roughly where lastIp is, the town as a rule, when it is away and the server looks addresses up."`
	Viewings   int64  `json:"viewings" doc:"Its viewings in the history, all of them."`
	Last30Days Played `json:"last30Days" doc:"How its plays of the last 30 days went."`
	// Browsers is set on a line that stands for several.
	Browsers []DeviceEntry `json:"browsers,omitempty" required:"false" nullable:"false" doc:"Set on a line that stands for a person's browsers of one name and kind, which each count as a device: those browsers, newest first. The line's own figures are theirs together, and its device is the newest of them."`
	// key is what a person's browsers are folded by, "" for any other device.
	key string
}

// DeviceAddress is an address a device played from.
type DeviceAddress struct {
	IP       string    `json:"ip"`
	Network  string    `json:"network,omitempty" required:"false" doc:"local (at home), tailnet or remote."`
	Near     string    `json:"near,omitempty" required:"false" doc:"Roughly where the address is, the town as a rule, when it is away and the server looks addresses up."`
	Viewings int64     `json:"viewings"`
	FirstAt  time.Time `json:"firstAt" doc:"When the first viewing from it started."`
	LastAt   time.Time `json:"lastAt" doc:"When the newest did."`
}

// DeviceDetail is a device's page.
type DeviceDetail struct {
	DeviceEntry
	Conversions Conversions     `json:"conversions" doc:"Why this device's plays of the last 30 days had their sound or picture converted."`
	Addresses   []DeviceAddress `json:"addresses" nullable:"false" doc:"The addresses its viewings in the history came from, newest first, the 50 newest."`
}

// deviceRows reads the devices that have a viewing in the history: every
// one for 0, or the one asked for.
func (t *Tracker) deviceRows(ctx context.Context, id int64) ([]DeviceEntry, error) {
	return readAll(ctx, t.db, func(rows *sql.Rows, e *DeviceEntry) error {
		var first, last, key string
		if err := rows.Scan(&e.Device.ID, &e.Device.Name, &e.Device.Product, &e.Device.Platform, &e.Device.Version, &key,
			&e.User.ID, &e.User.Name, &e.LastIP, &first, &last, &e.Viewings); err != nil {
			return err
		}
		e.FirstSeenAt, e.LastPlayedAt = db.ParseTime(first), db.ParseTime(last)
		if ip, err := netip.ParseAddr(e.LastIP); err == nil {
			e.Network = netguard.Classify(ip)
		}
		// A browser has the web app's name for itself, or none and a key made
		// from what it says it is.
		if e.Device.Product == webProduct || len(key) > 3 && key[:3] == "ua:" {
			e.key = fmt.Sprintf("%d\n%s\n%s", e.User.ID, e.Device.Name, e.Device.Platform)
		}
		return nil
	}, `
		SELECT d.id, d.name, d.product, d.platform, d.version, d.device_key, u.id, u.name, d.last_ip, d.first_seen_at, d.last, d.viewings
		FROM (SELECT d.*,
				(SELECT MAX(p.started_at) FROM plays p INDEXED BY plays_device_idx WHERE p.device_id = d.id AND p.group_latest = 1) AS last,
				(SELECT COUNT(*) FROM plays p INDEXED BY plays_device_idx WHERE p.device_id = d.id AND p.group_latest = 1) AS viewings
			FROM devices d WHERE ?1 IN (0, d.id)) d
		JOIN users u ON u.id = d.user_id
		WHERE d.last IS NOT NULL`, id)
}

// Devices lists every device with a viewing in the history, the one used
// last first, each with how its plays of the last 30 days went. A person's
// browsers of one name and kind stand on one line.
func (t *Tracker) Devices(ctx context.Context) ([]DeviceEntry, error) {
	if t.db == nil {
		return []DeviceEntry{}, nil
	}
	return cached(t, "devices", func() ([]DeviceEntry, error) { return t.devices(ctx) })
}

func (t *Tracker) devices(ctx context.Context) ([]DeviceEntry, error) {
	rows, err := t.deviceRows(ctx, 0)
	if err != nil {
		return nil, err
	}
	tallies := map[int64]*tally{}
	where, args := scope(StatsQuery{}, t.since(devicesWindow), "")
	err = t.eachPlayed(ctx, where, args, func(p *played) {
		if !p.device.Valid {
			return
		}
		d := tallies[p.device.Int64]
		if d == nil {
			d = &tally{}
			tallies[p.device.Int64] = d
		}
		d.add(p)
	})
	if err != nil {
		return nil, err
	}
	newest := func(a, b DeviceEntry) int {
		return cmp.Or(b.LastPlayedAt.Compare(a.LastPlayedAt), cmp.Compare(a.Device.ID, b.Device.ID))
	}
	slices.SortFunc(rows, newest)
	out := []DeviceEntry{}
	folds := map[string]int{}     // a fold's place in out
	folded := map[string]*tally{} // and its browsers' plays together
	for _, e := range rows {
		own := tallies[e.Device.ID]
		if own == nil {
			own = &tally{}
		}
		e.Last30Days = own.done()
		at, seen := folds[e.key]
		if e.key == "" || !seen {
			if e.key != "" {
				folds[e.key], folded[e.key] = len(out), own
			}
			out = append(out, e)
			continue
		}
		// The second of a kind makes the line one that stands for several.
		line := &out[at]
		if line.Browsers == nil {
			first := *line
			line.Browsers = []DeviceEntry{first}
			// Their plays together, apart from the first one's own.
			folded[e.key] = &tally{Played: folded[e.key].Played, starts: slices.Clone(folded[e.key].starts)}
		}
		line.Browsers = append(line.Browsers, e)
		sum := folded[e.key]
		sum.merge(own)
		line.Viewings += e.Viewings
		line.FirstSeenAt = minTime(line.FirstSeenAt, e.FirstSeenAt)
		line.Last30Days = sum.done()
	}
	return out, nil
}

// merge adds another tally's plays to this one's.
func (t *tally) merge(o *tally) {
	t.Viewings += o.Viewings
	t.PlayedMs += o.PlayedMs
	t.Original += o.Original
	t.Known += o.Known
	t.Troubled += o.Troubled
	t.WaitedMs += o.WaitedMs
	t.Starts += o.Starts
	t.starts = append(t.starts, o.starts...)
}

func minTime(a, b time.Time) time.Time {
	if b.Before(a) {
		return b
	}
	return a
}

// Device is one device's page: sql.ErrNoRows for one that has no viewing in
// the history, or isn't there.
func (t *Tracker) Device(ctx context.Context, id int64) (DeviceDetail, error) {
	d := DeviceDetail{Conversions: Conversions{Reasons: []ConversionReason{}}, Addresses: []DeviceAddress{}}
	if t.db == nil || id == 0 {
		return d, sql.ErrNoRows
	}
	rows, err := t.deviceRows(ctx, id)
	if err != nil {
		return d, err
	}
	if len(rows) == 0 {
		return d, sql.ErrNoRows
	}
	d.DeviceEntry = rows[0]
	var own tally
	where, args := scope(StatsQuery{}, t.since(devicesWindow), "")
	where, args = where+" AND p.device_id = ?", append(args, id)
	if err := t.eachPlayed(ctx, where, args, own.add); err != nil {
		return d, err
	}
	d.Last30Days = own.done()
	if d.Conversions, err = t.conversions(ctx, where, args); err != nil {
		return d, err
	}
	for i := range d.Conversions.Reasons {
		d.Conversions.Reasons[i].by = nil
	}
	addresses, err := readAll(ctx, t.db, func(rows *sql.Rows, a *DeviceAddress) error {
		var first, last string
		if err := rows.Scan(&a.IP, &a.Viewings, &first, &last); err != nil {
			return err
		}
		a.FirstAt, a.LastAt = db.ParseTime(first), db.ParseTime(last)
		if ip, err := netip.ParseAddr(a.IP); err == nil {
			a.Network = netguard.Classify(ip)
		}
		return nil
	}, `
		SELECT p.ip, COUNT(DISTINCT p.group_id), MIN(p.started_at), MAX(p.started_at)
		FROM plays p INDEXED BY plays_device_idx WHERE p.device_id = ? AND `+finished+` AND p.ip != ''
		GROUP BY p.ip ORDER BY 4 DESC LIMIT ?`, id, addressesShown)
	if err != nil {
		return d, err
	}
	d.Addresses = append(d.Addresses, addresses...)
	return d, nil
}

// AddressSeen is one person's device that played from an address.
type AddressSeen struct {
	User     UserRef   `json:"user"`
	Device   *Device   `json:"device,omitempty" required:"false" doc:"Absent when the device is gone."`
	Viewings int64     `json:"viewings"`
	LastAt   time.Time `json:"lastAt" doc:"When its newest viewing from the address started."`
}

// AddressDetail is an address plays came from: the kind of network it is
// on, and who played from it.
type AddressDetail struct {
	IP       string        `json:"ip"`
	Network  string        `json:"network" enum:"local,tailnet,remote" doc:"local (at home), tailnet or remote."`
	Viewings int64         `json:"viewings" doc:"The viewings in the history any part of which came from it; history's ip filter lists them."`
	FirstAt  time.Time     `json:"firstAt" doc:"When the first of them started."`
	LastAt   time.Time     `json:"lastAt" doc:"When the newest did."`
	Seen     []AddressSeen `json:"seen" nullable:"false" doc:"Each person's devices that played from it, the one that did last first; at most 50. A viewing that changed device there is on both lines."`
}

// Address is who played from an address, by the viewings still in the
// history: a viewing counts at each address any sitting of it came from, so
// one begun somewhere and finished at home is found at both. sql.ErrNoRows
// when none did.
func (t *Tracker) Address(ctx context.Context, ip netip.Addr) (AddressDetail, error) {
	ip = ip.Unmap()
	a := AddressDetail{IP: ip.String(), Network: netguard.Classify(ip), Seen: []AddressSeen{}}
	if t.db == nil || !ip.IsValid() {
		return a, sql.ErrNoRows
	}
	// A viewing that changed device at the address is on two lines and is
	// one viewing, so the total is counted apart from the lines.
	var first, last sql.NullString
	if err := t.db.QueryRowContext(ctx, `
		SELECT COUNT(DISTINCT p.group_id), MIN(p.started_at), MAX(p.started_at)
		FROM plays p INDEXED BY plays_ip_idx WHERE p.ip = ? AND `+finished, a.IP).Scan(&a.Viewings, &first, &last); err != nil {
		return a, err
	}
	if a.Viewings == 0 {
		return a, sql.ErrNoRows
	}
	a.FirstAt, a.LastAt = db.ParseTime(first.String), db.ParseTime(last.String)
	// The plays are read from the index alone, and a person and a device
	// are looked up once for each line. People whose accounts are gone are
	// told apart by the names their plays kept.
	seen, err := readAll(ctx, t.db, func(rows *sql.Rows, s *AddressSeen) error {
		var user, device sql.NullInt64
		var d Device
		var last string
		if err := rows.Scan(&user, &s.User.Name, &device, &d.Name, &d.Product, &d.Platform, &d.Version, &s.Viewings, &last); err != nil {
			return err
		}
		s.User.ID, s.LastAt = user.Int64, db.ParseTime(last)
		if d.ID = device.Int64; device.Valid {
			s.Device = &d
		}
		return nil
	}, `
		SELECT s.user_id, COALESCE(u.name, s.user_name), d.id, COALESCE(d.name, ''), COALESCE(d.product, ''), COALESCE(d.platform, ''), COALESCE(d.version, ''), s.viewings, s.last
		FROM (
			SELECT p.user_id, p.user_name, p.device_id, COUNT(DISTINCT p.group_id) AS viewings, MAX(p.started_at) AS last
			FROM plays p INDEXED BY plays_ip_idx WHERE p.ip = ? AND `+finished+`
			GROUP BY p.user_id, CASE WHEN p.user_id IS NULL THEN p.user_name END, p.device_id
		) s LEFT JOIN users u ON u.id = s.user_id LEFT JOIN devices d ON d.id = s.device_id
		ORDER BY s.last DESC, s.user_id, s.device_id LIMIT ?`, a.IP, addressesShown)
	if err != nil {
		return a, err
	}
	a.Seen = append(a.Seen, seen...)
	return a, nil
}

// tidyDevices deletes the devices no play in the history is of, once they
// have not been seen for deviceUnseen: a play too short to keep, or since
// deleted or trimmed, was all they had. It returns how many went.
func (t *Tracker) tidyDevices(ctx context.Context) (int64, error) {
	if t.db == nil {
		return 0, nil
	}
	res, err := t.db.ExecContext(ctx, `
		DELETE FROM devices WHERE last_seen_at < ?
			AND NOT EXISTS (SELECT 1 FROM plays p INDEXED BY plays_device_idx WHERE p.device_id = devices.id)`,
		db.FormatTime(t.now().Add(-deviceUnseen)))
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	if n > 0 {
		t.version.Add(1)
	}
	return n, nil
}
