package activity

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"slices"
	"sort"
	"sync"
	"time"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/playback"
)

// Statistics read the covering index on plays (named, so the planner does
// not trade the date range for an index that matches GROUP BY) and the
// daily totals, and are cached until history next changes.

// StatsQuery picks the period and scope of the statistics cards.
type StatsQuery struct {
	Days      int // 0 is all time
	ByTime    bool
	UserID    int64
	LibraryID int64
	// Compare also totals the same number of days before the period.
	Compare bool
	// Conversions also counts why the plays were converted, which reads
	// another index: only the pages that show it ask.
	Conversions bool
	// NoPeak and NoRecent leave out the most streams at once and the newest
	// viewings, for a page that draws neither.
	NoPeak, NoRecent bool
	// Visible counts only plays of what a person with limits can see.
	Visible *Visible
}

// StatItem is one entry of a top list.
type StatItem struct {
	Title      string    `json:"title"`
	Subtitle   string    `json:"subtitle,omitempty"`
	PosterPath string    `json:"posterPath,omitempty"`
	MovieID    *int64    `json:"movieId,omitempty"`
	ShowID     *int64    `json:"showId,omitempty"`
	UserID     *int64    `json:"userId,omitempty"`
	DeviceID   *int64    `json:"deviceId,omitempty"`
	Plays      int64     `json:"plays"`
	PlayedMs   int64     `json:"playedMs"`
	Users      int64     `json:"users" doc:"Different people who watched."`
	LastAt     time.Time `json:"lastAt"`
}

// Peak is the most streams running at once.
type Peak struct {
	Count int        `json:"count"`
	At    *time.Time `json:"at,omitempty"`
	// Converted is set on the overall peak only (API level 34).
	Converted *int `json:"converted,omitempty" required:"false" doc:"The overall peak only: how many of its streams were not played directly (API level 34)."`
}

// Peaks splits peak concurrency by stream mode, as Tautulli does.
type Peaks struct {
	All       Peak `json:"all"`
	Direct    Peak `json:"direct"`
	Remux     Peak `json:"remux"`
	Transcode Peak `json:"transcode" doc:"Audio-only and full transcodes."`
}

// Totals sum up a period.
type Totals struct {
	Plays    int64 `json:"plays"`
	PlayedMs int64 `json:"playedMs"`
	// The rest came later: optional, for apps that read older servers.
	Watchers      int64 `json:"watchers" required:"false" doc:"Different people who watched."`
	OriginalPlays int64 `json:"originalPlays" required:"false" doc:"Of plays, those sent as the file is: played directly, or only repackaged."`
	OriginalMs    int64 `json:"originalMs" required:"false" doc:"Of playedMs, the time those played."`
}

// Cards are the statistics page's top lists for a period.
type Cards struct {
	Totals
	// People and Previous compare the totals: with everyone there is, and
	// with the period before.
	People        int64        `json:"people,omitempty" required:"false" doc:"How many people have an account, for watchers out of them; absent for one person's cards."`
	Previous      *Totals      `json:"previous,omitempty" required:"false" doc:"With compare=true: the same totals for the same number of days, ending where the period starts. Absent for all time, when plays that old aren't kept, and when the server's history starts later than that period does."`
	TopShows      []StatItem   `json:"topShows" nullable:"false"`
	TopMovies     []StatItem   `json:"topMovies" nullable:"false"`
	PopularShows  []StatItem   `json:"popularShows" nullable:"false"`
	PopularMovies []StatItem   `json:"popularMovies" nullable:"false"`
	TopUsers      []StatItem   `json:"topUsers" nullable:"false"`
	TopDevices    []StatItem   `json:"topDevices" nullable:"false"`
	Peak          Peaks        `json:"peak"`
	Recent        []HistoryRow `json:"recent" nullable:"false"`
	// Conversions is from API level 34.
	Conversions *Conversions `json:"conversions,omitempty" required:"false" doc:"With conversions=true: why the period's plays had their sound or picture converted (API level 34)."`
	KeptFrom    string       `json:"keptFrom,omitempty" required:"false" doc:"Set when plays are kept for less long than the period asks for: the first day, YYYY-MM-DD, the lists and totals here cover. The daily series outlives the plays, and covers the whole period."`
}

// Conversions counts the reasons a period's plays were converted.
type Conversions struct {
	Plays   int64              `json:"plays" doc:"Plays with their sound or picture converted, counted as plays are. Not those only repackaged, which play the file as it is."`
	Reasons []ConversionReason `json:"reasons" nullable:"false" doc:"How many of them had each reason, most first; a play counts once under each of its reasons, so these can add up to more than plays."`
}

