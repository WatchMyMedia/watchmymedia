package activity

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"math/rand/v2"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/netguard"
	"watchmymedia/server/internal/probe"

	"net/netip"
)

var words = strings.Fields(`the a of and night day house dark light blue red king queen city river road last first lost found
	star moon sun fire water stone iron glass shadow ghost heart blood wolf bear fox crow storm rain snow winter summer spring
	autumn north south east west line edge end beginning home world story secret promise game war peace time love hate truth
	lie dream sleep wake black white gold silver green young old new little big long short high low deep wild quiet loud
	broken hidden silent fallen rising burning frozen golden empty crimson hollow distant lonely bright savage gentle brave
	mountain ocean forest desert island garden bridge tower castle valley harbor station kingdom empire border signal echo
	mirror window door key letter map clock bell crown sword shield arrow anchor compass lantern candle thread needle`)

func phrase(r *rand.Rand, n int) string {
	ws := make([]string, n)
	for i := range ws {
		w := words[r.IntN(len(words))]
		ws[i] = strings.ToUpper(w[:1]) + w[1:]
	}
	return strings.Join(ws, " ")
}

// seedLiveTV is five years of a household that watches 20 channels a day of
// the 80 it has.
func seedLiveTV(tb testing.TB, conn *sql.DB, end time.Time) {
	tb.Helper()
	if _, err := conn.ExecContext(context.Background(), `
		WITH RECURSIVE days(n) AS (SELECT 0 UNION ALL SELECT n + 1 FROM days WHERE n < 1825),
			channels(c) AS (SELECT 0 UNION ALL SELECT c + 1 FROM channels WHERE c < 19)
		INSERT INTO live_tv_daily (local_day, channel_id, number, name, viewings, played_ms, refused)
		SELECT date(?, '-' || n || ' days'), 'channel-' || ((n * 7 + c) % 80), ((n * 7 + c) % 80) || '.1', 'Channel ' || ((n * 7 + c) % 80), 1 + c % 3, 600000 * (1 + c), c = 0
		FROM days, channels`, end.Format(time.DateOnly)); err != nil {
		tb.Fatal(err)
	}
}

