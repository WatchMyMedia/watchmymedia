package activity

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"watchmymedia/server/internal/db"
)

// CountCap is where history totals stop counting: past it the total shows
// as "10,000+", which keeps the broadest searches fast.
const CountCap = 10_000

// Filter selects history. Zero values mean no filter.
type Filter struct {
	// Q matches titles (any part of three or more characters, or SxxEyy),
	// user and device names, and the start of an IP address.
	Q        string
	UserID   int64
	DeviceID int64
	// IP keeps what came from one address, written as netip.Addr writes it:
	// a viewing any sitting of which did, or with Ungrouped the plays that did.
	IP        string
	Type      string // movie, episode or file
	LibraryID int64
	Mode      string
	Network   string
	// From and To are days in the server's time zone (YYYY-MM-DD), inclusive.
	From, To string
	// Days keeps what started in the last so many days (firstDay), as the
	// statistics of that many days count, and with From and To what both do.
	Days      int
	Completed *bool
	MovieID   int64
	ShowID    int64
	EpisodeID int64
	// Trouble keeps what waited long or often enough to count as trouble.
	Trouble bool
	// Cause keeps what waited mostly for one cause: CauseServer or
	// CauseConnection.
	Cause string
	// Reason keeps what was converted for one kind of reason
	// (playback.ReasonKinds), as the statistics count it.
	Reason string
	// Ungrouped lists every play instead of one row per group.
	Ungrouped bool
	Cursor    string
	Limit     int
	// Visible leaves out plays of what a person with limits can't see.
	Visible *Visible
	// DayTotals also totals each day the page touches.
	DayTotals bool
	// noTotal skips counting, for callers that only want the newest rows.
	noTotal bool
}

// HistoryRow is a play, or for a group its newest play with the group's totals.
type HistoryRow struct {
	ID             int64     `json:"id" doc:"The play; for a group, its newest play."`
	GroupID        int64     `json:"groupId"`
	GroupCount     int64     `json:"groupCount" doc:"Plays in the group; resumed plays of an item join the one they pick up."`
	StartedAt      time.Time `json:"startedAt"`
	Day            string    `json:"day,omitempty" required:"false" doc:"The day startedAt is on, YYYY-MM-DD in the server's time zone: the one the history lists it under, and a page's days and the statistics count it on. A resumed viewing is on the day of its newest play."`
	GroupStartedAt time.Time `json:"groupStartedAt"`
	StoppedAt      time.Time `json:"stoppedAt"`
	User           UserRef   `json:"user"`
	Device         *Device   `json:"device,omitempty"`
	IP             string    `json:"ip"`
	Network        string    `json:"network" enum:"local,tailnet,remote"`
	// Near is the API's, for admins (listHistory and getHistoryGroup): a
	// place is looked up as it is read and never kept with a play.
	Near       string     `json:"near,omitempty" required:"false" doc:"Admins: roughly where an away address is, the town as a rule, while the server looks addresses up."`
	Item       Item       `json:"item"`
	FileID     *int64     `json:"fileId,omitempty"`
	Mode       string     `json:"mode" enum:"direct,remux,audio,transcode"`
	PlayedMs   int64      `json:"playedMs" doc:"Time played; for a group, across the group."`
	PausedMs   int64      `json:"pausedMs"`
	PositionMs int64      `json:"positionMs" doc:"Where it stopped."`
	DurationMs int64      `json:"durationMs"`
	Percent    int        `json:"percent" doc:"Furthest position reached, as a share of the duration."`
	Completed  bool       `json:"completed"`
	EndReason  string     `json:"endReason" enum:"stopped,ended,closed,timeout,terminated"`
	Detail     *PlayExtra `json:"detail,omitempty"`
	Waited
	// Viewing is how much the whole viewing waited, on its newest play.
	Viewing Waited `json:"-"`
}

// PlayExtra is the stream detail of one play.
type PlayExtra struct {
	Stream          Stream    `json:"stream"`
	Auto            *PlayAuto `json:"auto,omitempty" doc:"Automatic quality's steps down, or for a fixed quality those it would have taken."`
	BytesSent       int64     `json:"bytesSent"`
	BufferingMs     int64     `json:"bufferingMs"`
	StartPositionMs int64     `json:"startPositionMs"`
	// Machine is for admins: the route takes it off for anyone else.
	Machine string `json:"machine,omitempty" required:"false" doc:"Admins: the transcoding worker that made the play's stream, by name; absent when this server made it, and for a play from before this was kept."`
}