// ConversionReason is how many plays had one kind of reason.
type ConversionReason struct {
	// Reason is a plain string so a kind added later can't break decoding
	// in an older app.
	Reason string `json:"reason" doc:"video-format (a codec, profile, bit depth or HDR the device can't play), resolution, bitrate, smaller (a quality below the original, chosen or Automatic's, such as away from home), audio-format, audio-channels, audio-track (the chosen track needed a remux), container, subtitles (burned in), sound-settings (only for the person's Boost dialogue or Reduce loud sounds) or other. Apps show kinds they don't know as other."`
	Plays  int64  `json:"plays"`
	// by counts the reason's plays by person and by device, until sources
	// has read them.
	by *[2]map[int64]int64
	// Mostly is what an admin would act on: one TV, or one person's setting.
	Mostly *ReasonSource `json:"mostly,omitempty" required:"false" doc:"What more than half of those plays came from, when one thing did: a person, for a reason that is a person's own choice (sound-settings and smaller), and a device for any other. Absent for one person's or one device's own."`
}

// ReasonSource is the device or the person most of a reason's plays came from.
type ReasonSource struct {
	// Kind is a plain string so one added later can't break decoding.
	Kind   string   `json:"kind" doc:"device or user."`
	Device *Device  `json:"device,omitempty" required:"false"`
	User   *UserRef `json:"user,omitempty" required:"false" doc:"The person; for a device, whose it is."`
	Plays  int64    `json:"plays" doc:"How many of the reason's plays."`
}

const topN = 5

type statsCache struct {
	mu      sync.Mutex
	version int64
	today   string
	m       map[string]any
}

// cached returns the value stored under key while history has not changed,
// else computes it. It is kept for the day at most: a period of days moves
// on with nobody watching too.
func cached[T any](t *Tracker, key string, fn func() (T, error)) (T, error) {
	v, today := t.version.Load(), t.firstDay(1)
	c := &t.cache
	c.mu.Lock()
	if c.version != v || c.today != today || c.m == nil || len(c.m) > 500 {
		c.version, c.today, c.m = v, today, map[string]any{}
	}
	if x, ok := c.m[key]; ok {
		c.mu.Unlock()
		return x.(T), nil
	}
	c.mu.Unlock()
	x, err := fn()
	if err != nil {
		return x, err
	}
	c.mu.Lock()
	if c.version == v && c.today == today {
		c.m[key] = x
	}
	c.mu.Unlock()
	return x, nil
}

// firstDay is the first of the last so many days: today and the ones before
// it, on the server's calendar. It is what a number of days means wherever
// history is counted or listed by one, so a period's total is the sum of its
// days. "" is all time.
func (t *Tracker) firstDay(days int) string {
	if days <= 0 {
		return ""
	}
	y, m, d := t.now().In(t.loc).Date()
	return time.Date(y, m, d-(days-1), 0, 0, 0, 0, time.UTC).Format(time.DateOnly)
}

// daysFrom lists the days from one to today, oldest first. Without one it is
// today alone.
func (t *Tracker) daysFrom(first string) ([]string, error) {
	today := t.Today()
	d, err := time.Parse(time.DateOnly, cmp.Or(first, today))
	if err != nil {
		return nil, err
	}
	end, _ := time.Parse(time.DateOnly, today)
	var out []string
	for ; !d.After(end); d = d.AddDate(0, 0, 1) {
		out = append(out, d.Format(time.DateOnly))
	}
	return out, nil
}

// since is when that day started, as a stored timestamp.
func (t *Tracker) since(days int) string {
	at, _ := t.dayStart(t.firstDay(days), 0)
	return at
}

// Since is when a period of so many days began, and zero for all time.
func (t *Tracker) Since(days int) time.Time { return db.ParseTime(t.since(days)) }

// finished leaves out a play (p) still running: it joins the totals, the
// daily ones among them, when it ends.
const finished = "p.stopped_at IS NOT NULL"

// scope is the shared WHERE clause for a user, a library and a period: all
// that started from one time on, and before another unless that is "".
func scope(q StatsQuery, from, before string) (string, []any) {
	w := "p.started_at >= ?"
	args := []any{from}
	if before != "" {
		w += " AND p.started_at < ?"
		args = append(args, before)
	}
	if q.UserID != 0 {
		w += " AND p.user_id = ?"
		args = append(args, q.UserID)
	}
	if q.LibraryID != 0 {
		w += " AND p.library_id = ?"
		args = append(args, q.LibraryID)
	}
	if q.Visible != nil {
		c, a := q.Visible.cond()
		w += " AND " + c
		args = append(args, a...)
	}
	return w, args
}

// began is the first day the server has history of, anyone's, or "" with
// none. The daily totals say, which outlive the plays they are made of.
func (t *Tracker) began(ctx context.Context) (string, error) {
	var day sql.NullString
	err := t.db.QueryRowContext(ctx, `SELECT MIN(local_day) FROM activity_daily`).Scan(&day)
	return day.String, err
}

// coversFrom says whether the server's history goes back to a day and its
// plays from then on are still kept: only then does a period that starts on
// it say how much was watched, and not when the server was set up.
func (t *Tracker) coversFrom(ctx context.Context, day string) (bool, error) {
	first, err := t.knownFrom(ctx)
	return first != "" && first <= day, err
}

