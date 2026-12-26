package activity

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"slices"
	"time"

	"watchmymedia/server/internal/netguard"
)

// How plays went, rather than what was watched: how soon they started, how
// many viewings had trouble and where, and how busy the server was. Every
// figure is counted from the finished plays of the period, in one pass over
// an index that holds all it reads.

// PlaybackQuery picks the period and scope of the playback statistics.
type PlaybackQuery struct {
	Days      int // 0 is all time
	UserID    int64
	LibraryID int64
	// Server adds the server's own part: the most streams at once, what it
	// sent and which machines converted. It is everyone's, so only an admin
	// reading everyone's plays has it.
	Server bool
	// Visible counts only plays of what a person with limits can see.
	Visible *Visible
}

// Played is how a set of plays went.
type Played struct {
	Viewings int64 `json:"viewings" doc:"Viewings, each counted once however many sittings it took."`
	PlayedMs int64 `json:"playedMs" doc:"Time played, over every sitting."`
	Original int64 `json:"original" doc:"Of viewings, those sent as the file is: played directly, or only repackaged."`
	Known    int64 `json:"known" doc:"Of viewings, those whose waits are known: troubled is out of these."`
	Troubled int64 `json:"troubled" doc:"Of those, the viewings that waited long or often enough to have had trouble."`
	WaitedMs int64 `json:"waitedMs" doc:"How long the viewings waited in all, in the waits that count."`
	Starts   int64 `json:"starts" doc:"Sittings whose player timed the start: the two times below are of these."`
	// The two are absent with no start timed.
	StartMs     *int64 `json:"startMs,omitempty" required:"false" doc:"The typical time to the first picture: half the sittings started within it."`
	SlowStartMs *int64 `json:"slowStartMs,omitempty" required:"false" doc:"What nine sittings in ten started within."`
}

// PlaybackPart is how the plays of one device, network or way of sending went.
type PlaybackPart struct {
	Key string `json:"key" doc:"The device's id, the network (local, tailnet or remote), or how it was sent: original (as the file is), audio (its sound converted) or video (its picture converted)."`
	// Device and User name a device's part.
	Device *Device  `json:"device,omitempty" required:"false"`
	User   *UserRef `json:"user,omitempty" required:"false" doc:"Whose device it is."`
	Played
}

// PlaybackDay is one day's viewings and trouble.
type PlaybackDay struct {
	Day        string `json:"day" doc:"YYYY-MM-DD in the server's time zone."`
	Viewings   int64  `json:"viewings"`
	Troubled   int64  `json:"troubled" doc:"Viewings that had trouble: the next two, and those with no known cause."`
	Server     int64  `json:"server" doc:"Of troubled, those that waited mostly for a stream this server was making."`
	Connection int64  `json:"connection" doc:"Of troubled, those that waited mostly for a link slower than the stream needs."`
	// Peak is the server's part.
	Peak *int `json:"peak,omitempty" required:"false" doc:"Admins reading everyone's plays: the most streams running at once among those that started that day."`
}

// MachinePlays is how many plays one machine converted.
type MachinePlays struct {
	Machine string `json:"machine" doc:"A transcoding worker's name; empty for this server."`
	Plays   int64  `json:"plays" doc:"Sittings whose sound or picture it converted."`
}

// ServerPlayback is how busy the server was.
type ServerPlayback struct {
	Peak      Peak           `json:"peak" doc:"The most streams running at once, when, and how many of them were not played directly."`
	BytesSent Bandwidths     `json:"bytesSent" doc:"Bytes sent to players, by the network they were on. Not downloads."`
	Machines  []MachinePlays `json:"machines" nullable:"false" doc:"Which machine converted how many sittings, most first; only this server's line without workers."`
}

