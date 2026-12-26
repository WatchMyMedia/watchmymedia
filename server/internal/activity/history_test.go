package activity

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"watchmymedia/server/internal/db"
)

func titles(p Page) []string {
	var out []string
	for _, r := range p.Items {
		t := r.Item.Title
		if r.Item.ShowTitle != "" {
			t = r.Item.ShowTitle + " " + r.Item.Title
		}
		out = append(out, t)
	}
	return out
}

// seedSmall plays a few things: Ann watches Breaking Bad and Heat at home,
// Bob watches The Bear from outside.
func seedSmall(t *testing.T) (*Tracker, *clock) {
	tr, c, _ := newTracker(t, noMin())
	bb := func(e int64, title string) Item { return episode(100+e, 10, "Breaking Bad", title, 1, e) }
	play(t, tr, c, playOpts{user: 1, item: bb(1, "Pilot"), length: 3 * time.Minute, device: "ann-mac"})
	c.add(time.Hour)
	play(t, tr, c, playOpts{user: 1, item: bb(2, "Cat's in the Bag..."), length: 3 * time.Minute, device: "ann-mac"})
	c.add(time.Hour)
	play(t, tr, c, playOpts{user: 2, item: episode(200, 20, "The Bear", "System", 1, 1), length: 3 * time.Minute, ip: "203.0.113.7", device: "bob-phone", mode: "transcode"})
	c.add(time.Hour)
	play(t, tr, c, playOpts{user: 1, item: movie(1, "Heat"), length: 3 * time.Minute, device: "ann-tv", ip: "100.100.1.2"})
	c.add(time.Hour)
	return tr, c
}

func TestHistorySearch(t *testing.T) {
	tr, _ := seedSmall(t)
	ctx := context.Background()
	for _, tc := range []struct {
		q    string
		want []string
	}{
		{"", []string{"Heat", "The Bear System", "Breaking Bad Cat's in the Bag...", "Breaking Bad Pilot"}},
		{"break", []string{"Breaking Bad Cat's in the Bag...", "Breaking Bad Pilot"}},
		{"BREAKING bad", []string{"Breaking Bad Cat's in the Bag...", "Breaking Bad Pilot"}},
		{"breaking s01e02", []string{"Breaking Bad Cat's in the Bag..."}},
		{"s1", []string{"The Bear System", "Breaking Bad Cat's in the Bag...", "Breaking Bad Pilot"}},
		{"he", []string{"Heat", "The Bear System", "Breaking Bad Cat's in the Bag..."}},                           // two letters: a look at each title
		{"bob", []string{"The Bear System"}},                                                                      // a user
		{"safari", []string{"Heat", "The Bear System", "Breaking Bad Cat's in the Bag...", "Breaking Bad Pilot"}}, // a device
		{"203.0.", []string{"The Bear System"}},                                                                   // an address prefix
		{"100.100.1.2", []string{"Heat"}},
		{"nothing like this", nil},
	} {
		p, err := tr.History(ctx, Filter{Q: tc.q})
		if err != nil {
			t.Fatalf("%q: %v", tc.q, err)
		}
		if got := titles(p); !equal(got, tc.want) || p.Total != int64(len(tc.want)) {
			t.Errorf("%q = %v (total %d), want %v", tc.q, got, p.Total, tc.want)
		}
	}
	// Filters.
	for name, tc := range map[string]struct {
		f    Filter
		want int
	}{
		"user":      {Filter{UserID: 2}, 1},
		"type":      {Filter{Type: "movie"}, 1},
		"mode":      {Filter{Mode: "transcode"}, 1},
		"network":   {Filter{Network: "tailnet"}, 1},
		"remote":    {Filter{Network: "remote"}, 1},
		"show":      {Filter{ShowID: 10}, 2},
		"episode":   {Filter{EpisodeID: 102}, 1},
		"movie":     {Filter{MovieID: 1}, 1},
		"day":       {Filter{From: "2026-10-29", To: "2026-10-29"}, 4},
		"no days":   {Filter{From: "2026-10-30"}, 0},
		"completed": {Filter{Completed: new(true)}, 0},
	} {
		p, err := tr.History(ctx, tc.f)
		if err != nil || len(p.Items) != tc.want {
			t.Errorf("%s: %d rows (%v), want %d", name, len(p.Items), err, tc.want)
		}
	}
}