// Cards computes the top lists for a period. What a person with limits can
// see changes with their limits, which history doesn't know of, so their
// cards are counted afresh each time: their own plays, which are few.
func (t *Tracker) Cards(ctx context.Context, q StatsQuery) (Cards, error) {
	if q.Visible != nil {
		return t.cards(ctx, q)
	}
	return cached(t, fmt.Sprintf("cards:%+v", q), func() (Cards, error) { return t.cards(ctx, q) })
}

func (t *Tracker) cards(ctx context.Context, q StatsQuery) (Cards, error) {
	c := Cards{TopShows: []StatItem{}, TopMovies: []StatItem{}, PopularShows: []StatItem{}, PopularMovies: []StatItem{},
		TopUsers: []StatItem{}, TopDevices: []StatItem{}, Recent: []HistoryRow{}}
	if t.db == nil {
		return c, nil
	}
	since := t.since(q.Days)
	where, args := scope(q, since, "")
	shows, movies, users, devices, err := t.scan(ctx, where, args, &c, !q.NoPeak)
	if err != nil {
		return c, err
	}
	c.KeptFrom = t.keptFrom(q.Days)
	if c.TopShows, err = t.describe(ctx, "show", top(shows, q.ByTime, false)); err != nil {
		return c, err
	}
	if c.PopularShows, err = t.describe(ctx, "show", top(shows, q.ByTime, true)); err != nil {
		return c, err
	}
	if c.TopMovies, err = t.describe(ctx, "movie", top(movies, q.ByTime, false)); err != nil {
		return c, err
	}
	if c.PopularMovies, err = t.describe(ctx, "movie", top(movies, q.ByTime, true)); err != nil {
		return c, err
	}
	if c.TopUsers, err = t.describe(ctx, "user", top(users, q.ByTime, false)); err != nil {
		return c, err
	}
	if c.TopDevices, err = t.describe(ctx, "device", top(devices, q.ByTime, false)); err != nil {
		return c, err
	}
	if q.UserID == 0 {
		if err := t.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&c.People); err != nil {
			return c, err
		}
	}
	if q.Compare && q.Days > 0 {
		covered, err := t.coversFrom(ctx, t.firstDay(2*q.Days))
		if err != nil {
			return c, err
		}
		if covered {
			prev, err := t.totals(ctx, q, t.since(2*q.Days), since)
			if err != nil {
				return c, err
			}
			c.Previous = &prev
		}
	}
	if !q.NoRecent {
		recent, err := t.History(ctx, Filter{UserID: q.UserID, LibraryID: q.LibraryID, Limit: 8, Visible: q.Visible, noTotal: true})
		if err != nil {
			return c, err
		}
		c.Recent = recent.Items
	}
	if q.Conversions {
		conv, err := t.conversions(ctx, where, args)
		if err != nil {
			return c, err
		}
		// Whose and on what, for everyone's: one person's are their own.
		if q.UserID == 0 {
			if err := t.sources(ctx, conv.reasons()); err != nil {
				return c, err
			}
		}
		conv.forget()
		c.Conversions = &conv
	}
	return c, nil
}

// totals sums up a period, as scan does the one whose cards it counts.
func (t *Tracker) totals(ctx context.Context, q StatsQuery, from, before string) (Totals, error) {
	var out Totals
	where, args := scope(q, from, before)
	//nolint:gosec // G202: the clauses joined in are fixed text; every value is a bound argument.
	err := t.db.QueryRowContext(ctx, `
		SELECT COALESCE(SUM(p.group_latest), 0), COALESCE(SUM(p.played_ms), 0), COUNT(DISTINCT p.user_id),
			COALESCE(SUM(p.group_latest) FILTER (WHERE `+original+`), 0), COALESCE(SUM(p.played_ms) FILTER (WHERE `+original+`), 0)
		FROM plays p INDEXED BY plays_stats_idx WHERE `+where+` AND `+finished, args...).
		Scan(&out.Plays, &out.PlayedMs, &out.Watchers, &out.OriginalPlays, &out.OriginalMs)
	return out, err
}

// conversions reads the reasons of the period's converted plays, from the
// index that holds only plays not played directly.
func (t *Tracker) conversions(ctx context.Context, where string, args []any) (Conversions, error) {
	//nolint:gosec // G202: the clauses joined in are fixed text; every value is a bound argument.
	rows, err := t.db.QueryContext(ctx, `
		SELECT p.reasons, p.quality, p.auto, p.user_id, p.device_id
		FROM plays p INDEXED BY plays_conversions_idx WHERE `+where+` AND p.group_latest = 1 AND `+converted, args...)
	if err != nil {
		return Conversions{Reasons: []ConversionReason{}}, err
	}
	defer func() { _ = rows.Close() }()
	var why reasonCount
	for rows.Next() {
		var p convertedPlay
		if err := rows.Scan(&p.reasons, &p.quality, &p.auto, &p.user, &p.device); err != nil {
			return why.done(), err
		}
		why.add(&p)
	}
	return why.done(), rows.Err()
}