// Page is one page of history.
type Page struct {
	Items      []HistoryRow `json:"items" nullable:"false"`
	NextCursor string       `json:"nextCursor,omitempty" doc:"Pass back as cursor for the next page; absent on the last page."`
	Total      int64        `json:"total" doc:"Matching rows, counted up to 10,000."`
	// TotalCapped is set when there are more than Total.
	TotalCapped bool   `json:"totalCapped"`
	PlayedMs    int64  `json:"playedMs" doc:"Time played across the matching rows; 0 when the total is capped."`
	Today       string `json:"today,omitempty" required:"false" doc:"The server's day now, YYYY-MM-DD, to call an item's day today or yesterday by."`
	// Days are only there when asked for: they cost a query of their own.
	Days []DayTotal `json:"days,omitempty" required:"false" nullable:"false" doc:"With dayTotals=true: each day this page has rows of, newest first, with everything that day has under the same filters, on this page or not."`
}

// DayTotal is what one day has under a history's filters.
type DayTotal struct {
	Day      string `json:"day" doc:"YYYY-MM-DD in the server's time zone."`
	Plays    int64  `json:"plays" doc:"Rows whose day it is, each viewing once."`
	PlayedMs int64  `json:"playedMs"`
}

var (
	seRe  = regexp.MustCompile(`^s(\d{1,2})(?:e(\d{1,3}))?$`)
	ip4Re = regexp.MustCompile(`^\d{1,3}(\.\d{0,3}){1,3}$`)
	ip6Re = regexp.MustCompile(`^[0-9a-f]{0,4}(:[0-9a-f]{0,4}){1,7}$`)
)

// Search is what a person typed to find history, read: every word is to be
// in the title or the show's, and one like S02E03 names a season and maybe
// an episode.
type Search struct {
	// Text is all of it, folded (db.Fold), without spaces around it.
	Text            string
	Words           []string
	Season, Episode *int64
}

// ParseSearch reads a history search.
func ParseSearch(q string) Search {
	s := Search{Text: db.Fold(strings.TrimSpace(q))}
	for w := range strings.FieldsSeq(s.Text) {
		m := seRe.FindStringSubmatch(w)
		if m == nil {
			s.Words = append(s.Words, w)
			continue
		}
		season, _ := strconv.ParseInt(m[1], 10, 64)
		s.Season = &season
		if m[2] != "" {
			episode, _ := strconv.ParseInt(m[2], 10, 64)
			s.Episode = &episode
		}
	}
	return s
}

// where builds the WHERE clause for f, without the cursor.
func (t *Tracker) where(f Filter) (string, []any) {
	var conds []string
	var args []any
	add := func(c string, a ...any) {
		conds = append(conds, c)
		args = append(args, a...)
	}
	if f.Ungrouped {
		add(finished)
	} else {
		add("p.group_latest = 1")
	}
	if f.UserID != 0 {
		add("p.user_id = ?", f.UserID)
	}
	if f.DeviceID != 0 {
		add("p.device_id = ?", f.DeviceID)
	}
	// A viewing is at every address a sitting of it came from, as who
	// connected from an address counts them (Address).
	if f.IP != "" && f.Ungrouped {
		add("p.ip = ?", f.IP)
	} else if f.IP != "" {
		add("p.group_id IN (SELECT group_id FROM plays INDEXED BY plays_ip_idx WHERE ip = ? AND stopped_at IS NOT NULL)", f.IP)
	}
	if f.Type != "" {
		add("p.item_type = ?", f.Type)
	}
	if f.LibraryID != 0 {
		add("p.library_id = ?", f.LibraryID)
	}
	if f.Mode != "" {
		add("p.mode = ?", f.Mode)
	}
	if f.Network != "" {
		add("p.network = ?", f.Network)
	}
	if f.Completed != nil {
		add("p.completed = ?", db.BoolInt(*f.Completed))
	}
	from, to := t.DayRange(f.From, f.To, f.Days)
	if from != "" {
		add("p.started_at >= ?", from)
	}
	if to != "" {
		add("p.started_at < ?", to)
	}
	if f.Trouble && f.Ungrouped {
		add(playTroubled)
	} else if f.Trouble {
		add(viewingTroubled)
	}
	// What waited at all goes first: the index of viewings that waited is
	// kept by it.
	if f.Cause != "" && f.Ungrouped {
		add("p.waits > 0 AND p.cause = ?", f.Cause)
	} else if f.Cause != "" {
		add("p.group_waits > 0 AND p.group_cause = ?", f.Cause)
	}
	if f.Reason != "" {
		add(converted+" AND "+hasReason, f.Reason)
	}
	switch {
	case f.EpisodeID != 0:
		add("p.history_item_id IN (SELECT id FROM history_items WHERE item_type = 'episode' AND item_id = ?)", f.EpisodeID)
	case f.MovieID != 0:
		add("p.history_item_id IN (SELECT id FROM history_items WHERE movie_id = ?)", f.MovieID)
	case f.ShowID != 0:
		add("p.history_item_id IN (SELECT id FROM history_items WHERE show_id = ?)", f.ShowID)
	}
	if f.Visible != nil {
		c, a := f.Visible.cond()
		add(c, a...)
	}
	return strings.Join(conds, " AND "), args
}