// Days stay whole where clocks change: one of 23 hours or 25, one whose
// midnight doesn't happen, and one that has it twice.
func TestDaysWhereClocksChange(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ zone, today, hour string }{
		{"America/New_York", "2026-03-10", "00:30"}, // on from 2 to 3 on the 8th
		{"America/New_York", "2026-11-02", "00:30"}, // back from 2 to 1 on the 1st
		{"America/Santiago", "2026-09-07", "12:00"}, // on from midnight to 1 on the 6th
		{"Asia/Amman", "2021-10-30", "23:30"},       // back from 1 to midnight on the 29th
	} {
		loc, err := time.LoadLocation(tc.zone)
		if err != nil {
			t.Fatal(err)
		}
		now, err := time.ParseInLocation("2006-01-02 15:04", tc.today+" "+tc.hour, loc)
		if err != nil {
			t.Fatal(err)
		}
		c := &clock{t: now.UTC()}
		tr := New(openDB(t), nil, quiet(), Options{Now: c.now, Location: loc})
		tr.SetConfig(noMin())
		today, _ := time.Parse(time.DateOnly, tc.today)
		var starts []time.Time
		for days := 1; days <= 4; days++ {
			want := today.AddDate(0, 0, 1-days).Format(time.DateOnly)
			at := db.ParseTime(tr.since(days)).In(loc)
			if tr.firstDay(days) != want || at.Format(time.DateOnly) != want {
				t.Errorf("%s: %d days start %s, want on %s", tc.zone, days, at, want)
			}
			if last := at.Add(-time.Millisecond); last.Format(time.DateOnly) == want {
				t.Errorf("%s: %s starts at %s, after %s", tc.zone, want, at, last)
			}
			starts = append(starts, at)
		}
		// History goes back further than any period here and the one before.
		c.t = now.AddDate(0, 0, -10).UTC()
		play(t, tr, c, playOpts{user: 1, item: movie(99, "Heat"), length: 30 * time.Second})
		// Each day's first minute, and the last before it.
		for i, at := range starts {
			for j, when := range []time.Time{at, at.Add(-time.Minute)} {
				c.t = when.UTC()
				play(t, tr, c, playOpts{user: 1, item: movie(int64(1+2*i+j), "Heat"), length: 30 * time.Second})
			}
		}
		c.t = now.UTC()
		for days := 1; days <= 4; days++ {
			cards, err := tr.Cards(t.Context(), StatsQuery{Days: days, Compare: true})
			if err != nil {
				t.Fatal(err)
			}
			s, err := tr.Series(t.Context(), SeriesQuery{Days: days})
			if err != nil {
				t.Fatal(err)
			}
			var sum int64
			for _, l := range s.Lines {
				for _, v := range l.Values {
					sum += v
				}
			}
			// Two a day, but today's first alone, and the last of the day
			// before them all.
			total := func(days int) int64 { return int64(min(2*days-1, 8)) }
			if want := total(days); cards.Plays != want || sum != want {
				t.Errorf("%s: %d days have %d plays, %d by the day, want %d", tc.zone, days, cards.Plays, sum, want)
			}
			if want := total(2*days) - total(days); cards.Previous.Plays != want {
				t.Errorf("%s: the %d days before have %d plays, want %d", tc.zone, days, cards.Previous.Plays, want)
			}
			if len(slices.Compact(s.Buckets)) != days || !slices.IsSorted(s.Buckets) || s.Buckets[days-1] != tc.today {
				t.Errorf("%s: %d days are %q", tc.zone, days, s.Buckets)
			}
		}
	}
}