// convertedPlay is why one viewing was converted, for whom and on what.
type convertedPlay struct {
	reasons, quality, auto string
	user, device           sql.NullInt64
}

// reasonCount counts the reasons of converted viewings.
type reasonCount struct {
	plays int64
	of    map[string]*reasonPlays
	// Plays of one file on one kind of device share their reasons, so each
	// is worked out once.
	seen map[[3]string]map[string]bool
}

// reasonPlays is how many viewings had one reason, and by the person and by
// the device they came from.
type reasonPlays struct {
	plays int64
	by    [2]map[int64]int64
}

func (c *reasonCount) add(p *convertedPlay) {
	if c.of == nil {
		c.of, c.seen = map[string]*reasonPlays{}, map[[3]string]map[string]bool{}
	}
	c.plays++
	key := [3]string{p.reasons, p.quality, p.auto}
	kinds, ok := c.seen[key]
	if !ok {
		kinds = conversionKinds(p.reasons, p.quality, p.auto)
		c.seen[key] = kinds
	}
	for k := range kinds {
		of := c.of[k]
		if of == nil {
			of = &reasonPlays{by: [2]map[int64]int64{{}, {}}}
			c.of[k] = of
		}
		of.plays++
		if p.user.Valid {
			of.by[0][p.user.Int64]++
		}
		if p.device.Valid {
			of.by[1][p.device.Int64]++
		}
	}
}

// done is the count, the reason most viewings had first. sources says what
// each mostly came from.
func (c *reasonCount) done() Conversions {
	out := Conversions{Plays: c.plays, Reasons: []ConversionReason{}}
	for _, k := range playback.ReasonKinds {
		if of := c.of[k]; of != nil {
			out.Reasons = append(out.Reasons, ConversionReason{Reason: k, Plays: of.plays, by: &of.by})
		}
	}
	sort.SliceStable(out.Reasons, func(i, j int) bool { return out.Reasons[i].Plays > out.Reasons[j].Plays })
	return out
}

type agg struct {
	key      sql.NullInt64
	plays    int64
	playedMs int64
	users    int64
	last     string
}

// sources says what the plays of each of some reasons mostly came from: the
// person, for a reason that is a person's own choice, and the device for any
// other, when one of them had more than half.
func (t *Tracker) sources(ctx context.Context, reasons []*ConversionReason) error {
	var users []int64
	devices := map[int64]*tally{}
	for _, r := range reasons {
		if r.by == nil {
			continue
		}
		kind, by := "device", r.by[1]
		if r.Reason == playback.ReasonSoundSettings || r.Reason == playback.ReasonSmaller {
			kind, by = "user", r.by[0]
		}
		r.by = nil
		for id, n := range by {
			if 2*n > r.Plays {
				r.Mostly = &ReasonSource{Kind: kind, Plays: n}
				if kind == "user" {
					r.Mostly.User = &UserRef{ID: id}
					users = append(users, id)
				} else {
					r.Mostly.Device = &Device{ID: id}
					devices[id] = &tally{}
				}
			}
		}
	}
	people, err := readAll(ctx, t.db, func(rows *sql.Rows, u *UserRef) error { return rows.Scan(&u.ID, &u.Name) },
		`SELECT u.id, u.name FROM json_each(?) j CROSS JOIN users u ON u.id = j.value`, jsonText(users))
	if err != nil {
		return err
	}
	names := map[int64]string{}
	for _, p := range people {
		names[p.ID] = p.Name
	}
	parts, err := t.deviceParts(ctx, devices)
	if err != nil {
		return err
	}
	named := map[int64]PlaybackPart{}
	for _, p := range parts {
		named[p.Device.ID] = p
	}
	for _, r := range reasons {
		switch m := r.Mostly; {
		case m == nil:
		case m.Kind == "user":
			m.User.Name = cmp.Or(names[m.User.ID], "Deleted user")
		default:
			p, ok := named[m.Device.ID]
			if !ok { // a device that is gone can't be named
				r.Mostly = nil
				continue
			}
			m.Device, m.User = p.Device, p.User
		}
	}
	return nil
}

// forget drops what sources reads, once nothing will ask it: a cached answer
// would keep it.
func (c *Conversions) forget() {
	for i := range c.Reasons {
		c.Reasons[i].by = nil
	}
}

// reasons are a count's reasons, for sources to add to.
func (c *Conversions) reasons() []*ConversionReason {
	out := make([]*ConversionReason, len(c.Reasons))
	for i := range c.Reasons {
		out[i] = &c.Reasons[i]
	}
	return out
}