// seedHistory fills the database with n finished plays over five years
// from 12 users, 2,000 movies and 18,000 episodes, the way a busy household
// would have made them: mostly one sitting, sometimes two or three for one
// viewing, mostly at home and direct play.
func seedHistory(tb testing.TB, conn *sql.DB, n int, end time.Time) {
	tb.Helper()
	ctx := context.Background()
	r := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // G404: a fixed seed, so every run seeds the same history
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		tb.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	exec := func(q string, args ...any) {
		if _, err := tx.ExecContext(ctx, q, args...); err != nil {
			tb.Fatal(err)
		}
	}
	for u := 3; u <= 12; u++ {
		exec(`INSERT INTO users (id, name, password_hash) VALUES (?, ?, 'x')`, u, fmt.Sprintf("user%02d", u))
	}
	platforms := []string{"macOS", "iPhone", "Windows", "Android"}
	for u := 1; u <= 12; u++ {
		for d := range 3 {
			p := platforms[(u+d)%len(platforms)]
			exec(`INSERT INTO devices (id, user_id, device_key, name, product, platform, last_ip) VALUES (?, ?, ?, ?, 'WatchMyMedia Web', ?, '')`,
				u*10+d, u, fmt.Sprintf("k%d-%d", u, d), "Chrome on "+p, p)
		}
	}
	type item struct {
		id, show  int64
		typ       string
		duration  int64
		libraryID int64
	}
	var items []item
	id := int64(0)
	add, err := tx.PrepareContext(ctx, `INSERT INTO history_items (id, item_type, item_id, movie_id, show_id, library_id, title, year, show_title, season_number, episode_number)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		tb.Fatal(err)
	}
	defer func() { _ = add.Close() }()
	title := func(args ...any) {
		if _, err := add.ExecContext(ctx, args...); err != nil {
			tb.Fatal(err)
		}
	}
	for m := 1; m <= 2000; m++ {
		id++
		title(id, "movie", m, m, nil, 1, phrase(r, 1+r.IntN(3)), 1950+r.IntN(75), "", nil, nil)
		items = append(items, item{id: id, typ: "movie", duration: int64(85+r.IntN(70)) * 60_000, libraryID: 1})
	}
	ep := 0
	for s := 1; s <= 300; s++ {
		show := phrase(r, 1+r.IntN(3))
		for e := range 60 {
			id++
			ep++
			title(id, "episode", ep, nil, s, 2, phrase(r, 1+r.IntN(4)), nil, show, 1+e/10, 1+e%10)
			items = append(items, item{id: id, show: int64(s), typ: "episode", duration: int64(22+r.IntN(40)) * 60_000, libraryID: 2})
		}
	}
	modes := []string{"direct", "direct", "direct", "direct", "direct", "direct", "direct", "remux", "remux", "audio", "transcode", "transcode"}
	// What Decide writes for each mode, so the statistics read real reasons.
	reasons := map[string]string{
		"direct":    `[]`,
		"remux":     `["client cannot play the mkv container"]`,
		"audio":     `["client cannot decode dts audio","audio converted to EAC3 5.1, which keeps it surround"]`,
		"transcode": `["client cannot decode hevc video","3840x2160 exceeds the client's 1920x1080","bitrate 24000 kb/s exceeds the client's 8000 kb/s"]`,
	}
	ins, err := tx.PrepareContext(ctx, `INSERT INTO plays (public_id, user_id, user_name, device_id, history_item_id, library_id, item_type, show_id,
		state, started_at, stopped_at, last_seen_at, played_ms, paused_ms, start_position_ms, end_position_ms, max_position_ms, duration_ms, completed, end_reason,
		mode, reasons, quality, ip, network, local_day, local_hour, local_weekday, group_id, group_latest, group_started_at, group_played_ms, group_count,
		waits, waited_ms, group_waits, group_waited_ms)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'stopped', ?, ?, ?, ?, 0, ?, ?, ?, ?, ?, 'stopped', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		tb.Fatal(err)
	}
	defer func() { _ = ins.Close() }()
	span := 5 * 365 * 24 * time.Hour
	start := end.Add(-span)
	step := span / time.Duration(n)
	row := int64(0)
	for row < int64(n) {
		it := items[r.IntN(len(items))]
		if r.IntN(10) < 7 { // episodes are most of what gets watched
			it = items[2000+r.IntN(len(items)-2000)]
		}
		user := int64(1 + r.IntN(12))
		device := user*10 + int64(r.IntN(3))
		ip := fmt.Sprintf("192.168.1.%d", 10+user)
		switch r.IntN(10) {
		case 0:
			ip = fmt.Sprintf("203.0.%d.%d", r.IntN(256), r.IntN(256))
		case 1:
			ip = fmt.Sprintf("100.64.%d.%d", r.IntN(4), r.IntN(256))
		}
		mode := modes[r.IntN(len(modes))]
		quality := "original"
		if strings.HasPrefix(ip, "203.") {
			quality = "1080"
		}
		sittings := 1
		if r.IntN(100) < 15 {
			sittings = 2 + r.IntN(2)
		}
		groupID := row + 1
		groupStarted := ""
		var groupPlayed, pos, groupWaits, groupWaited int64
		for s := 0; s < sittings && row < int64(n); s++ {
			row++
			started := start.Add(time.Duration(row) * step)
			if groupStarted == "" {
				groupStarted = db.FormatTime(started)
			}
			played := min(it.duration-pos, int64(5+r.IntN(60))*60_000)
			if s < sittings-1 {
				played = min(played, it.duration/int64(sittings))
			}
			stopped := started.Add(time.Duration(played) * time.Millisecond)
			groupPlayed += played
			from := pos
			pos += played
			last := s == sittings-1
			completed := 0
			if pos >= it.duration*92/100 {
				completed = 1
			}
			var show any
			if it.show > 0 {
				show = it.show
			}
			// One play in ten waited once, and one in fifty often.
			waits, waited := int64(0), int64(0)
			switch {
			case row%50 == 0:
				waits, waited = 4, 9000
			case row%10 == 0:
				waits, waited = 1, 1200
			}
			groupWaits += waits
			groupWaited += waited
			loc := started.UTC()
			_, err := ins.ExecContext(ctx, strconv.FormatInt(row, 36)+"x", user, fmt.Sprintf("user%02d", user), device, it.id, it.libraryID, it.typ, show,
				db.FormatTime(started), db.FormatTime(stopped), db.FormatTime(stopped), played, from, pos, pos, it.duration, completed,
				mode, reasons[mode], quality, ip, netguard.Classify(netip.MustParseAddr(ip)), loc.Format(time.DateOnly), loc.Hour(), int(loc.Weekday()),
				groupID, db.BoolInt(last), groupStarted, groupPlayed, s+1, waits, waited, groupWaits, groupWaited)
			if err != nil {
				tb.Fatal(err)
			}
		}
	}
	// How each started, what it sent, which machine converted it, and what
	// the viewings that waited waited for.
	exec(`UPDATE plays SET startup_ms = 800 + (id * 37) % 6000, bytes_sent = played_ms * 500,
		machine = CASE WHEN mode = 'transcode' AND id % 3 = 0 THEN 'den' ELSE '' END,
		group_cause = CASE WHEN group_waits > 0 THEN CASE id % 3 WHEN 0 THEN 'server' WHEN 1 THEN 'connection' ELSE '' END ELSE '' END,
		cause = CASE WHEN waits > 0 THEN CASE id % 3 WHEN 0 THEN 'server' WHEN 1 THEN 'connection' ELSE '' END ELSE '' END`)
	exec(`INSERT INTO activity_daily (local_day, user_id, item_type, mode, network, plays, played_ms)
		SELECT local_day, COALESCE(user_id, 0), item_type, mode, network, SUM(group_latest), SUM(played_ms) FROM plays GROUP BY 1, 2, 3, 4, 5`)
	exec(`INSERT INTO activity_monthly (local_month, user_id, item_type, mode, network, plays, played_ms)
		SELECT substr(local_day, 1, 7), user_id, item_type, mode, network, SUM(plays), SUM(played_ms) FROM activity_daily GROUP BY 1, 2, 3, 4, 5`)
	if err := tx.Commit(); err != nil {
		tb.Fatal(err)
	}
}