// Searches of a history long enough for each way there is to run one.
func TestHistorySearchWithFilters(t *testing.T) {
	if raceDetector {
		t.Skip("one goroutine reading, which the race detector only slows, tens of times")
	}
	t.Parallel()
	conn := openDB(t)
	end := time.Date(2026, 10, 29, 20, 0, 0, 0, time.UTC)
	seedHistory(t, conn, 15_000, end)
	tr := New(conn, nil, quiet(), Options{Location: time.UTC, Now: func() time.Time { return end }})
	t.Run("matching most plays", func(t *testing.T) { searchMostPlays(t, tr) })
	t.Run("with trouble or a reason", func(t *testing.T) { searchTroubleAndReasons(t, tr) })
}

// A search most of the history matches keeps to the other filters too.
func searchMostPlays(t *testing.T, tr *Tracker) {
	for _, f := range []Filter{{Q: "chrome"}, {Q: "chrome", Type: "episode"}, {Q: "chrome", Type: "episode", Trouble: true}, {Q: "chrome", Type: "movie", Mode: "transcode", DayTotals: true}} {
		p, err := tr.History(t.Context(), f)
		if err != nil {
			t.Fatalf("%+v: %v", f, err)
		}
		if (p.Total <= denseAt) != (f.Mode != "" || f.Trouble) || len(p.Items) != int(min(p.Total, 50)) {
			t.Errorf("%+v finds %d", f, p.Total)
		}
		for _, r := range p.Items {
			if f.Type != "" && r.Item.Type != f.Type || f.Mode != "" && r.Mode != f.Mode || f.Trouble && !r.Trouble {
				t.Fatalf("%+v found %s %s", f, r.Item.Type, r.Mode)
			}
		}
	}
}