// scan reads the period's plays from the covering index once, totalling
// them per show, movie, user and device and, when asked, finding the peak
// concurrency.
func (t *Tracker) scan(ctx context.Context, where string, args []any, c *Cards, peak bool) (shows, movies, users, devices []agg, err error) {
	//nolint:gosec // G202: the clauses joined in are fixed text; every value is a bound argument.
	rows, err := t.db.QueryContext(ctx, `
		SELECT p.user_id, p.history_item_id, p.show_id, p.device_id, p.item_type = 'movie',
			`+howPlayed+`, p.played_ms, p.group_latest, p.started_at, p.stopped_at
		FROM plays p INDEXED BY plays_stats_idx WHERE `+where+` AND `+finished, args...)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	defer func() { _ = rows.Close() }()
	type acc struct {
		agg
		viewers map[int64]struct{}
	}
	bys := [4]map[int64]*acc{{}, {}, {}, {}}
	count := func(m map[int64]*acc, key sql.NullInt64, user int64, plays, ms int64, at string) {
		a := m[key.Int64]
		if a == nil {
			a = &acc{key: key, viewers: map[int64]struct{}{}}
			m[key.Int64] = a
		}
		a.plays += plays
		a.playedMs += ms
		a.viewers[user] = struct{}{}
		a.last = max(a.last, at)
	}
	var edges []edge
	for rows.Next() {
		var (
			user, show, device  sql.NullInt64
			item, played, plays int64
			isMovie             bool
			how                 int
			at                  string
			stopped             sql.NullString
		)
		if err := rows.Scan(&user, &item, &show, &device, &isMovie, &how, &played, &plays, &at, &stopped); err != nil {
			return nil, nil, nil, nil, err
		}
		c.Plays += plays
		c.PlayedMs += played
		if how != playedConverted {
			c.OriginalPlays += plays
			c.OriginalMs += played
		}
		switch {
		case show.Valid:
			count(bys[0], show, user.Int64, plays, played, at)
		case isMovie:
			count(bys[1], sql.NullInt64{Int64: item, Valid: true}, user.Int64, plays, played, at)
		}
		count(bys[2], user, user.Int64, plays, played, at)
		if device.Valid {
			count(bys[3], device, user.Int64, plays, played, at)
		}
		if peak && stopped.Valid && stopped.String > at {
			edges = append(edges, edge{at, 1, how}, edge{stopped.String, -1, how})
		}
	}
	if err := rows.Err(); err != nil {
		return nil, nil, nil, nil, err
	}
	if peak {
		c.Peak = peaks(edges)
	}
	var out [4][]agg
	for i, m := range bys {
		for _, a := range m {
			a.users = int64(len(a.viewers))
			out[i] = append(out[i], a.agg)
		}
	}
	for _, a := range out[2] {
		if a.key.Valid {
			c.Watchers++
		}
	}
	return out[0], out[1], out[2], out[3], nil
}

// top orders by plays or time, or by different viewers for "most popular",
// and keeps the first few.
func top(as []agg, byTime, popular bool) []agg {
	as = append([]agg(nil), as...)
	sort.SliceStable(as, func(i, j int) bool {
		a, b := as[i], as[j]
		if popular && a.users != b.users {
			return a.users > b.users
		}
		if byTime && a.playedMs != b.playedMs {
			return a.playedMs > b.playedMs
		}
		if a.plays != b.plays {
			return a.plays > b.plays
		}
		if a.playedMs != b.playedMs {
			return a.playedMs > b.playedMs
		}
		return a.last > b.last
	})
	var out []agg
	for _, a := range as {
		if len(out) == topN {
			break
		}
		if a.plays == 0 && a.playedMs == 0 {
			continue
		}
		out = append(out, a)
	}
	return out
}

// describe names the entries of a top list.
func (t *Tracker) describe(ctx context.Context, kind string, as []agg) ([]StatItem, error) {
	names, err := t.names(ctx, kind, as)
	return named(names, as), err
}

// named is a top list with its entries named, without any whose show,
// movie or device is gone.
func named(names map[sql.NullInt64]StatItem, as []agg) []StatItem {
	out := make([]StatItem, 0, len(as))
	for _, a := range as {
		it, ok := names[a.key]
		if !ok {
			continue
		}
		it.Plays, it.PlayedMs, it.Users, it.LastAt = a.plays, a.playedMs, a.users, db.ParseTime(a.last)
		out = append(out, it)
	}
	return out
}

// nameQueries read what names each kind of entry, for a list of IDs: an ID
// column of the entry's own, its title, subtitle and poster. Each looks its
// rows up by ID, one after the other.
var nameQueries = map[string]string{
	"show": `SELECT j.value, h.show_id, h.show_title, '', h.poster_path FROM json_each(?) j
		CROSS JOIN history_items h ON h.id = (SELECT n.id FROM history_items n WHERE n.show_id = j.value ORDER BY n.updated_at DESC LIMIT 1)`,
	"movie": `SELECT j.value, h.movie_id, h.title, COALESCE(h.year, ''), h.poster_path FROM json_each(?) j CROSS JOIN history_items h ON h.id = j.value`,
	"user":  `SELECT j.value, u.id, u.name, '', '' FROM json_each(?) j CROSS JOIN users u ON u.id = j.value`,
	"device": `SELECT j.value, d.id, d.name, trim(u.name || ' · ' || d.platform, ' ·'), '' FROM json_each(?) j
		CROSS JOIN devices d ON d.id = j.value JOIN users u ON u.id = d.user_id`,
}