// matches are the plays (p) a filter keeps, as a query reads them.
type matches struct {
	from, where string
	args        []any
	// played is the column with a row's time.
	played string
	// listed is set when where is a list of plays, to be looked up, rather
	// than conditions to find them by.
	listed bool
}

// searched keeps the plays a search matches too, trying each play the query
// reads anyway. The search goes first, as a reason is dear to look for.
func (m matches) searched(arms []arm) matches {
	conds := make([]string, len(arms))
	var args []any
	for i, a := range arms {
		cond, more := a.cond(true)
		conds[i], args = cond, append(args, more...)
	}
	m.where = "(" + strings.Join(conds, " OR ") + ") AND " + m.where
	m.args = append(args, m.args...)
	return m
}

// matches builds them, but for what the filter searches for.
func (t *Tracker) matches(f Filter) matches {
	m := matches{from: "plays p", played: "p.group_played_ms"}
	m.where, m.args = t.where(f)
	if f.Ungrouped {
		m.played = "p.played_ms"
	}
	switch {
	case f.MovieID != 0 || f.ShowID != 0 || f.EpisodeID != 0:
	// Trouble and conversions have indexes of their own, that of trouble for
	// whole viewings only. They are named, as the planner, without
	// statistics, would rather walk all of history in order until it had
	// found enough.
	case (f.Trouble || f.Cause != "") && !f.Ungrouped:
		m.from += " INDEXED BY plays_waited_idx"
	case f.Reason != "":
		m.from += " INDEXED BY plays_conversions_idx"
	}
	return m
}

// An arm is one way a search can match: a list of IDs (as JSON) for a column
// of plays, or a range of addresses.
type arm struct {
	col    string
	ids    string
	lo, hi string
}

// cond renders the arm. With scan set the column is written +col, which
// keeps SQLite from using its index, so the query walks plays newest first
// and tests each row: the right plan when matches are common.
func (a arm) cond(scan bool) (string, []any) {
	col := a.col
	if scan {
		col = "+" + col
	}
	if a.ids != "" {
		return col + " IN (SELECT value FROM json_each(?))", []any{a.ids}
	}
	return "(" + col + " >= ? AND " + col + " < ?)", []any{a.lo, a.hi}
}