// PlaybackStats is the playback statistics of a period.
type PlaybackStats struct {
	Played
	Previous *Played         `json:"previous,omitempty" required:"false" doc:"The same figures for the same number of days, ending where the period starts. Absent for all time, when plays that old aren't kept, and when the server's history starts later than that period does."`
	Days     []PlaybackDay   `json:"days" nullable:"false" doc:"Every day of the period, oldest first; for all time, from the first day there is history of."`
	Devices  []PlaybackPart  `json:"devices" nullable:"false" doc:"By device, most viewings first, the 50 with the most."`
	Networks []PlaybackPart  `json:"networks" nullable:"false" doc:"By the network the player was on."`
	Sent     []PlaybackPart  `json:"sent" nullable:"false" doc:"By how it was sent: original, audio or video."`
	Server   *ServerPlayback `json:"server,omitempty" required:"false" doc:"Admins reading everyone's plays: how busy the server was."`
	KeptFrom string          `json:"keptFrom,omitempty" required:"false" doc:"Set when plays are kept for less long than the period asks for: the first day, YYYY-MM-DD, these figures cover."`
}

// partsShown is how many devices the playback statistics list.
const partsShown = 50

// tally adds up how plays went.
type tally struct {
	Played
	starts []int32
}

// played is one finished play as the playback index holds it.
type played struct {
	user, device           sql.NullInt64
	network, mode          string
	latest                 bool
	ms                     int64
	startup, waits, waited sql.NullInt64
	cause                  string
	bytes                  int64
	machine                string
	started, stopped, day  string
}

// add counts a play. Its viewing's figures are on the viewing's newest play.
func (t *tally) add(p *played) {
	t.PlayedMs += p.ms
	if p.startup.Valid {
		t.Starts++
		t.starts = append(t.starts, int32(min(p.startup.Int64, 1<<31-1))) //nolint:gosec // G115: capped to fit
	}
	if !p.latest {
		return
	}
	t.Viewings++
	if p.mode == "direct" || p.mode == "remux" {
		t.Original++
	}
	if p.waits.Valid {
		t.Known++
		t.WaitedMs += p.waited.Int64
		if p.troubled() {
			t.Troubled++
		}
	}
}

// troubled is the rule the history's Had trouble keeps to (troubled), for a
// viewing read here.
func (p *played) troubled() bool {
	return p.waits.Int64 > 0 && (p.waits.Int64 >= troubleWaits || p.waited.Int64 >= troubleWaited.Milliseconds())
}

// done works out the two start times and returns the figures.
func (t *tally) done() Played {
	if n := len(t.starts); n > 0 {
		slices.Sort(t.starts)
		t.StartMs = new(int64(t.starts[(n-1)/2]))
		t.SlowStartMs = new(int64(t.starts[(n*9+9)/10-1]))
	}
	return t.Played
}

// sent is the key of how a play was sent.
func sent(mode string) string {
	switch mode {
	case "direct", "remux":
		return "original"
	case "audio":
		return "audio"
	}
	return "video"
}

// eachPlayed reads the finished plays a scope keeps, from the playback
// index, which holds all of this.
func (t *Tracker) eachPlayed(ctx context.Context, where string, args []any, fn func(*played)) error {
	//nolint:gosec // G202: the clauses joined in are fixed text; every value is a bound argument.
	rows, err := t.db.QueryContext(ctx, `
		SELECT p.user_id, p.device_id, p.network, p.mode, p.group_latest, p.played_ms, p.startup_ms, p.group_waits, p.group_waited_ms,
			p.group_cause, p.bytes_sent, p.machine, p.started_at, p.stopped_at, p.local_day
		FROM plays p INDEXED BY plays_playback_idx WHERE `+where+` AND `+finished, args...)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	var p played
	for rows.Next() {
		if err := rows.Scan(&p.user, &p.device, &p.network, &p.mode, &p.latest, &p.ms, &p.startup, &p.waits, &p.waited,
			&p.cause, &p.bytes, &p.machine, &p.started, &p.stopped, &p.day); err != nil {
			return err
		}
		fn(&p)
	}
	return rows.Err()
}

// Playback computes the playback statistics of a period. A person with
// limits has theirs counted afresh each time, as their cards are.
func (t *Tracker) Playback(ctx context.Context, q PlaybackQuery) (PlaybackStats, error) {
	if q.Visible != nil {
		return t.playback(ctx, q)
	}
	return cached(t, fmt.Sprintf("playback:%+v", q), func() (PlaybackStats, error) { return t.playback(ctx, q) })
}

