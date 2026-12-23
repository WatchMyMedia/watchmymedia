package activity

import (
	"cmp"
	"context"
	"database/sql"
	"net/netip"
	"slices"
	"time"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/netguard"
)

// UserSummary is a row of the Users tab.
type UserSummary struct {
	User          UserRef     `json:"user"`
	IsAdmin       bool        `json:"isAdmin"`
	RecordHistory bool        `json:"recordHistory"`
	Playing       int         `json:"playing" doc:"Plays running now."`
	LastSeenAt    *time.Time  `json:"lastSeenAt,omitempty"`
	LastPlayed    *HistoryRow `json:"lastPlayed,omitempty"`
	Plays         int64       `json:"plays" doc:"All time."`
	PlayedMs      int64       `json:"playedMs" doc:"All time."`
	Devices       int64       `json:"devices"`
	Habits
}

// Habits are what a person has been watching lately, in the list of everyone,
// which so needs no request for each, and on their own page.
type Habits struct {
	Last30Days *Window    `json:"last30Days,omitempty" required:"false"`
	TopTitles  []StatItem `json:"topTitles,omitempty" required:"false" nullable:"false" doc:"The three shows and movies watched longest in the last 30 days, longest first. Absent for someone who watched nothing then."`
	TopDevice  *StatItem  `json:"topDevice,omitempty" required:"false" doc:"The device with the most plays in the last 30 days."`
}

// Window is watch time over a recent period.
type Window struct {
	Label    string `json:"label"`
	Days     int    `json:"days" doc:"0 is all time."`
	Plays    int64  `json:"plays"`
	PlayedMs int64  `json:"playedMs"`
}

// DeviceSummary is a device a user has played on.
type DeviceSummary struct {
	Device Device `json:"device"`
	LastIP string `json:"lastIp"`
	// Network is from API level 34.
	// Network is a plain string, so a kind added later can't break decoding
	// in an older app.
	Network     string    `json:"network,omitempty" required:"false" doc:"The network lastIp is on: local (at home), tailnet or remote. Absent without an address (API level 34)."`
	FirstSeenAt time.Time `json:"firstSeenAt"`
	LastSeenAt  time.Time `json:"lastSeenAt"`
	Plays       int64     `json:"plays"`
}

// UserDetail is a user's page.
type UserDetail struct {
	UserSummary
	// FirstPlayAt is from API level 34.
	FirstPlayAt *time.Time      `json:"firstPlayAt,omitempty" required:"false" doc:"When the person's first play in the history started; absent with none (API level 34)."`
	Windows     []Window        `json:"windows" nullable:"false"`
	DeviceSet   []DeviceSummary `json:"deviceList" nullable:"false"`
	TopShows    []StatItem      `json:"topShows" nullable:"false" doc:"The shows watched longest, all time."`
	TopMovies   []StatItem      `json:"topMovies" nullable:"false" doc:"The movies watched longest, all time."`
	// Downloads is for the route to fill in: they aren't plays, and
	// nothing here knows of them.
	Downloads *HeldDownloads `json:"downloads,omitempty" required:"false" doc:"What the person has downloaded to watch offline; absent with nothing."`
}

// HeldDownloads are the downloads a person's devices hold, and how many are
// on their way there.
type HeldDownloads struct {
	Copies     int64  `json:"copies" doc:"Downloads on their devices, those whose file has left the server too. Not revoked ones, nor those the device has removed."`
	Bytes      int64  `json:"bytes" doc:"The size of those copies."`
	Devices    int64  `json:"devices" doc:"How many devices they are on."`
	DeviceName string `json:"deviceName,omitempty" required:"false" doc:"The device, when they are all on one."`
	Waiting    int64  `json:"waiting,omitempty" required:"false" doc:"Downloads a device has still to fetch, or to fetch again; absent with none. Not one whose file has left the server or changed since."`
}