// names reads the names of every entry of some top lists of one kind, in
// one query.
func (t *Tracker) names(ctx context.Context, kind string, as []agg) (map[sql.NullInt64]StatItem, error) {
	out := map[sql.NullInt64]StatItem{}
	var ids []int64
	for _, a := range as {
		if a.key.Valid {
			ids = append(ids, a.key.Int64)
		}
		if kind == "user" {
			out[a.key] = StatItem{Title: "Deleted user"}
			if a.key.Valid {
				out[a.key] = StatItem{Title: "Deleted user", UserID: new(a.key.Int64)}
			}
		}
	}
	if len(ids) == 0 {
		return out, nil
	}
	type name struct {
		key sql.NullInt64
		it  StatItem
	}
	rows, err := readAll(ctx, t.db, func(rows *sql.Rows, n *name) error {
		var id *int64
		if err := rows.Scan(&n.key, &id, &n.it.Title, &n.it.Subtitle, &n.it.PosterPath); err != nil {
			return err
		}
		switch kind {
		case "show":
			n.it.ShowID = id
		case "movie":
			n.it.MovieID = id
		case "user":
			n.it.UserID = id
		case "device":
			n.it.DeviceID = id
		}
		return nil
	}, nameQueries[kind], jsonText(ids))
	for _, n := range rows {
		out[n.key] = n.it
	}
	return out, err
}

// An edge is a play starting (d 1) or ending (d -1), and how it was sent.
type edge struct {
	at  string
	d   int
	how int
}

// peaks finds the most plays running at once, overall and by mode, by
// sweeping their start and end times.
func peaks(edges []edge) Peaks {
	var ps Peaks
	// Ends sort before starts at the same instant, so back-to-back plays do
	// not count as overlapping.
	sort.Slice(edges, func(i, j int) bool {
		if edges[i].at != edges[j].at {
			return edges[i].at < edges[j].at
		}
		return edges[i].d < edges[j].d
	})
	var all, direct, remux, trans int
	bump := func(p *Peak, n int, at string) bool {
		if n > p.Count {
			tm := db.ParseTime(at)
			p.Count, p.At = n, &tm
			return true
		}
		return false
	}
	ps.All.Converted = new(0)
	for _, e := range edges {
		all += e.d
		// The streams converted now: those running, with this edge's own
		// counted before the mode's total below takes it in.
		converted := remux + trans
		if e.how != playedDirect {
			converted += e.d
		}
		if bump(&ps.All, all, e.at) {
			ps.All.Converted = new(converted)
		}
		switch e.how {
		case playedDirect:
			direct += e.d
			bump(&ps.Direct, direct, e.at)
		case playedRepackaged:
			remux += e.d
			bump(&ps.Remux, remux, e.at)
		default:
			trans += e.d
			bump(&ps.Transcode, trans, e.at)
		}
	}
	return ps
}

// SeriesQuery picks a time series from the daily totals.
type SeriesQuery struct {
	Days   int // 0 is all time
	ByTime bool
	// Split is type, mode, user or network.
	Split string
	// Bucket is day or month.
	Bucket string
	UserID int64
	// LibraryID keeps one library's plays, and Visible only plays of what a
	// person with limits can see. The daily totals don't say what was
	// played, so such a series is counted from the plays themselves, and
	// doesn't outlive trimmed history.
	LibraryID int64
	Visible   *Visible
}

// Series is a time series per split value, over continuous buckets.
type Series struct {
	Buckets []string     `json:"buckets" nullable:"false" doc:"Days (YYYY-MM-DD) or months (YYYY-MM), oldest first."`
	Lines   []SeriesLine `json:"lines" nullable:"false"`
}

type SeriesLine struct {
	Key    string  `json:"key"`
	Label  string  `json:"label"`
	Values []int64 `json:"values" nullable:"false" doc:"Plays, or milliseconds played, per bucket."`
}

var splitColumns = map[string]string{"type": "item_type", "mode": "mode", "user": "user_id", "network": "network"}

var splitLabels = map[string]string{
	"movie": "Movies", "episode": "Episodes", "file": "Other files",
	"direct": "Direct play", "remux": "Direct stream", "audio": "Audio transcode", "transcode": "Transcode",
	"local": "Home network", "tailnet": "Tailnet", "remote": "Internet",
}