func (t *Tracker) playback(ctx context.Context, q PlaybackQuery) (PlaybackStats, error) {
	out := PlaybackStats{Days: []PlaybackDay{}, Devices: []PlaybackPart{}, Networks: []PlaybackPart{}, Sent: []PlaybackPart{}}
	if t.db == nil {
		return out, nil
	}
	sq := StatsQuery{Days: q.Days, UserID: q.UserID, LibraryID: q.LibraryID, Visible: q.Visible}
	since := t.since(q.Days)
	where, args := scope(sq, since, "")
	var (
		all      tally
		devices  = map[int64]*tally{}
		networks = map[string]*tally{}
		ways     = map[string]*tally{}
		days     = map[string]*PlaybackDay{}
		machines = map[string]int64{}
		srv      = ServerPlayback{Machines: []MachinePlays{}}
		edges    []edge
		dayOf    []string // the day of each edge's play, by its place in edges
	)
	part := func(m map[string]*tally, key string) *tally {
		if m[key] == nil {
			m[key] = &tally{}
		}
		return m[key]
	}
	err := t.eachPlayed(ctx, where, args, func(p *played) {
		all.add(p)
		part(networks, p.network).add(p)
		part(ways, sent(p.mode)).add(p)
		if p.device.Valid {
			d := devices[p.device.Int64]
			if d == nil {
				d = &tally{}
				devices[p.device.Int64] = d
			}
			d.add(p)
		}
		day := days[p.day]
		if day == nil {
			day = &PlaybackDay{Day: p.day}
			days[p.day] = day
		}
		if d := day; p.latest {
			d.Viewings++
			if p.waits.Valid && p.troubled() {
				d.Troubled++
				switch p.cause {
				case CauseServer:
					d.Server++
				case CauseConnection:
					d.Connection++
				}
			}
		}
		if !q.Server {
			return
		}
		switch p.network {
		case netguard.NetLocal:
			srv.BytesSent.Local += p.bytes
		case netguard.NetTailnet:
			srv.BytesSent.Tailnet += p.bytes
		default:
			srv.BytesSent.Remote += p.bytes
		}
		if p.mode != "direct" && p.mode != "remux" {
			machines[p.machine]++
		}
		if p.stopped > p.started {
			how := playedConverted
			switch p.mode {
			case "direct":
				how = playedDirect
			case "remux":
				how = playedRepackaged
			}
			edges = append(edges, edge{p.started, 1, how}, edge{p.stopped, -1, how})
			dayOf = append(dayOf, day.Day) // the day's one string, not each row's own
		}
	})
	if err != nil {
		return out, err
	}
	out.Played = all.done()
	for key, d := range networks {
		out.Networks = append(out.Networks, PlaybackPart{Key: key, Played: d.done()})
	}
	for key, d := range ways {
		out.Sent = append(out.Sent, PlaybackPart{Key: key, Played: d.done()})
	}
	byViewings := func(a, b PlaybackPart) int {
		return cmp.Or(cmp.Compare(b.Viewings, a.Viewings), cmp.Compare(b.PlayedMs, a.PlayedMs), cmp.Compare(a.Key, b.Key))
	}
	slices.SortFunc(out.Networks, byViewings)
	slices.SortFunc(out.Sent, byViewings)
	if out.Devices, err = t.deviceParts(ctx, devices); err != nil {
		return out, err
	}
	slices.SortFunc(out.Devices, byViewings)
	out.Devices = out.Devices[:min(len(out.Devices), partsShown)]

	if q.Server {
		// The days' first, while each start still stands before its end; the
		// period's then sorts them where they are.
		byDay := dayPeaks(edges, dayOf)
		srv.Peak = peaks(edges).All
		for day, most := range byDay {
			if d := days[day]; d != nil {
				d.Peak = new(most)
			}
		}
		for name, n := range machines {
			srv.Machines = append(srv.Machines, MachinePlays{Machine: name, Plays: n})
		}
		slices.SortFunc(srv.Machines, func(a, b MachinePlays) int {
			return cmp.Or(cmp.Compare(b.Plays, a.Plays), cmp.Compare(a.Machine, b.Machine))
		})
		out.Server = &srv
	}
	if out.Days, err = t.everyDay(ctx, q.Days, days, q.Server); err != nil {
		return out, err
	}
	out.KeptFrom = t.keptFrom(q.Days)
	if q.Days > 0 {
		covered, err := t.coversFrom(ctx, t.firstDay(2*q.Days))
		if err != nil {
			return out, err
		}
		if covered {
			var prev tally
			where, args := scope(sq, t.since(2*q.Days), since)
			if err := t.eachPlayed(ctx, where, args, prev.add); err != nil {
				return out, err
			}
			out.Previous = new(prev.done())
		}
	}
	return out, nil
}