// arms resolves a search against the small tables first: titles through
// history_items (trigrams for three or more characters, a look at each below
// that, and SxxEyy), users and devices by name, and an address prefix as a range
// on ip. Alternatives that match nothing are left out, so most searches
// become a single index lookup on plays.
func (t *Tracker) arms(ctx context.Context, q string) ([]arm, error) {
	s := ParseSearch(q)
	q = s.Text
	if q == "" {
		return nil, nil
	}
	var terms, short []string
	var long []any
	for _, w := range s.Words {
		if utf8.RuneCountInString(w) >= 3 {
			terms = append(terms, `"`+strings.ReplaceAll(w, `"`, `""`)+`"`)
			long = append(long, w)
		} else {
			short = append(short, w)
		}
	}
	var conds []string
	var args []any
	if len(terms) > 0 {
		// The few titles whose letters the trigram index knows differently
		// are looked at one by one.
		conds = append(conds, "h.id IN (SELECT rowid FROM history_items_fts WHERE history_items_fts MATCH ? UNION ALL "+
			"SELECT id FROM history_items INDEXED BY history_items_letters_idx WHERE "+db.FoldedApart+
			strings.Repeat(" AND "+holds("title", "show_title"), len(long))+")")
		args = append(args, strings.Join(terms, " "))
		args = append(args, long...)
	} else if len(short) > 0 {
		conds = append(conds, holds("h.title", "h.show_title"))
		args = append(args, strings.Join(short, " "))
	}
	if s.Season != nil {
		conds = append(conds, "h.season_number = ?")
		args = append(args, *s.Season)
		if s.Episode != nil {
			conds = append(conds, "h.episode_number = ?")
			args = append(args, *s.Episode)
		}
	}
	var out []arm
	add := func(col, query string, args ...any) error {
		ids, err := readAll(ctx, t.db, func(rows *sql.Rows, id *int64) error { return rows.Scan(id) }, query, args...)
		if len(ids) > 0 {
			out = append(out, arm{col: col, ids: jsonText(ids)})
		}
		return err
	}
	if len(conds) > 0 {
		if err := add("p.history_item_id", "SELECT h.id FROM history_items h WHERE "+strings.Join(conds, " AND "), args...); err != nil {
			return nil, err
		}
	}
	if s.Season == nil {
		if err := add("p.user_id", "SELECT id FROM users WHERE "+holds("name"), q); err != nil {
			return nil, err
		}
		if err := add("p.device_id", "SELECT id FROM devices WHERE "+holds("name", "platform", "product"), q); err != nil {
			return nil, err
		}
	}
	if ip4Re.MatchString(q) || (strings.Contains(q, ":") && ip6Re.MatchString(q)) {
		// Addresses are stored as text, so a typed prefix is a range.
		out = append(out, arm{col: "p.ip", lo: q, hi: q[:len(q)-1] + string(rune(q[len(q)-1]+1))})
	}
	return out, nil
}

// holds is the condition that one of the columns has the text bound to it
// somewhere. They are folded in one go, a line each, as that is what costs.
func holds(cols ...string) string {
	return "instr(fold(" + strings.Join(cols, " || char(10) || ") + "), ?) > 0"
}

// dayStart is the UTC instant a local day starts, plus offset days. Clocks
// that change at midnight skip it or have it twice: the day then starts at
// one o'clock, or at the first of the two.
func (t *Tracker) dayStart(day string, offset int) (string, bool) {
	if day == "" {
		return "", false
	}
	d, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return "", false
	}
	d = d.AddDate(0, 0, offset)
	start := time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, t.loc)
	if start.Day() != d.Day() {
		start = start.Add(time.Hour)
	} else if earlier := start.Add(-time.Hour); earlier.Day() == d.Day() {
		start = earlier
	}
	return db.FormatTime(start), true
}

// DayRange is the stored times that a history kept to its last so many days
// (0 is all of them), and to those from one day to another, lies between: at
// or after start, and before end. A day that is empty or isn't one leaves
// its side open, as "".
func (t *Tracker) DayRange(from, to string, days int) (start, end string) {
	start, _ = t.dayStart(from, 0)
	end, _ = t.dayStart(to, 1)
	return max(start, t.since(days)), end
}

// cursor is the last row of a page: where it stands in the list's order, as
// the text the list sorts by (when a play started, for the history), and
// which row it is.
type cursor struct {
	place string
	id    int64
}

func encodeCursor(c cursor) string {
	return base64.RawURLEncoding.EncodeToString([]byte(c.place + "|" + strconv.FormatInt(c.id, 10)))
}

func decodeCursor(s string) (cursor, bool) {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return cursor{}, false
	}
	at := strings.LastIndexByte(string(b), '|')
	if at < 0 {
		return cursor{}, false
	}
	n, err := strconv.ParseInt(string(b[at+1:]), 10, 64)
	return cursor{place: string(b[:at]), id: n}, err == nil
}

// ErrBadCursor is returned for a cursor this server did not make.
var ErrBadCursor = errors.New("invalid cursor")

var rowColumns = `p.id, COALESCE(p.group_id, p.id), p.group_count, p.started_at, COALESCE(p.group_started_at, p.started_at), COALESCE(p.stopped_at, p.last_seen_at),
	p.user_id, p.user_name, p.device_id, COALESCE(d.name, ''), COALESCE(d.product, ''), COALESCE(d.platform, ''), p.ip, p.network, p.media_file_id, p.mode,
	p.played_ms, p.group_played_ms, p.paused_ms, p.end_position_ms, p.max_position_ms, p.duration_ms, p.completed, COALESCE(p.end_reason, ''),
	h.item_type, h.item_id, h.movie_id, h.show_id, h.library_id, h.title, h.show_title, h.season_number, h.episode_number, h.year, h.poster_path, h.art_path,
	p.reasons, p.source, p.stream, p.encoder, p.quality, p.auto, p.bytes_sent, p.buffering_ms, p.start_position_ms, p.local_day,
	p.waits, p.waited_ms, p.startup_ms, COALESCE(` + playTroubled + `, 0), p.cause,
	p.group_waits, p.group_waited_ms, p.group_startup_ms, COALESCE(` + viewingTroubled + `, 0), p.group_cause, p.machine`