// Series reads the daily totals.
func (t *Tracker) Series(ctx context.Context, q SeriesQuery) (Series, error) {
	if q.Visible != nil {
		return t.series(ctx, q)
	}
	return cached(t, fmt.Sprintf("series:%+v", q), func() (Series, error) { return t.series(ctx, q) })
}

func (t *Tracker) series(ctx context.Context, q SeriesQuery) (Series, error) {
	out := Series{Buckets: []string{}, Lines: []SeriesLine{}}
	col, ok := splitColumns[q.Split]
	if !ok {
		col = "item_type"
	}
	if t.db == nil {
		return out, nil
	}
	month := q.Bucket == "month"
	table, bucket := "activity_daily", "local_day"
	if month {
		// Its days rather than its total, as the period may start within it.
		bucket = "substr(local_day, 1, 7)"
	}
	where := "local_day >= ?"
	today, from := t.firstDay(1), t.firstDay(q.Days)
	args := []any{from}
	if from == "" {
		first, err := t.began(ctx)
		if err != nil {
			return out, err
		}
		from = cmp.Or(first, today)
		args = []any{from}
		if month {
			table, bucket, where, args = "activity_monthly", "local_month", "local_month >= ?", []any{from[:7]}
		}
	}
	if q.UserID != 0 {
		where += " AND user_id = ?"
		args = append(args, q.UserID)
	}
	value := "SUM(plays)"
	if q.ByTime {
		value = "SUM(played_ms)"
	}
	query := `SELECT ` + bucket + `, CAST(` + col + ` AS TEXT), ` + value + ` FROM ` + table + ` WHERE ` + where + ` GROUP BY 1, 2`
	if q.Visible != nil || q.LibraryID != 0 {
		// The plays the totals are made of, as rebuildDays counts them.
		bucket := "p.local_day"
		if month {
			bucket = "substr(p.local_day, 1, 7)"
		}
		if col == "user_id" {
			col = "COALESCE(p.user_id, 0)"
		}
		value = "SUM(p.group_latest)"
		if q.ByTime {
			value = "SUM(p.played_ms)"
		}
		where, args = "p.local_day >= ? AND "+finished, []any{from}
		if q.Visible != nil {
			cond, vargs := q.Visible.cond()
			where, args = where+" AND "+cond, append(args, vargs...)
		}
		if q.LibraryID != 0 {
			where += " AND p.library_id = ?"
			args = append(args, q.LibraryID)
		}
		if q.UserID != 0 {
			where += " AND p.user_id = ?"
			args = append(args, q.UserID)
		}
		if col == "item_type" || col == "mode" || col == "network" {
			col = "p." + col
		}
		table := "plays p"
		if q.Visible == nil {
			// A library's are all in one index, read from a day before the
			// first: a play is on the day the server's clock said then.
			table += " INDEXED BY plays_playback_idx"
			if bound, ok := t.dayStart(from, -1); ok {
				where += " AND p.started_at >= ?"
				args = append(args, bound)
			}
		}
		query = `SELECT ` + bucket + `, CAST(` + col + ` AS TEXT), ` + value + ` FROM ` + table + ` WHERE ` + where + ` GROUP BY 1, 2`
	}
	rows, err := t.db.QueryContext(ctx, query, args...)
	if err != nil {
		return out, err
	}
	defer func() { _ = rows.Close() }()
	vals := map[string]map[string]int64{}
	for rows.Next() {
		var b, k string
		var v int64
		if err := rows.Scan(&b, &k, &v); err != nil {
			return out, err
		}
		if vals[k] == nil {
			vals[k] = map[string]int64{}
		}
		vals[k][b] += v
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	// Continuous buckets, so gaps show as zero.
	listed, err := t.daysFrom(from)
	if err != nil {
		return out, err
	}
	if month {
		for i, day := range listed {
			listed[i] = day[:len("2006-01")]
		}
		listed = slices.Compact(listed)
	}
	out.Buckets = append(out.Buckets, listed...)
	keys := make([]string, 0, len(vals))
	totals := map[string]int64{}
	for k, m := range vals {
		keys = append(keys, k)
		for _, v := range m {
			totals[k] += v
		}
	}
	// Biggest first, so the largest series sits at the bottom of a stack.
	sort.Slice(keys, func(i, j int) bool {
		if totals[keys[i]] != totals[keys[j]] {
			return totals[keys[i]] > totals[keys[j]]
		}
		return keys[i] < keys[j]
	})
	for _, k := range keys {
		line := SeriesLine{Key: k, Label: splitLabels[k], Values: make([]int64, len(out.Buckets))}
		if q.Split == "user" {
			line.Label = t.userName(ctx, k)
		}
		if line.Label == "" {
			line.Label = k
		}
		for i, b := range out.Buckets {
			line.Values[i] = vals[k][b]
		}
		out.Lines = append(out.Lines, line)
	}
	return out, nil
}

func (t *Tracker) userName(ctx context.Context, id string) string {
	var name string
	if err := t.db.QueryRowContext(ctx, `SELECT name FROM users WHERE id = ?`, id).Scan(&name); err != nil {
		return "Deleted user"
	}
	return name
}

// Heatmap is plays (or time) by weekday and hour, in the server's time zone.
type Heatmap struct {
	// Values[weekday][hour], weekday 0 is Sunday.
	Values [][]int64 `json:"values" nullable:"false" doc:"Seven rows (Sunday first) of 24 hours."`
	Max    int64     `json:"max"`
}

// HeatmapQuery picks the period and scope of the grid of hours.
type HeatmapQuery struct {
	Days      int // 0 is all time
	ByTime    bool
	UserID    int64
	LibraryID int64
	// Visible counts only plays of what a person with limits can see, afresh
	// each time as their cards are.
	Visible *Visible
}

// Heatmap counts viewings by the weekday and hour they began, or time by the
// hours it was watched in.
func (t *Tracker) Heatmap(ctx context.Context, q HeatmapQuery) (Heatmap, error) {
	if q.Visible != nil {
		return t.heatmap(ctx, q)
	}
	return cached(t, fmt.Sprintf("heat:%+v", q), func() (Heatmap, error) { return t.heatmap(ctx, q) })
}

func (t *Tracker) heatmap(ctx context.Context, q HeatmapQuery) (Heatmap, error) {
	h := Heatmap{Values: make([][]int64, 7)}
	for i := range h.Values {
		h.Values[i] = make([]int64, 24)
	}
	if t.db == nil {
		return h, nil
	}
	where, args := scope(StatsQuery{UserID: q.UserID, LibraryID: q.LibraryID, Visible: q.Visible}, t.since(q.Days), "")
	if q.ByTime {
		return h, t.hoursWatched(ctx, where, args, &h)
	}
	// A viewing is counted once, as the cards count it, on the hour it began:
	// that of its first sitting, whose ID the group has; none for a viewing
	// of one sitting.
	//nolint:gosec // G202: the clauses joined in are fixed text; every value is a bound argument.
	rows, err := t.db.QueryContext(ctx, `
		SELECT COALESCE(g.local_weekday, p.local_weekday), COALESCE(g.local_hour, p.local_hour), COUNT(*)
		FROM plays p LEFT JOIN plays g ON g.id = NULLIF(p.group_id, p.id)
		WHERE `+where+` AND p.group_latest = 1 GROUP BY 1, 2`, args...)
	if err != nil {
		return h, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var wd, hr int
		var v int64
		if err := rows.Scan(&wd, &hr, &v); err != nil {
			return h, err
		}
		if wd >= 0 && wd < 7 && hr >= 0 && hr < 24 {
			h.Values[wd][hr] = v
			h.Max = max(h.Max, v)
		}
	}
	return h, rows.Err()
}

// hoursWatched puts each sitting's time on the hours it ran through, in the
// server's time zone: a three-hour movie begun at nine in the evening is
// watched at nine, ten and eleven, not all at nine. Where in a sitting its
// pauses were is not kept, so its time is spread evenly from its start to
// its stop. One that stood far longer than it played, paused or left open,
// counts from its start on instead.
func (t *Tracker) hoursWatched(ctx context.Context, where string, args []any, h *Heatmap) error {
	//nolint:gosec // G202: the clauses joined in are fixed text; every value is a bound argument.
	rows, err := t.db.QueryContext(ctx, `
		SELECT p.started_at, p.stopped_at, p.played_ms
		FROM plays p INDEXED BY plays_stats_idx WHERE `+where+` AND `+finished+` AND p.played_ms > 0`, args...)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	var cells [7][24]float64
	for rows.Next() {
		var started, stopped string
		var ms int64
		if err := rows.Scan(&started, &stopped, &ms); err != nil {
			return err
		}
		spread(&cells, db.ParseTime(started).In(t.loc), db.ParseTime(stopped).In(t.loc), time.Duration(ms)*time.Millisecond)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for wd := range cells {
		for hr, v := range cells[wd] {
			h.Values[wd][hr] = int64(v + 0.5)
			h.Max = max(h.Max, h.Values[wd][hr])
		}
	}
	return nil
}

// spread adds the time played between from and to, in milliseconds, to the
// hours of the week between them, each by how much of the stretch is in it.
func spread(cells *[7][24]float64, from, to time.Time, played time.Duration) {
	span := to.Sub(from)
	if span < played || span > 2*played+time.Hour {
		span, to = played, from.Add(played)
	}
	for at := from; at.Before(to); {
		// The next hour on the clock, which is what the cell is.
		next := at.Add(time.Hour - time.Duration(at.Minute())*time.Minute - time.Duration(at.Second())*time.Second - time.Duration(at.Nanosecond()))
		if next.After(to) {
			next = to
		}
		cells[at.Weekday()][at.Hour()] += float64(played.Milliseconds()) * float64(next.Sub(at)) / float64(span)
		at = next
	}
}