// A search among the plays that had trouble, or were converted for a reason,
// finds the ones that are in both, whether it reads those plays or looks up
// what it matches.
func searchTroubleAndReasons(t *testing.T, tr *Tracker) {
	all := func(f Filter) (ids []int64) {
		t.Helper()
		if err := tr.Each(t.Context(), f, 20_000, func(r HistoryRow) error { ids = append(ids, r.ID); return nil }); err != nil {
			t.Fatalf("%+v: %v", f, err)
		}
		return ids
	}
	filters := []Filter{{Trouble: true}, {Reason: "audio-format"}, {Reason: "subtitles"}, {Trouble: true, Reason: "resolution"}}
	for _, ungrouped := range []bool{false, true} {
		kept := make([][]int64, len(filters))
		for i, f := range filters {
			f.Ungrouped = ungrouped
			kept[i] = all(f)
		}
		for q, narrow := range map[string]bool{"chrome": true, "user03": false, "winter": false, "203.0.1": false, "ow": false} {
			matched := map[int64]bool{}
			for _, id := range all(Filter{Q: q, Ungrouped: ungrouped}) {
				matched[id] = true
			}
			arms, err := tr.arms(t.Context(), q)
			if err != nil {
				t.Fatal(err)
			}
			for i, f := range filters {
				f.Q, f.Ungrouped, f.DayTotals = q, ungrouped, true
				want := slices.DeleteFunc(slices.Clone(kept[i]), func(id int64) bool { return !matched[id] })
				if got := all(f); !slices.Equal(got, want) {
					t.Errorf("%+v finds %d plays, want %d", f, len(got), len(want))
				}
				p, err := tr.History(t.Context(), f)
				if err != nil || p.Total != int64(len(want)) || (len(p.Days) > 0) != (len(want) > 0) {
					t.Errorf("%+v counts %d (%v), want %d", f, p.Total, err, len(want))
				}
				if got, err := tr.narrow(t.Context(), f, arms); err != nil || got != (narrow || f.Trouble || ungrouped) {
					t.Errorf("%+v reads the plays the filter keeps: %v, %v", f, got, err)
				}
			}
		}
	}
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestHistoryPaging(t *testing.T) {
	tr, _ := seedSmall(t)
	ctx := context.Background()
	var all []string
	cursor := ""
	for range 3 {
		p, err := tr.History(ctx, Filter{Limit: 3, Cursor: cursor})
		if err != nil {
			t.Fatal(err)
		}
		if cursor == "" && (p.Total != 4 || p.PlayedMs != 4*3*60_000) {
			t.Errorf("first page totals = %d, %d", p.Total, p.PlayedMs)
		}
		all = append(all, titles(p)...)
		cursor = p.NextCursor
		if cursor == "" {
			break
		}
	}
	if len(all) != 4 || all[0] != "Heat" || all[3] != "Breaking Bad Pilot" {
		t.Errorf("paged = %v", all)
	}
	if _, err := tr.History(ctx, Filter{Cursor: "!!"}); !errors.Is(err, ErrBadCursor) {
		t.Errorf("bad cursor: %v", err)
	}
}

func TestDeleteAndRegroup(t *testing.T) {
	tr, c, conn := newTracker(t, noMin())
	ctx := context.Background()
	heat := movie(1, "Heat")
	a := play(t, tr, c, playOpts{user: 1, item: heat, length: 10 * time.Minute})
	b := play(t, tr, c, playOpts{user: 1, item: heat, from: 10 * time.Minute, length: 10 * time.Minute})
	cc := play(t, tr, c, playOpts{user: 1, item: heat, from: 20 * time.Minute, length: 10 * time.Minute})
	ra, _ := readRow(t, conn, a)
	rb, _ := readRow(t, conn, b)
	if rc, _ := readRow(t, conn, cc); rc.groupCount != 3 {
		t.Fatalf("group = %+v", rc)
	}
	rows, err := tr.Group(ctx, ra.id, 0)
	if err != nil || len(rows) != 3 || rows[0].Detail == nil || rows[0].Detail.Stream.Mode != "direct" {
		t.Fatalf("group rows = %+v, %v", rows, err)
	}
	if mine, _ := tr.Group(ctx, ra.id, 2); len(mine) != 0 {
		t.Error("bob can read ann's group")
	}
	// Deleting the middle play leaves a group of two.
	if n, err := tr.Delete(ctx, []int64{rb.id}, nil); err != nil || n != 1 {
		t.Fatalf("delete = %d, %v", n, err)
	}
	if rc, _ := readRow(t, conn, cc); rc.groupCount != 2 || rc.groupPlayed != 20*60_000 || rc.groupID != ra.id {
		t.Errorf("after deleting the middle play: %+v", rc)
	}
	// Deleting the first play renames the group after the next.
	if _, err := tr.Delete(ctx, []int64{ra.id}, nil); err != nil {
		t.Fatal(err)
	}
	rc, _ := readRow(t, conn, cc)
	if rc.groupCount != 1 || rc.groupID != rc.id || rc.groupLatest != 1 {
		t.Errorf("after deleting the first play: %+v", rc)
	}
	if _, err := tr.Delete(ctx, nil, []int64{rc.groupID}); err != nil {
		t.Fatal(err)
	}
	var n int64
	_ = conn.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM plays`).Scan(&n)
	var daily int64
	_ = conn.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM activity_daily`).Scan(&daily)
	if n != 0 || daily != 0 {
		t.Errorf("left %d plays and %d daily rows", n, daily)
	}
}

func TestTrim(t *testing.T) {
	tr, c, conn := newTracker(t, Config{Group: true, RetentionDays: 30})
	play(t, tr, c, playOpts{user: 1, item: movie(1, "Heat"), length: 10 * time.Minute})
	c.add(40 * 24 * time.Hour)
	recent := play(t, tr, c, playOpts{user: 1, item: movie(2, "Ronin"), length: 10 * time.Minute})
	n, err := tr.Trim(context.Background())
	if err != nil || n != 1 {
		t.Fatalf("trim = %d, %v", n, err)
	}
	if _, ok := readRow(t, conn, recent); !ok {
		t.Error("trimmed a recent play")
	}
	var days int64
	_ = conn.QueryRowContext(t.Context(), `SELECT COUNT(DISTINCT local_day) FROM activity_daily`).Scan(&days)
	if days != 2 {
		t.Errorf("daily totals for %d days, want both kept", days)
	}
}