// rowTables joins what rowColumns reads to plays (p).
const rowTables = `
	JOIN history_items h ON h.id = p.history_item_id
	LEFT JOIN devices d ON d.id = p.device_id`

// rowsPicked reads the history rows of the plays a query picks, newest
// first. The query runs by itself first, so the planner picks from an index
// of plays rather than starting from the joined tables, and its plays are
// then looked up one by one: CROSS JOIN keeps the planner from walking all
// of history to have the rows in order.
func (t *Tracker) rowsPicked(ctx context.Context, grouped bool, pick string, args ...any) ([]HistoryRow, error) {
	return readAll(ctx, t.db, func(rows *sql.Rows, r *HistoryRow) error {
		var err error
		*r, err = scanRow(rows, grouped, false)
		return err
	}, `
		WITH page AS MATERIALIZED (`+pick+`)
		SELECT `+rowColumns+`
		FROM page CROSS JOIN plays p ON p.id = page.id`+rowTables+`
		ORDER BY p.started_at DESC, p.id DESC`, args...)
}

func scanRow(rows *sql.Rows, grouped, detail bool) (HistoryRow, error) {
	var (
		r                                HistoryRow
		started, groupStarted, stopped   string
		userID, deviceID, fileID         sql.NullInt64
		devName, devProduct, devPlatform string
		played, groupPlayed, maxPos      int64
		completed                        int64
		reasons, source, stream, auto    string
		extra                            PlayExtra
	)
	err := rows.Scan(&r.ID, &r.GroupID, &r.GroupCount, &started, &groupStarted, &stopped,
		&userID, &r.User.Name, &deviceID, &devName, &devProduct, &devPlatform, &r.IP, &r.Network, &fileID, &r.Mode,
		&played, &groupPlayed, &r.PausedMs, &r.PositionMs, &maxPos, &r.DurationMs, &completed, &r.EndReason,
		&r.Item.Type, &r.Item.ItemID, &r.Item.MovieID, &r.Item.ShowID, &r.Item.LibraryID, &r.Item.Title, &r.Item.ShowTitle,
		&r.Item.SeasonNumber, &r.Item.EpisodeNumber, &r.Item.Year, &r.Item.PosterPath, &r.Item.ArtPath,
		&reasons, &source, &stream, &extra.Stream.Encoder, &extra.Stream.Quality, &auto, &extra.BytesSent, &extra.BufferingMs, &extra.StartPositionMs, &r.Day,
		&r.Waits, &r.WaitedMs, &r.StartupMs, &r.Trouble, &r.Cause,
		&r.Viewing.Waits, &r.Viewing.WaitedMs, &r.Viewing.StartupMs, &r.Viewing.Trouble, &r.Viewing.Cause, &extra.Machine)
	if err != nil {
		return r, err
	}
	r.StartedAt, r.GroupStartedAt, r.StoppedAt = db.ParseTime(started), db.ParseTime(groupStarted), db.ParseTime(stopped)
	r.User.ID = userID.Int64
	if deviceID.Valid {
		r.Device = &Device{ID: deviceID.Int64, Name: devName, Product: devProduct, Platform: devPlatform}
	}
	if fileID.Valid {
		r.FileID = &fileID.Int64
	}
	// Below zero is what is left of an id another title has now, which opens
	// nothing: the row has only the name it was played under.
	if id := r.Item.ItemID; r.Item.Type == "episode" && id > 0 {
		r.Item.EpisodeID = &id
	}
	r.PlayedMs = played
	if grouped {
		r.PlayedMs, r.Waited = groupPlayed, r.Viewing
	} else {
		r.GroupCount = 1
	}
	if r.DurationMs > 0 {
		r.Percent = int(min(100, maxPos*100/r.DurationMs))
	}
	r.Completed = completed == 1
	if r.Completed {
		r.Percent = 100
	}
	if detail {
		extra.Stream.Mode = r.Mode
		_ = json.Unmarshal([]byte(reasons), &extra.Stream.Reasons)
		if extra.Stream.Reasons == nil {
			extra.Stream.Reasons = []string{}
		}
		_ = json.Unmarshal([]byte(source), &extra.Stream.Source)
		_ = json.Unmarshal([]byte(stream), &extra.Stream.Stream)
		if auto != "" {
			var a PlayAuto
			if json.Unmarshal([]byte(auto), &a) == nil {
				extra.Auto = &a
				if a.On {
					extra.Stream.Step = a.Step
				}
			}
		}
		r.Detail = &extra
	}
	return r, nil
}