// lastPlays picks each person's newest play, one seek each in their index.
const lastPlays = `
	SELECT (SELECT p.id FROM plays p INDEXED BY plays_user_idx
		WHERE p.user_id = u.id AND p.group_latest = 1 AND p.stopped_at IS NOT NULL
		ORDER BY p.started_at DESC, p.id DESC LIMIT 1) AS id
	FROM users u WHERE ?1 IN (0, u.id)`

// thirtyDays is the window the list and a person's page both have.
var thirtyDays = Window{Label: "Last 30 days", Days: 30}

// topTitles is how many titles a person's habits name.
const topTitles = 3

// Users summarises every account's activity.
func (t *Tracker) Users(ctx context.Context) ([]UserSummary, error) {
	out, err := t.summaries(ctx, 0)
	if err != nil || t.db == nil {
		return out, err
	}
	of, err := cached(t, "habits", func() (func(int64) Habits, error) { return t.habits(ctx, 0, nil) })
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i].Habits = of(out[i].User.ID)
	}
	return out, nil
}

// habits are everyone's for 0, or one person's, of what vis lets them see,
// from one pass over the last 30 days' plays, which come together in the
// index. They are totalled here, as the cards' are (scan): having the
// database group them sorts the plays first, which takes far longer.
func (t *Tracker) habits(ctx context.Context, id int64, vis *Visible) (func(id int64) Habits, error) {
	kinds := [3]string{"show", "movie", "device"}
	type person struct {
		month Window
		by    [3]map[int64]*agg
		top   [3][]agg
	}
	people := map[int64]*person{}
	where, args := scope(StatsQuery{UserID: id, Visible: vis}, t.since(thirtyDays.Days), "")
	//nolint:gosec // G202: the clauses joined in are fixed text; every value is a bound argument.
	rows, err := t.db.QueryContext(ctx, `
		SELECT p.user_id, p.show_id, CASE WHEN p.show_id IS NULL AND p.item_type = 'movie' THEN p.history_item_id END, p.device_id,
			p.group_latest, p.played_ms, p.started_at
		FROM plays p INDEXED BY plays_stats_idx WHERE `+where+` AND p.user_id IS NOT NULL AND `+finished, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var (
			user, plays, ms int64
			keys            [3]sql.NullInt64
			at              string
		)
		if err := rows.Scan(&user, &keys[0], &keys[1], &keys[2], &plays, &ms, &at); err != nil {
			return nil, err
		}
		p := people[user]
		if p == nil {
			p = &person{month: thirtyDays, by: [3]map[int64]*agg{{}, {}, {}}}
			people[user] = p
		}
		p.month.Plays += plays
		p.month.PlayedMs += ms
		for i, key := range keys {
			if !key.Valid {
				continue
			}
			a := p.by[i][key.Int64]
			if a == nil {
				a = &agg{key: key, users: 1}
				p.by[i][key.Int64] = a
			}
			a.plays += plays
			a.playedMs += ms
			a.last = max(a.last, at)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Each person's leaders, then the names of all of those at once.
	var names [3]map[sql.NullInt64]StatItem
	for i, kind := range kinds {
		var all []agg
		for _, p := range people {
			p.top[i] = top(aggs(p.by[i]), kind != "device", false)
			all = append(all, p.top[i]...)
		}
		if names[i], err = t.names(ctx, kind, all); err != nil {
			return nil, err
		}
	}
	out := map[int64]Habits{}
	for id, p := range people {
		h := Habits{Last30Days: &p.month, TopTitles: append(named(names[0], p.top[0]), named(names[1], p.top[1])...)}
		slices.SortStableFunc(h.TopTitles, func(a, b StatItem) int { return cmp.Compare(b.PlayedMs, a.PlayedMs) })
		h.TopTitles = h.TopTitles[:min(len(h.TopTitles), topTitles)]
		if d := named(names[2], p.top[2]); len(d) > 0 {
			h.TopDevice = &d[0]
		}
		out[id] = h
	}
	return func(id int64) Habits {
		h, ok := out[id]
		if !ok {
			h.Last30Days = &thirtyDays
		}
		return h
	}, nil
}

// aggs lists a map's totals.
func aggs(m map[int64]*agg) []agg {
	out := make([]agg, 0, len(m))
	for _, a := range m {
		out = append(out, *a)
	}
	return out
}

// summaries are the accounts' activity: everyone's for 0, or one's.
func (t *Tracker) summaries(ctx context.Context, id int64) ([]UserSummary, error) {
	out := []UserSummary{}
	if t.db == nil {
		return out, nil
	}
	rows, err := readAll(ctx, t.db, func(rows *sql.Rows, s *UserSummary) error {
		var admin, record int64
		var seen sql.NullString
		if err := rows.Scan(&s.User.ID, &s.User.Name, &admin, &record, &s.Plays, &s.PlayedMs, &s.Devices, &seen); err != nil {
			return err
		}
		s.IsAdmin, s.RecordHistory = admin == 1, record == 1
		if seen.Valid {
			s.LastSeenAt = db.ParseTimePtr(&seen.String)
		}
		return nil
	}, `
		SELECT u.id, u.name, u.is_admin, u.record_history, COALESCE(a.plays, 0), COALESCE(a.ms, 0), COALESCE(d.n, 0), d.seen
		FROM users u
		LEFT JOIN (SELECT user_id, SUM(plays) AS plays, SUM(played_ms) AS ms FROM activity_monthly GROUP BY user_id) a ON a.user_id = u.id
		LEFT JOIN (SELECT user_id, COUNT(*) AS n, MAX(last_seen_at) AS seen FROM devices GROUP BY user_id) d ON d.user_id = u.id
		WHERE ?1 IN (0, u.id)
		ORDER BY u.name COLLATE NOCASE`, id)
	if err != nil {
		return nil, err
	}
	out = append(out, rows...)
	newest, err := t.rowsPicked(ctx, true, lastPlays, id)
	if err != nil {
		return nil, err
	}
	lastPlayed := map[int64]*HistoryRow{}
	for i := range newest {
		lastPlayed[newest[i].User.ID] = &newest[i]
	}
	live := map[int64]int{}
	t.mu.Lock()
	for _, p := range t.plays {
		live[p.userID]++
	}
	t.mu.Unlock()
	now := t.now()
	for i := range out {
		s := &out[i]
		s.Playing = live[s.User.ID]
		if s.Playing > 0 {
			s.LastSeenAt = &now
		}
		s.LastPlayed = lastPlayed[s.User.ID]
		if s.LastPlayed != nil && (s.LastSeenAt == nil || s.LastPlayed.StoppedAt.After(*s.LastSeenAt)) {
			s.LastSeenAt = new(s.LastPlayed.StoppedAt)
		}
	}
	return out, nil
}

// User returns one account's activity, or sql.ErrNoRows.
func (t *Tracker) User(ctx context.Context, id int64) (UserDetail, error) {
	return t.UserFor(ctx, id, nil)
}

// UserFor is User as a person with limits reads their own: what vis lets
// them see is all that is shown or counted.
func (t *Tracker) UserFor(ctx context.Context, id int64, vis *Visible) (UserDetail, error) {
	var d UserDetail
	one, err := t.summaries(ctx, id)
	if err != nil {
		return d, err
	}
	if id == 0 || len(one) == 0 {
		return d, sql.ErrNoRows
	}
	d.UserSummary = one[0]
	d.Windows, d.DeviceSet, d.TopShows, d.TopMovies = []Window{}, []DeviceSummary{}, []StatItem{}, []StatItem{}
	if t.db == nil {
		return d, nil
	}
	// only is the condition, joined on with AND, that keeps a play (as p)
	// of what vis lets them see; empty for everything.
	only, onlyArgs := "", []any(nil)
	if vis != nil {
		c, a := vis.cond()
		only, onlyArgs = " AND "+c, a
		// The monthly totals don't say what was played: count the plays.
		if err := t.db.QueryRowContext(ctx, `
			SELECT COALESCE(SUM(p.group_latest), 0), COALESCE(SUM(p.played_ms), 0) FROM plays p WHERE p.user_id = ? AND `+finished+only,
			append([]any{id}, onlyArgs...)...).Scan(&d.Plays, &d.PlayedMs); err != nil {
			return d, err
		}
		last, err := t.History(ctx, Filter{UserID: id, Limit: 1, Visible: vis, noTotal: true})
		if err != nil {
			return d, err
		}
		d.LastPlayed = nil
		if len(last.Items) > 0 {
			d.LastPlayed = &last.Items[0]
		}
	}
	for _, win := range []Window{{Label: "Last 24 hours", Days: 1}, {Label: "Last 7 days", Days: 7}, thirtyDays} {
		since := t.since(win.Days)
		if win.Days == 1 { // which says hours, not a day
			since = db.FormatTime(t.now().Add(-24 * time.Hour))
		}
		if err := t.db.QueryRowContext(ctx, `
			SELECT COALESCE(SUM(p.group_latest), 0), COALESCE(SUM(p.played_ms), 0) FROM plays p WHERE p.user_id = ? AND p.started_at >= ? AND `+finished+only,
			append([]any{id, since}, onlyArgs...)...).Scan(&win.Plays, &win.PlayedMs); err != nil {
			return d, err
		}
		d.Windows = append(d.Windows, win)
	}
	d.Windows = append(d.Windows, Window{Label: "All time", Plays: d.Plays, PlayedMs: d.PlayedMs})

	devices, err := readAll(ctx, t.db, func(rows *sql.Rows, s *DeviceSummary) error {
		var first, last string
		if err := rows.Scan(&s.Device.ID, &s.Device.Name, &s.Device.Product, &s.Device.Platform, &s.Device.Version, &s.LastIP, &first, &last, &s.Plays); err != nil {
			return err
		}
		s.FirstSeenAt, s.LastSeenAt = db.ParseTime(first), db.ParseTime(last)
		if ip, err := netip.ParseAddr(s.LastIP); err == nil {
			s.Network = netguard.Classify(ip)
		}
		return nil
	}, `
		SELECT d.id, d.name, d.product, d.platform, d.version, d.last_ip, d.first_seen_at, d.last_seen_at,
			(SELECT COUNT(*) FROM plays p WHERE p.device_id = d.id AND p.group_latest = 1`+only+`)
		FROM devices d WHERE d.user_id = ? ORDER BY d.last_seen_at DESC`, append(onlyArgs, id)...)
	if err != nil {
		return d, err
	}
	d.DeviceSet = append(d.DeviceSet, devices...)
	// The first play: the earliest start in each half of the person's index
	// (user_id, group_latest, started_at), each a single seek.
	var first sql.NullString
	if err := t.db.QueryRowContext(ctx, `
		SELECT MIN(started_at) FROM (
			SELECT MIN(started_at) AS started_at FROM plays INDEXED BY plays_user_idx WHERE user_id = ? AND group_latest = 0
			UNION ALL
			SELECT MIN(started_at) FROM plays INDEXED BY plays_user_idx WHERE user_id = ? AND group_latest = 1)`, id, id).Scan(&first); err != nil {
		return d, err
	}
	if first.Valid {
		d.FirstPlayAt = db.ParseTimePtr(&first.String)
	}
	cards, err := t.Cards(ctx, StatsQuery{UserID: id, Visible: vis, ByTime: true})
	if err != nil {
		return d, err
	}
	d.TopShows, d.TopMovies = cards.TopShows, cards.TopMovies
	of, err := t.habits(ctx, id, vis)
	if err != nil {
		return d, err
	}
	d.Habits = of(id)
	return d, nil
}