// CountOlderThan counts what Trim would delete with that retention: the
// finished plays before the cutoff day, never a live one.
func TestCountOlderThan(t *testing.T) {
	tr, c, _ := newTracker(t, Config{Group: true, RetentionDays: 30})
	ctx := context.Background()
	play(t, tr, c, playOpts{user: 1, item: movie(1, "Heat"), length: 10 * time.Minute})
	play(t, tr, c, playOpts{user: 2, item: movie(3, "Thief"), length: 10 * time.Minute})
	live, err := tr.Begin(ctx, Start{UserID: 1, UserName: "ann", RecordHistory: true, Item: movie(4, "Collateral"), IP: mustAddr("192.168.1.20"), Stream: Stream{Mode: "direct"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tr.Heartbeat(ctx, live, 1, 0, Report{State: StatePlaying}); err != nil {
		t.Fatal(err)
	}
	c.add(40 * 24 * time.Hour)
	play(t, tr, c, playOpts{user: 1, item: movie(2, "Ronin"), length: 10 * time.Minute})
	for _, tc := range []struct {
		days int
		want int64
	}{{0, 0}, {-1, 0}, {30, 2}, {39, 2}, {41, 0}, {1, 2}} {
		if n, err := tr.CountOlderThan(ctx, tc.days); err != nil || n != tc.want {
			t.Errorf("older than %d days = %d, %v; want %d", tc.days, n, err, tc.want)
		}
	}
	n, err := tr.Trim(ctx)
	if err != nil || n != 2 {
		t.Fatalf("trim = %d, %v; the count said 2", n, err)
	}
	if n, err := tr.CountOlderThan(ctx, 30); err != nil || n != 0 {
		t.Errorf("after trimming: %d, %v", n, err)
	}
}

func TestCountLibraryPlays(t *testing.T) {
	tr, c, _ := newTracker(t, noMin())
	inLibrary := func(id int64, title string, library int64) Item {
		m := movie(id, title)
		m.LibraryID = &library
		return m
	}
	play(t, tr, c, playOpts{user: 1, item: inLibrary(1, "Heat", 7), length: 3 * time.Minute})
	c.add(time.Hour)
	play(t, tr, c, playOpts{user: 2, item: inLibrary(1, "Heat", 7), length: 3 * time.Minute})
	c.add(time.Hour)
	play(t, tr, c, playOpts{user: 1, item: inLibrary(2, "Ronin", 8), length: 3 * time.Minute})
	for library, want := range map[int64]int64{7: 2, 8: 1, 9: 0} {
		if n, err := tr.CountLibraryPlays(context.Background(), library); err != nil || n != want {
			t.Errorf("library %d: %d, %v; want %d", library, n, err, want)
		}
	}
}

// The statistics count why plays were converted, and how many streams at
// the busiest moment were.
func TestStatsCountWhyPlaysWereConverted(t *testing.T) {
	tr, c, _ := newTracker(t, noMin())
	ctx := t.Context()
	begin := func(user, item int64, s Stream) string {
		t.Helper()
		id, err := tr.Begin(ctx, Start{UserID: user, UserName: "x", RecordHistory: true, Item: movie(item, "Thief"), IP: mustAddr("192.168.1.5"), Stream: s})
		if err != nil {
			t.Fatal(err)
		}
		_, _ = tr.Heartbeat(ctx, id, user, 0, Report{State: StatePlaying})
		return id
	}
	stop := func(user int64, id string) {
		t.Helper()
		if _, err := tr.Heartbeat(ctx, id, user, 0, Report{State: StateStopped}); err != nil {
			t.Fatal(err)
		}
	}
	direct := begin(1, 1, Stream{Mode: "direct", Reasons: []string{}})
	c.add(time.Minute)
	device := begin(1, 2, Stream{Mode: "transcode", Quality: "original", Reasons: []string{"client cannot decode vp9 video", "3840x2160 exceeds the client's 1920x1080", "audio converted to EAC3 5.1, which keeps it surround"}})
	c.add(time.Minute)
	away := begin(2, 3, Stream{Mode: "transcode", Quality: "720", Reasons: []string{"1920x1080 exceeds the client's 1280x720", "bitrate 8000 kb/s exceeds the client's 4000 kb/s"}})
	c.add(time.Minute)
	stop(1, direct)
	stop(1, device)
	stop(2, away)
	c.add(time.Minute)
	box := begin(2, 4, Stream{Mode: "remux", Quality: "original", Reasons: []string{"client cannot play the mkv container"}})
	c.add(time.Minute)
	stop(2, box)

	if plain, err := tr.Cards(ctx, StatsQuery{Days: 30}); err != nil || plain.Conversions != nil {
		t.Fatalf("cards not asked for conversions counted them: %+v, %v", plain.Conversions, err)
	}
	cards, err := tr.Cards(ctx, StatsQuery{Days: 30, Conversions: true})
	if err != nil {
		t.Fatal(err)
	}
	if cards.Conversions == nil {
		t.Fatal("no conversions")
	}
	got := map[string]int64{}
	for _, r := range cards.Conversions.Reasons {
		got[r.Reason] = r.Plays
	}
	// The one only repackaged played the file as it is.
	want := map[string]int64{"video-format": 1, "resolution": 1, "smaller": 1}
	if cards.Conversions.Plays != 2 || !maps.Equal(got, want) || cards.OriginalPlays != 2 {
		t.Errorf("conversions = %d %v and %d as they are, want 2 %v and 2", cards.Conversions.Plays, got, cards.OriginalPlays, want)
	}
	if cards.Peak.All.Count != 3 || cards.Peak.All.Converted == nil || *cards.Peak.All.Converted != 2 || cards.Peak.Direct.Converted != nil {
		t.Errorf("peak = %+v, converted %v", cards.Peak.All, cards.Peak.All.Converted)
	}
}

// Automatic's step, kept with the play, says whether it was sent smaller,
// whichever play with the same reasons was read before.
func TestConversionKindsReadAutomaticsStep(t *testing.T) {
	t.Parallel()
	const reasons = `["1920x1080 exceeds the client's 1280x720", "client cannot decode hevc video"]`
	for range 2 {
		for _, tc := range []struct{ reasons, quality, auto, want string }{
			{reasons, "auto", `{"on":true,"step":"720"}`, "smaller video-format"},
			{reasons, "auto", `{"on":true,"step":"original"}`, "resolution video-format"},
			{reasons, "480", "", "smaller video-format"},
			{reasons, "original", "", "resolution video-format"},
			{reasons, "", "", "resolution video-format"},
			{`[]`, "720", "", "other"},
			{"", "", "", "other"},
		} {
			if got := strings.Join(slices.Sorted(maps.Keys(conversionKinds(tc.reasons, tc.quality, tc.auto))), " "); got != tc.want {
				t.Errorf("%s at %q %s: %s, want %s", tc.reasons, tc.quality, tc.auto, got, tc.want)
			}
		}
	}
}

func TestStats(t *testing.T) {
	tr, c := seedSmall(t)
	ctx := context.Background()
	// Two overlapping plays make a peak of two, one of them transcoded.
	go1 := func(user int64, ip, mode string) string {
		id, err := tr.Begin(ctx, Start{UserID: user, UserName: "x", RecordHistory: true, Item: movie(5, "Thief"), IP: mustAddr(ip), Stream: Stream{Mode: mode}})
		if err != nil {
			t.Fatal(err)
		}
		_, _ = tr.Heartbeat(ctx, id, user, 0, Report{State: StatePlaying})
		return id
	}
	x := go1(1, "192.168.1.5", "direct")
	c.add(time.Minute)
	y := go1(2, "192.168.1.6", "transcode")
	c.add(3 * time.Minute)
	_, _ = tr.Heartbeat(ctx, x, 1, 0, Report{State: StateStopped})
	_, _ = tr.Heartbeat(ctx, y, 2, 0, Report{State: StateStopped})

	cards, err := tr.Cards(ctx, StatsQuery{Days: 30})
	if err != nil {
		t.Fatal(err)
	}
	if cards.Plays != 6 || len(cards.TopShows) != 2 || cards.TopShows[0].Title != "Breaking Bad" || cards.TopShows[0].Plays != 2 {
		t.Errorf("shows = %+v (plays %d)", cards.TopShows, cards.Plays)
	}
	if len(cards.PopularMovies) == 0 || cards.PopularMovies[0].Title != "Thief" || cards.PopularMovies[0].Users != 2 {
		t.Errorf("popular movies = %+v", cards.PopularMovies)
	}
	if len(cards.TopUsers) != 2 || cards.TopUsers[0].Title != "ann" {
		t.Errorf("users = %+v", cards.TopUsers)
	}
	if cards.Peak.All.Count != 2 || cards.Peak.Transcode.Count != 1 || cards.Peak.Direct.Count != 1 {
		t.Errorf("peak = %+v", cards.Peak)
	}
	if len(cards.TopDevices) == 0 || cards.TopDevices[0].Subtitle == "" || len(cards.Recent) != 6 {
		t.Errorf("devices = %+v, recent %d", cards.TopDevices, len(cards.Recent))
	}
	mine, _ := tr.Cards(ctx, StatsQuery{Days: 30, UserID: 2})
	if mine.Plays != 2 {
		t.Errorf("bob's plays = %d", mine.Plays)
	}

	s, err := tr.Series(ctx, SeriesQuery{Days: 7, Split: "type"})
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Buckets) != 7 || s.Buckets[6] != "2026-10-30" || len(s.Lines) != 2 || s.Lines[0].Key != "episode" || s.Lines[0].Values[5] != 3 {
		t.Errorf("series = %+v", s)
	}
	m, _ := tr.Series(ctx, SeriesQuery{Split: "user", Bucket: "month", ByTime: true})
	if len(m.Buckets) != 1 || len(m.Lines) != 2 || m.Lines[0].Label != "ann" {
		t.Errorf("monthly series = %+v", m)
	}

	h, err := tr.Heatmap(ctx, HeatmapQuery{Days: 30})
	if err != nil {
		t.Fatal(err)
	}
	// 29 October 2026 is a Thursday; the plays started from 20:00 UTC on.
	if h.Values[4][20] != 1 || h.Values[4][21] != 1 || h.Max != 2 {
		t.Errorf("heatmap Thursday = %v", h.Values[4])
	}

	users, err := tr.Users(ctx)
	if err != nil || len(users) != 2 || users[0].User.Name != "ann" || users[0].Plays != 4 || users[0].LastPlayed == nil || users[0].Devices != 2 {
		t.Fatalf("users = %+v, %v", users, err)
	}
	d, err := tr.User(ctx, 2)
	if err != nil || len(d.Windows) != 4 || d.Windows[0].Plays != 2 || len(d.DeviceSet) != 1 || d.DeviceSet[0].LastIP == "" {
		t.Errorf("bob = %+v, %v", d, err)
	}
	// The first play and the network each address is on.
	var first string
	if err := tr.db.QueryRowContext(ctx, `SELECT MIN(started_at) FROM plays WHERE user_id = 2`).Scan(&first); err != nil {
		t.Fatal(err)
	}
	if d.FirstPlayAt == nil || !d.FirstPlayAt.Equal(db.ParseTime(first)) || d.DeviceSet[0].Network != "remote" { // bob's phone was last seen at 203.0.113.7
		t.Errorf("bob's first play %v (want %s), network %q", d.FirstPlayAt, first, d.DeviceSet[0].Network)
	}
	if none, err := tr.User(ctx, 3); err == nil && none.FirstPlayAt != nil {
		t.Errorf("someone with no plays: %v", none.FirstPlayAt)
	}
}