// denseAt is the number of matches above which a search walks plays newest
// first; below it the matches are collected through their indexes and sorted.
const denseAt = 2000

// lookUp is the most plays a search for a reason looks up one by one, whose
// reasons it then reads; one that matches more reads every converted play,
// which are in an index with theirs.
const lookUp = 10_000

// narrow says whether a search among plays that had trouble, or were
// converted for a reason, tries those plays rather than looking up what it
// finds. Few had trouble. For a reason it depends on what the search finds,
// which their indexes count, but titles have one only for whole viewings.
func (t *Tracker) narrow(ctx context.Context, f Filter, arms []arm) (bool, error) {
	if f.Trouble || f.Cause != "" || (f.Reason != "" && f.Ungrouped) {
		return true, nil
	}
	if f.Reason == "" {
		return false, nil
	}
	for _, a := range arms {
		cond, args := a.cond(false)
		var n int
		if err := t.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM (SELECT 1 FROM plays p WHERE p.group_latest = 1 AND `+cond+` LIMIT ?)`,
			append(args, lookUp+1)...).Scan(&n); err != nil || n > lookUp {
			return err == nil, err
		}
	}
	return false, nil
}

// History returns a page of history, newest first.
func (t *Tracker) History(ctx context.Context, f Filter) (Page, error) {
	page := Page{Items: []HistoryRow{}, Today: t.Today()}
	if t.db == nil {
		return page, nil
	}
	if f.Limit <= 0 || f.Limit > 500 {
		f.Limit = 50
	}
	var c cursor
	if f.Cursor != "" {
		var ok bool
		if c, ok = decodeCursor(f.Cursor); !ok {
			return page, ErrBadCursor
		}
	}
	m := t.matches(f)
	arms, err := t.arms(ctx, f.Q)
	if err != nil {
		return page, err
	}
	if f.Q != "" && len(arms) == 0 {
		return page, nil
	}
	if len(arms) > 0 {
		narrow, err := t.narrow(ctx, f, arms)
		if err != nil {
			return page, err
		}
		if narrow {
			m, arms = m.searched(arms), nil
		}
	}

	// The total, capped. A search needs it to choose its plan, so it is
	// counted on every page; otherwise only on the first.
	if (f.Cursor == "" && !f.noTotal) || len(arms) > 0 {
		from := m.from
		if len(arms) > 0 {
			from = "plays p" // each arm has its own index
		}
		inner := `SELECT p.id, ` + m.played + ` AS x FROM ` + from + ` WHERE ` + m.where
		q, qargs := inner, slices.Clone(m.args)
		if len(arms) > 0 {
			qargs = nil
			// One index lookup per arm, each capped (SQLite would otherwise
			// finish the first arm before the outer LIMIT applies), then
			// deduplicated.
			parts := make([]string, len(arms))
			for i, a := range arms {
				cond, cargs := a.cond(false)
				parts[i] = "SELECT * FROM (" + inner + " AND " + cond + " LIMIT ?)"
				qargs = append(append(append(qargs, m.args...), cargs...), CountCap+1)
			}
			q = strings.Join(parts, " UNION ")
		}
		var n, ms int64
		if err := t.db.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(x), 0) FROM (`+q+` LIMIT ?)`, append(qargs, CountCap+1)...).Scan(&n, &ms); err != nil {
			return page, err
		}
		if f.Cursor == "" && !f.noTotal {
			page.Total, page.PlayedMs = n, ms
			if n > CountCap {
				page.Total, page.TotalCapped, page.PlayedMs = CountCap, true, 0
			}
		}
		switch {
		case n == 0:
			return page, nil
		case n > denseAt && len(arms) > 0:
			m = m.searched(arms)
		case len(arms) > 0:
			var conds []string
			var cargs []any
			for _, a := range arms {
				cond, a := a.cond(false)
				conds = append(conds, `SELECT p.id FROM plays p WHERE `+m.where+` AND `+cond)
				cargs = append(append(cargs, m.args...), a...)
			}
			m = matches{from: "plays p", where: "p.id IN (" + strings.Join(conds, " UNION ") + ")", args: cargs, played: m.played, listed: true}
		}
	}
	pick, pargs := `SELECT p.id FROM `+m.from+` WHERE `+m.where, slices.Clone(m.args)
	if f.Cursor != "" {
		pick += " AND (p.started_at, p.id) < (?, ?)"
		pargs = append(pargs, c.place, c.id)
	}
	rows, err := t.rowsPicked(ctx, !f.Ungrouped, pick+` ORDER BY p.started_at DESC, p.id DESC LIMIT ?`, append(pargs, f.Limit+1)...)
	if err != nil {
		return page, err
	}
	page.Items = append(page.Items, rows...)
	if len(page.Items) > f.Limit {
		page.Items = page.Items[:f.Limit]
		last := page.Items[len(page.Items)-1]
		page.NextCursor = encodeCursor(cursor{place: db.FormatTime(last.StartedAt), id: last.ID})
	}
	if f.DayTotals && len(page.Items) > 0 {
		if page.Days, err = t.dayTotals(ctx, m, page.Items); err != nil {
			return page, err
		}
	}
	return page, nil
}