// seedLibrary puts the titles seedHistory's plays are of in the library: a
// file for each movie and episode, a watch state for each person of a third of
// them, most left by a play and some a mark, and Plex's own viewing of half
// of those. Titles have the text and credits real ones do, which a query that
// opened their rows would read past.
func seedLibrary(tb testing.TB, conn *sql.DB) {
	tb.Helper()
	// A film's own probe: three sound tracks and a dozen subtitles.
	info := probe.MediaInfo{Container: "mkv", FormatName: "matroska,webm", DurationMs: 7_200_000, Extended: true, Video: []probe.VideoStream{{Codec: "hevc", Profile: "Main 10", Width: 3840, Height: 2160, Detailed: true}}}
	for i := range 15 {
		if i < 3 {
			info.Audio = append(info.Audio, probe.AudioStream{Index: 1 + i, Codec: "dts", Profile: "DTS-HD MA", Channels: 6, ChannelLayout: "5.1(side)", SampleRate: 48000, Language: "eng", Title: "Surround 5.1"})
		} else {
			info.Subtitles = append(info.Subtitles, probe.SubtitleStream{Index: 1 + i, Codec: "subrip", Language: "eng", Title: "English"})
		}
	}
	probed, err := probe.Encode(&info)
	if err != nil {
		tb.Fatal(err)
	}
	// The titles here come after their history, which would let go of their
	// ids as an earlier title's: that waits until they are in.
	letsGo, err := readAll(context.Background(), conn, func(rows *sql.Rows, query *string) error { return rows.Scan(query) },
		`SELECT sql FROM sqlite_master WHERE type = 'trigger' AND name LIKE '%_leave_old_history'`)
	if err != nil || len(letsGo) != 3 {
		tb.Fatalf("%d triggers let the history of an earlier title go, want 3 (err %v)", len(letsGo), err)
	}
	for _, q := range slices.Concat([]string{
		`DROP TRIGGER movies_leave_old_history`, `DROP TRIGGER shows_leave_old_history`, `DROP TRIGGER episodes_leave_old_history`,
		`INSERT INTO libraries (id, type, name, path) VALUES (1, 'movie', 'Movies', '/movies'), (2, 'tv', 'TV', '/tv')`,
		`INSERT INTO movies (id, library_id, tmdb_id, title, year, overview, credits)
			SELECT movie_id, 1, movie_id, title, year, printf('%.300c', 'x'), printf('%.3000c', 'x') FROM history_items WHERE item_type = 'movie'`,
		`INSERT INTO shows (id, library_id, tmdb_id, title, overview, credits)
			SELECT show_id, 2, show_id, MAX(show_title), printf('%.300c', 'x'), printf('%.3000c', 'x') FROM history_items WHERE show_id IS NOT NULL GROUP BY show_id`,
		`INSERT INTO seasons (show_id, number) SELECT DISTINCT show_id, season_number FROM history_items WHERE show_id IS NOT NULL`,
		`INSERT INTO episodes (id, season_id, show_id, number, title, overview)
			SELECT h.item_id, s.id, h.show_id, h.episode_number, h.title, printf('%.200c', 'x')
			FROM history_items h JOIN seasons s ON s.show_id = h.show_id AND s.number = h.season_number`,
		`INSERT INTO media_files (id, library_id, path, size, mtime, probe, container, video_codec, audio_codec, width, height, movie_id)
			SELECT id, 1, '/movies/' || id || '.mkv', 4000000000 + id * 1000003, '', ?, 'mkv', 'hevc', 'eac3', 3840, 2160, id FROM movies`,
		`INSERT INTO media_files (id, library_id, path, size, mtime, probe, container, video_codec, audio_codec, width, height)
			SELECT 10000 + id, 2, '/tv/' || id || '.mkv', 1000000000 + id, '', ?, 'mkv', 'h264', 'ac3', 1920, 1080 FROM episodes`,
		`INSERT INTO episode_files (episode_id, media_file_id) SELECT id, 10000 + id FROM episodes`,
		`UPDATE plays SET media_file_id = (SELECT CASE WHEN h.item_type = 'movie' THEN h.item_id ELSE 10000 + h.item_id END FROM history_items h WHERE h.id = plays.history_item_id)`,
		`INSERT INTO watch_state (user_id, item_type, item_id, media_file_id, position_ms, duration_ms, completed, updated_at)
			SELECT u.id, i.type, i.id, CASE WHEN (i.id + u.id) % 4 THEN i.file END, CASE WHEN (i.id + u.id) % 9 THEN 0 ELSE 600000 END, 1800000, (i.id + u.id) % 9 != 0,
				strftime('%Y-%m-%dT%H:%M:%fZ', '2026-10-01', '-' || ((i.id * 7 + u.id) % 1500) || ' days')
			FROM users u CROSS JOIN (SELECT 'movie' AS type, id, id AS file FROM movies UNION ALL SELECT 'episode', id, 10000 + id FROM episodes) i
			WHERE (i.id * 31 + u.id * 17) % 3 = 0`,
		`INSERT INTO plex_history_events (machine_identifier, source_epoch, user_id, plex_user_id, source_key, fingerprint, item_type, item_id, title, viewed_at, imported_at)
			SELECT 'm', 'e', user_id, user_id, user_id || item_type || item_id, 'f', item_type, item_id, 'x', '2020-01-01T00:00:00.000Z', '2026-01-01T00:00:00.000Z'
			FROM watch_state WHERE (item_id + user_id) % 2 = 0`,
	}, letsGo) {
		var args []any
		if strings.Contains(q, "?") {
			args = []any{string(probed)}
		}
		if _, err := conn.ExecContext(context.Background(), q, args...); err != nil {
			tb.Fatalf("%s: %v", q, err)
		}
	}
}