// keptFrom is the first day whose plays are still kept, when that is later
// than a period of so many days starts: what counts the plays then covers
// less than the period. "" otherwise.
func (t *Tracker) keptFrom(days int) string {
	kept := t.Config().RetentionDays
	if kept <= 0 {
		return ""
	}
	if from := t.trimCutoff(kept); days <= 0 || from > t.firstDay(days) {
		return from
	}
	return ""
}

// everyDay lists a period's days without gaps, oldest first. A day nothing
// was watched on has no viewings, and for the server's part no streams.
func (t *Tracker) everyDay(ctx context.Context, period int, days map[string]*PlaybackDay, server bool) ([]PlaybackDay, error) {
	today, from := t.firstDay(1), t.firstDay(period)
	if from == "" {
		first, err := t.began(ctx)
		if err != nil {
			return nil, err
		}
		from = cmp.Or(first, today)
		for day := range days {
			from = min(from, day)
		}
	}
	start, err := time.Parse(time.DateOnly, from)
	if err != nil {
		return nil, err
	}
	end, _ := time.Parse(time.DateOnly, today)
	out := []PlaybackDay{}
	for d := start; !d.After(end); d = d.AddDate(0, 0, 1) {
		day := PlaybackDay{Day: d.Format(time.DateOnly)}
		if had := days[day.Day]; had != nil {
			day = *had
		}
		if server && day.Peak == nil {
			day.Peak = new(0)
		}
		out = append(out, day)
	}
	return out, nil
}

// dayPeaks finds, for each day, the most plays running at once at a moment
// one of that day's plays started. edges holds a start and an end for each
// play, in that order, and dayOf the day of each pair.
func dayPeaks(edges []edge, dayOf []string) map[string]int {
	// Their order is sorted, not they: all time on a busy server is a great
	// many, and a copy of each with its day would be several times this.
	order := make([]int32, len(edges))
	for i := range order {
		order[i] = int32(i) //nolint:gosec // G115: a server keeps nowhere near two thousand million plays
	}
	// Ends before starts at one instant, as peaks has them.
	slices.SortFunc(order, func(i, j int32) int {
		return cmp.Or(cmp.Compare(edges[i].at, edges[j].at), cmp.Compare(edges[i].d, edges[j].d))
	})
	out := map[string]int{}
	running := 0
	for _, i := range order {
		running += edges[i].d
		if day := dayOf[i/2]; edges[i].d > 0 {
			out[day] = max(out[day], running)
		}
	}
	return out
}

// deviceParts names the devices some plays were on. One whose device is gone
// is left out: its plays are still in the totals.
func (t *Tracker) deviceParts(ctx context.Context, devices map[int64]*tally) ([]PlaybackPart, error) {
	out := []PlaybackPart{}
	if len(devices) == 0 {
		return out, nil
	}
	ids := make([]int64, 0, len(devices))
	for id := range devices {
		ids = append(ids, id)
	}
	named, err := readAll(ctx, t.db, func(rows *sql.Rows, p *PlaybackPart) error {
		p.Device, p.User = &Device{}, &UserRef{}
		return rows.Scan(&p.Device.ID, &p.Device.Name, &p.Device.Product, &p.Device.Platform, &p.Device.Version, &p.User.ID, &p.User.Name)
	}, `
		SELECT d.id, d.name, d.product, d.platform, d.version, u.id, u.name
		FROM json_each(?) j CROSS JOIN devices d ON d.id = j.value JOIN users u ON u.id = d.user_id`, jsonText(ids))
	if err != nil {
		return nil, err
	}
	for _, p := range named {
		p.Key = fmt.Sprint(p.Device.ID)
		p.Played = devices[p.Device.ID].done()
		out = append(out, p)
	}
	return out, nil
}