// dayTotals totals the days a page's rows started on, over every match
// there is. A page's rows are next to each other in the history, so reading
// from its oldest day to its newest reads little more than the page did:
// the rest of those two days.
func (t *Tracker) dayTotals(ctx context.Context, m matches, items []HistoryRow) ([]DayTotal, error) {
	first, last := items[len(items)-1].Day, items[0].Day
	for _, r := range items {
		first, last = min(first, r.Day), max(last, r.Day)
	}
	// The rows' own days decide. The times only bound what is read, with a
	// day to spare for plays from when the server was in another time zone.
	from, _ := t.dayStart(first, -1)
	to, _ := t.dayStart(last, 2)
	started := "p.started_at"
	if m.listed {
		// Look those plays up rather than walk the days.
		started = "+p.started_at"
	}
	//nolint:gosec // G202: the clauses joined in are fixed text; every value is a bound argument.
	return readAll(ctx, t.db, func(rows *sql.Rows, d *DayTotal) error { return rows.Scan(&d.Day, &d.Plays, &d.PlayedMs) }, `
		SELECT p.local_day, COUNT(*), SUM(`+m.played+`) FROM `+m.from+`
		WHERE `+m.where+` AND `+started+` >= ? AND `+started+` < ? AND +p.local_day BETWEEN ? AND ?
		GROUP BY +p.local_day ORDER BY 1 DESC`, append(slices.Clone(m.args), from, to, first, last)...)
}

// Group returns every play of a group, oldest first, with stream detail.
// userID limits it to one user's plays (0 for any).
func (t *Tracker) Group(ctx context.Context, groupID, userID int64) ([]HistoryRow, error) {
	out := []HistoryRow{}
	if t.db == nil {
		return out, nil
	}
	q := `SELECT ` + rowColumns + `
		FROM plays p` + rowTables + `
		WHERE p.group_id = ? AND p.stopped_at IS NOT NULL`
	args := []any{groupID}
	if userID != 0 {
		q += " AND p.user_id = ?"
		args = append(args, userID)
	}
	rows, err := readAll(ctx, t.db, func(rows *sql.Rows, r *HistoryRow) error {
		var err error
		*r, err = scanRow(rows, false, true)
		return err
	}, q+" ORDER BY p.started_at, p.id", args...)
	return append(out, rows...), err
}

// Each calls fn for every row matching f, newest first, up to max rows;
// for exports.
func (t *Tracker) Each(ctx context.Context, f Filter, max int, fn func(HistoryRow) error) error {
	f.Limit, f.Cursor, f.DayTotals, f.noTotal = 500, "", false, true
	n := 0
	for {
		page, err := t.History(ctx, f)
		if err != nil {
			return err
		}
		for _, r := range page.Items {
			if n >= max {
				return nil
			}
			if err := fn(r); err != nil {
				return err
			}
			n++
		}
		if page.NextCursor == "" {
			return nil
		}
		f.Cursor = page.NextCursor
	}
}