// TestHistorySpeed seeds a busy household's history and times each kind
// of history and statistics query. The budgets are 10 ms at the 95th
// percentile for history and search and 50 ms for statistics (which are
// also cached), with the exceptions noted below. `make bench` runs it with 250,000 plays and fails when
// the 95th percentile is over budget. Plain `go test` (CI) uses 50,000 plays
// and fails only when the median is over five times the budget, ten on
// Windows, since shared runners are slow and noisy.
func TestHistorySpeed(t *testing.T) {
	if testing.Short() {
		t.Skip("seeds a large history")
	}
	if raceDetector {
		t.Skip("times queries, which the race detector slows tens of times")
	}
	n, strict := 50_000, os.Getenv("WMM_ACTIVITY_STRICT") == "1"
	if v, err := strconv.Atoi(os.Getenv("WMM_ACTIVITY_PLAYS")); err == nil && v > 0 {
		n = v
	}
	conn := openDB(t)
	end := time.Date(2026, 10, 29, 20, 0, 0, 0, time.UTC)
	begin := time.Now()
	seedHistory(t, conn, n, end)
	seedLibrary(t, conn)
	seedLiveTV(t, conn, end)
	t.Logf("seeded %d plays in %v", n, time.Since(begin).Round(time.Millisecond))
	tr := New(conn, nil, quiet(), Options{Location: time.UTC, Now: func() time.Time { return end }, Config: DefaultConfig()})
	ctx := context.Background()

	// A cursor deep into the history, as after scrolling a long way.
	deep := ""
	for range 200 {
		p, err := tr.History(ctx, Filter{Cursor: deep})
		if err != nil {
			t.Fatal(err)
		}
		deep = p.NextCursor
	}
	fresh := func(f func() error) func() error {
		return func() error {
			tr.version.Add(1) // defeat the statistics cache: time the queries
			return f()
		}
	}
	// An address few plays came from.
	var rare string
	if err := conn.QueryRowContext(ctx, `SELECT ip FROM plays WHERE ip LIKE '203.%' ORDER BY id DESC LIMIT 1`).Scan(&rare); err != nil {
		t.Fatal(err)
	}
	history := func(f Filter) func() error {
		return func() error { _, err := tr.History(ctx, f); return err }
	}
	titles := func(q TitlesQuery) func() error {
		q.Limit = cmp.Or(q.Limit, 50)
		return func() error { _, err := tr.Titles(ctx, q); return err }
	}
	cases := []struct {
		name   string
		budget time.Duration
		run    func() error
	}{
		{"newest 50, grouped", 10 * time.Millisecond, history(Filter{})},
		{"newest 50, every play", 10 * time.Millisecond, history(Filter{Ungrouped: true})},
		{"page 201 by cursor", 10 * time.Millisecond, history(Filter{Cursor: deep})},
		{"one user, 30 days, transcodes", 10 * time.Millisecond, history(Filter{UserID: 3, From: "2026-09-30", Mode: "transcode"})},
		{"search a title word", 10 * time.Millisecond, history(Filter{Q: "winter"})},
		{"search two words", 10 * time.Millisecond, history(Filter{Q: "dark river"})},
		// One or two letters cannot use trigrams: every title is read.
		{"search two letters", 25 * time.Millisecond, history(Filter{Q: "ow"})},
		{"search SxxEyy", 10 * time.Millisecond, history(Filter{Q: "s02e03"})},
		{"search a user", 10 * time.Millisecond, history(Filter{Q: "user07"})},
		{"search an address prefix", 10 * time.Millisecond, history(Filter{Q: "203.0.1"})},
		{"search with no match", 10 * time.Millisecond, history(Filter{Q: "zzzqqq"})},
		// One address, whole: a home address with most of what one person
		// watched, one a single play came from, and one nothing came from.
		// A viewing is at an address when any sitting of it was, so each
		// sitting there is followed to its viewing's row: 16,000 of them at
		// this address with 250,000 plays, which no household's has.
		{"one address at home", 60 * time.Millisecond, history(Filter{IP: "192.168.1.13"})},
		{"one address away", 10 * time.Millisecond, history(Filter{IP: rare})},
		{"an address nothing came from", 10 * time.Millisecond, history(Filter{IP: "198.51.100.1"})},
		{"one address, every play", 10 * time.Millisecond, history(Filter{IP: "192.168.1.13", Ungrouped: true})},
		{"one show's plays", 10 * time.Millisecond, history(Filter{ShowID: 42, Limit: 10})},
		{"one movie's plays", 10 * time.Millisecond, history(Filter{MovieID: 42, Limit: 10})},
		{"newest 50 with day totals", 10 * time.Millisecond, history(Filter{DayTotals: true})},
		{"page 201 with day totals", 10 * time.Millisecond, history(Filter{Cursor: deep, DayTotals: true})},
		{"one user, day totals", 10 * time.Millisecond, history(Filter{UserID: 3, DayTotals: true})},
		{"a title word, day totals", 15 * time.Millisecond, history(Filter{Q: "winter", DayTotals: true})},
		{"plays with trouble", 10 * time.Millisecond, history(Filter{Trouble: true})},
		{"one user's plays with trouble", 10 * time.Millisecond, history(Filter{UserID: 3, Trouble: true, DayTotals: true})},
		{"plays with trouble, 30 days", 10 * time.Millisecond, history(Filter{Trouble: true, Days: 30, DayTotals: true})},
		{"a device's plays with trouble", 15 * time.Millisecond, history(Filter{Q: "chrome", Trouble: true, DayTotals: true})},
		{"a user's name and trouble", 10 * time.Millisecond, history(Filter{Q: "user03", Trouble: true, DayTotals: true})},
		{"a title word and trouble", 15 * time.Millisecond, history(Filter{Q: "winter", Trouble: true, DayTotals: true})},
		{"one reason, 30 days", 10 * time.Millisecond, history(Filter{Reason: "audio-format", Days: 30})},
		{"one reason, 365 days", 50 * time.Millisecond, history(Filter{Reason: "audio-format", Days: 365})},
		// The most it can take: every converted play's reasons are read, and
		// none is found.
		{"a reason no play has, all time", 75 * time.Millisecond, history(Filter{Reason: "subtitles"})},
		{"a device's plays for a reason", 75 * time.Millisecond, history(Filter{Q: "chrome", Reason: "subtitles", DayTotals: true})},
		{"a user's name and a reason", 40 * time.Millisecond, history(Filter{Q: "user03", Reason: "subtitles", DayTotals: true})},
		{"a title word and a reason", 40 * time.Millisecond, history(Filter{Q: "winter", Reason: "subtitles", DayTotals: true})},
		// Sitting by sitting: a reason still reads only the converted ones,
		// and trouble, which only viewings have an index for, reads all.
		{"a reason no play has, every play", 75 * time.Millisecond, history(Filter{Reason: "subtitles", Ungrouped: true, DayTotals: true})},
		{"one reason, every play", 75 * time.Millisecond, history(Filter{Reason: "audio-format", Ungrouped: true, DayTotals: true})},
		{"trouble, every play", 120 * time.Millisecond, history(Filter{Trouble: true, Ungrouped: true, DayTotals: true})},
		{"plays that waited for the connection", 10 * time.Millisecond, history(Filter{Cause: CauseConnection, DayTotals: true})},
		{"one user's that waited for the server", 10 * time.Millisecond, history(Filter{UserID: 3, Cause: CauseServer})},
		// Sitting by sitting it reads them all, as trouble does.
		{"a cause, every play", 120 * time.Millisecond, history(Filter{Cause: CauseConnection, Ungrouped: true, DayTotals: true})},
		{"cards, 30 days", 50 * time.Millisecond, fresh(func() error { _, err := tr.Cards(ctx, StatsQuery{Days: 30}); return err })},
		// 250,000 plays put 50,000 in a year, five times a busy household's.
		{"cards, 365 days", 60 * time.Millisecond, fresh(func() error { _, err := tr.Cards(ctx, StatsQuery{Days: 365}); return err })},
		// Counting conversions reads their own index after the cards': 10 ms
		// more for a year at this size.
		{"cards and conversions, 365 days", 75 * time.Millisecond, fresh(func() error {
			_, err := tr.Cards(ctx, StatsQuery{Days: 365, Conversions: true})
			return err
		})},
		{"cards against 365 days before", 120 * time.Millisecond, fresh(func() error {
			_, err := tr.Cards(ctx, StatsQuery{Days: 365, Compare: true})
			return err
		})},
		{"series by day, 90 days", 50 * time.Millisecond, fresh(func() error { _, err := tr.Series(ctx, SeriesQuery{Days: 90, Split: "type"}); return err })},
		{"series by month, 365 days", 50 * time.Millisecond, fresh(func() error {
			_, err := tr.Series(ctx, SeriesQuery{Days: 365, Split: "type", Bucket: "month"})
			return err
		})},
		{"series by month, all time", 50 * time.Millisecond, fresh(func() error {
			_, err := tr.Series(ctx, SeriesQuery{Split: "mode", Bucket: "month"})
			return err
		})},
		{"heatmap, 365 days", 50 * time.Millisecond, fresh(func() error { _, err := tr.Heatmap(ctx, HeatmapQuery{Days: 365}); return err })},
		// Time is put on the hours it ran through, sitting by sitting.
		{"hours watched, 365 days", 60 * time.Millisecond, fresh(func() error { _, err := tr.Heatmap(ctx, HeatmapQuery{Days: 365, ByTime: true}); return err })},
		{"hours of one library, 365 days", 50 * time.Millisecond, fresh(func() error { _, err := tr.Heatmap(ctx, HeatmapQuery{Days: 365, LibraryID: 2}); return err })},
		// A library's series is counted from the plays: the daily totals
		// don't say what was played.
		{"one library's series, 365 days", 50 * time.Millisecond, fresh(func() error {
			_, err := tr.Series(ctx, SeriesQuery{Days: 365, Split: "type", LibraryID: 2})
			return err
		})},
		{"cards without the peak, 365 days", 50 * time.Millisecond, fresh(func() error {
			_, err := tr.Cards(ctx, StatsQuery{Days: 365, NoPeak: true, NoRecent: true})
			return err
		})},
		{"playback, 30 days", 50 * time.Millisecond, fresh(func() error { _, err := tr.Playback(ctx, PlaybackQuery{Days: 30, Server: true}); return err })},
		// A year reads the year before too, for what it is set against.
		{"playback, 365 days", 120 * time.Millisecond, fresh(func() error { _, err := tr.Playback(ctx, PlaybackQuery{Days: 365, Server: true}); return err })},
		{"one user's playback, 365 days", 50 * time.Millisecond, fresh(func() error { _, err := tr.Playback(ctx, PlaybackQuery{Days: 365, UserID: 3}); return err })},
		{"devices", 50 * time.Millisecond, fresh(func() error { _, err := tr.Devices(ctx); return err })},
		{"one device", 50 * time.Millisecond, fresh(func() error { _, err := tr.Device(ctx, 31); return err })},
		// A home address has a tenth of everything one person watched.
		{"who played from an address", 50 * time.Millisecond, func() error { _, err := tr.Address(ctx, netip.MustParseAddr("192.168.1.13")); return err }},
		{"users", 50 * time.Millisecond, fresh(func() error { _, err := tr.Users(ctx); return err })},
		{"one user", 90 * time.Millisecond, fresh(func() error { _, err := tr.User(ctx, 3); return err })},
		// The library with its viewings: a period's are counted in one pass
		// over the index the cards read, and kept until the history changes.
		// All time reads 250,000 plays that way, as nothing else here does.
		{"titles, 30 days", 150 * time.Millisecond, fresh(titles(TitlesQuery{Days: 30}))},
		{"titles, 365 days", 200 * time.Millisecond, fresh(titles(TitlesQuery{Days: 365}))},
		{"titles, all time", 300 * time.Millisecond, fresh(titles(TitlesQuery{}))},
		// Whether anybody ever finished a title takes all time's too.
		{"titles started and left, 30 days", 350 * time.Millisecond, fresh(titles(TitlesQuery{Days: 30, Filter: TitlesLeft}))},
		// What the next page, another filter or another order takes. The
		// library and what people's own places and marks say are read each
		// time, since nothing tells the statistics when those change: 20,000
		// files, 80,000 places and marks and 40,000 viewings from Plex here,
		// whatever the length of the history.
		{"titles again, all time", 100 * time.Millisecond, titles(TitlesQuery{Sort: "size"})},
		{"titles never watched", 100 * time.Millisecond, titles(TitlesQuery{Days: 30, Filter: TitlesNever, Sort: "size"})},
		// Its lines have a reason each, for which those titles' own viewings
		// are read; an export does that for every line there is.
		{"titles converted every time", 120 * time.Millisecond, titles(TitlesQuery{Days: 365, Filter: TitlesConverted, Limit: 500})},
		{"titles, exported", 150 * time.Millisecond, func() error {
			return tr.EachTitle(ctx, TitlesQuery{Days: 365}, func(TitleLine) error { return nil })
		}},
		// A title's page reads its own viewings, a show's 60 episodes' too.
		{"one show's page", 10 * time.Millisecond, func() error { _, err := tr.Title(ctx, "show", 42); return err }},
		{"one movie's page", 5 * time.Millisecond, func() error { _, err := tr.Title(ctx, "movie", 42); return err }},
		{"Live TV, 30 days", 5 * time.Millisecond, func() error { _, err := tr.LiveTV(ctx, 30); return err }},
		{"Live TV, all time", 50 * time.Millisecond, func() error { _, err := tr.LiveTV(ctx, 0); return err }},
	}
	// Outside make bench the median is judged, not the 95th percentile: of 25
	// runs on a shared runner that is one or two slow ones. On GitHub's
	// Windows runner a title search took 30 ms at the median and 95 ms at the
	// 95th, against 6.4 and 9 ms on an M-series Mac. That VM also runs these
	// queries three to five times slower than a Mac at the median, so it gets
	// twice the slack.
	slack := time.Duration(5)
	if runtime.GOOS == "windows" {
		slack = 10
	}
	if strict {
		slack = 1
	}
	for _, c := range cases {
		if err := c.run(); err != nil { // warm up
			t.Fatalf("%s: %v", c.name, err)
		}
		times := make([]time.Duration, 0, 25)
		for range 25 {
			s := time.Now()
			if err := c.run(); err != nil {
				t.Fatalf("%s: %v", c.name, err)
			}
			times = append(times, time.Since(s))
		}
		slices.Sort(times)
		p50, p95 := times[len(times)/2], times[len(times)*95/100]
		t.Logf("%-32s p50 %8v  p95 %8v", c.name, p50.Round(10*time.Microsecond), p95.Round(10*time.Microsecond))
		judged, which := p50, "median"
		if strict {
			judged, which = p95, "p95"
		}
		if judged > c.budget*slack {
			t.Errorf("%s: %s %v over its %v budget", c.name, which, judged, c.budget*slack)
		}
	}
}
