package activity

import (
	"cmp"
	"database/sql"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"watchmymedia/server/internal/db"
)

func mustExec(t *testing.T, conn *sql.DB, q string, args ...any) {
	t.Helper()
	if _, err := conn.ExecContext(t.Context(), q, args...); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

// The titles of a small library, by the names the tests below call them.
const (
	beacon    = "movie 1"
	copperBay = "movie 2"
	orchard   = "movie 3"
	nightjar  = "movie 4"
	beaconToo = "movie 5"
	lanterns  = "movie 6"
	marsh     = "movie 7"
	harbor    = "show 1"
	engines   = "show 2"
	kiln      = "show 3"
)

func nameOf(kind string, id int64) string { return fmt.Sprintf("%s %d", kind, id) }

// seedTitles puts seven movies and three shows in three libraries.
//
// The awkward ones: Clouds over Copper Bay has two files, in two folders of
// one library, and a trailer and a missing file that count for nothing.
// Beacon at Dawn is in two libraries. Nightjar's file is gone. Harbor Lights
// has a special, no second season, one file that holds two episodes, and an
// episode with no file.
func seedTitles(t *testing.T, conn *sql.DB) {
	t.Helper()
	mustExec(t, conn, `INSERT INTO users (id, name, password_hash, record_history) VALUES (3, 'cam', 'x', 0)`)
	mustExec(t, conn, `INSERT INTO libraries (id, type, name, path) VALUES (1, 'movie', 'Movies', '/movies'), (2, 'tv', 'TV', '/tv'), (3, 'movie', 'Old movies', '/old')`)
	mustExec(t, conn, `INSERT INTO movies (id, library_id, tmdb_id, title, year) VALUES
		(1, 1, 11, 'Beacon at Dawn', 1995), (2, 1, 12, 'Clouds over Copper Bay', 2001), (3, 1, 13, 'The Glass Orchard', 2010), (4, 1, 14, 'Nightjar', 1988),
		(5, 3, 11, 'Beacon at Dawn', 1995), (6, 1, 16, 'Paper Lanterns', NULL), (7, 1, 17, 'Marsh Light', 2020)`)
	mustExec(t, conn, `INSERT INTO shows (id, library_id, tmdb_id, title) VALUES (1, 2, 21, 'Harbor Lights'), (2, 2, 22, 'Quiet Engines'), (3, 2, 23, 'Old Kiln')`)
	mustExec(t, conn, `INSERT INTO seasons (id, show_id, number, name) VALUES (1, 1, 0, 'Specials'), (2, 1, 1, 'Season 1'), (3, 1, 3, 'Season 3'), (4, 2, 1, ''), (5, 3, 1, '')`)
	mustExec(t, conn, `INSERT INTO episodes (id, season_id, show_id, number, title) VALUES
		(1, 1, 1, 1, 'Before the lights'), (2, 2, 1, 1, 'The lamp'), (3, 2, 1, 2, 'The oil'), (4, 2, 1, 3, 'The wick'), (5, 3, 1, 1, 'The storm'), (6, 3, 1, 2, 'The calm'),
		(7, 4, 2, 1, 'One'), (8, 5, 3, 1, 'Ash')`)
	mustExec(t, conn, `INSERT INTO media_files (id, library_id, path, size, mtime, movie_id, status, extra_kind, extra_of, container, video_codec, audio_codec, width, height) VALUES
		(1, 1, '/movies/a/beacon.mkv', 100, '', 1, 'present', NULL, NULL, 'mkv', 'h264', 'ac3', 1920, 1080),
		(2, 1, '/movies/a/clouds.mkv', 30, '', 2, 'present', NULL, NULL, 'mp4', 'h264', 'aac', 1280, 720),
		(3, 1, '/movies/b/clouds 4k.mkv', 200, '', 2, 'present', NULL, NULL, 'mkv', 'hevc', 'truehd', 3840, 2160),
		(4, 1, '/movies/a/clouds-trailer.mkv', 5000, '', NULL, 'present', 'trailer', 2, 'mkv', 'h264', 'aac', 1280, 720),
		(5, 1, '/movies/a/clouds old.avi', 5000, '', 2, 'missing', NULL, NULL, 'avi', 'mpeg4', 'mp3', 640, 480),
		(6, 1, '/movies/a/orchard.mkv', 400, '', 3, 'present', NULL, NULL, '', '', '', 0, 0),
		(7, 1, '/movies/a/nightjar.mkv', 5000, '', 4, 'missing', NULL, NULL, 'mkv', 'h264', 'ac3', 1920, 1080),
		(8, 3, '/old/beacon.mkv', 50, '', 5, 'present', NULL, NULL, 'mkv', 'h264', 'ac3', 1920, 1080),
		(9, 1, '/movies/a/lanterns.mkv', 60, '', 6, 'present', NULL, NULL, 'mkv', 'hevc', 'dts', 3840, 2160),
		(10, 1, '/movies/a/marsh.mkv', 70, '', 7, 'present', NULL, NULL, 'mkv', 'h264', 'ac3', 1920, 1080),
		(11, 1, '/movies/a/unmatched.mkv', 5000, '', NULL, 'present', NULL, NULL, 'mkv', 'h264', 'ac3', 1920, 1080),
		(20, 2, '/tv/h/s00e01.mkv', 1, '', NULL, 'present', NULL, NULL, 'mkv', 'h264', 'ac3', 1920, 1080),
		(21, 2, '/tv/h/s01e01.mkv', 10, '', NULL, 'present', NULL, NULL, 'mkv', 'h264', 'ac3', 1920, 1080),
		(22, 2, '/tv/h/s01e02e03.mkv', 20, '', NULL, 'present', NULL, NULL, 'mkv', 'h264', 'ac3', 1920, 1080),
		(23, 2, '/tv/h/s03e01.mkv', 40, '', NULL, 'present', NULL, NULL, 'mkv', 'hevc', 'eac3', 3840, 2160),
		(24, 2, '/tv/q/s01e01.mkv', 1000, '', NULL, 'present', NULL, NULL, 'mkv', 'h264', 'ac3', 1920, 1080),
		(25, 2, '/tv/k/s01e01.mkv', 2000, '', NULL, 'present', NULL, NULL, 'mkv', 'h264', 'ac3', 1920, 1080)`)
	mustExec(t, conn, `INSERT INTO episode_files (episode_id, media_file_id) VALUES (1, 20), (2, 21), (3, 22), (4, 22), (5, 23), (7, 24), (8, 25)`)
}

// titleItems are the seeded titles as plays name them.
var titleItems = struct {
	beacon, copperBay, orchard, nightjar, lanterns, marsh Item
	special, lamp, oil, storm, calm                       Item
}{
	movie(1, "Beacon at Dawn"), movie(2, "Clouds over Copper Bay"), movie(3, "The Glass Orchard"), movie(4, "Nightjar"), movie(6, "Paper Lanterns"), movie(7, "Marsh Light"),
	episode(1, 1, "Harbor Lights", "Before the lights", 0, 1), episode(2, 1, "Harbor Lights", "The lamp", 1, 1), episode(3, 1, "Harbor Lights", "The oil", 1, 2),
	episode(5, 1, "Harbor Lights", "The storm", 3, 1), episode(6, 1, "Harbor Lights", "The calm", 3, 2),
}

// watchState writes what someone's own place or mark says. A file of 0 is a
// mark made by hand, or one brought from Plex.
func watchState(t *testing.T, conn *sql.DB, user int64, kind string, item, file int64, position time.Duration, completed bool, at time.Time) {
	t.Helper()
	mustExec(t, conn, `INSERT INTO watch_state (user_id, item_type, item_id, media_file_id, position_ms, duration_ms, completed, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		user, kind, item, sql.NullInt64{Int64: file, Valid: file != 0}, position.Milliseconds(), (2 * time.Hour).Milliseconds(), db.BoolInt(completed), db.FormatTime(at))
}

// finishing is a sitting of the last few minutes of a title.
func finishing(user int64, item Item) sitting {
	return sitting{user: user, item: item, from: 115 * time.Minute, watched: 118 * time.Minute, plays: 4 * time.Minute}
}

// watchTitles is what the household did with them, up to the end of October
// 2026.
func watchTitles(t *testing.T, tr *Tracker, c *clock, conn *sql.DB) {
	t.Helper()
	i := titleItems
	seen := func(s sitting) {
		t.Helper()
		watch(t, tr, c, s)
		c.add(10 * time.Minute)
	}
	picture := Stream{Mode: "transcode", Quality: "original", Reasons: []string{"client cannot decode hevc video"}}
	sound := Stream{Mode: "audio", Quality: "original", Reasons: []string{"client cannot decode dts audio"}}

	// A year and a half ago.
	c.t = time.Date(2025, 3, 1, 20, 0, 0, 0, time.UTC)
	seen(finishing(1, i.beacon))
	seen(finishing(2, i.nightjar))
	watchState(t, conn, 2, "episode", 7, 0, 0, true, c.t)

	// This month.
	c.t = time.Date(2026, 10, 10, 20, 0, 0, 0, time.UTC)
	seen(finishing(1, i.copperBay))
	seen(sitting{user: 2, item: i.copperBay, plays: 30 * time.Minute, stream: sound})
	// Always converted: the picture twice, on one device, and the sound.
	seen(sitting{user: 1, item: i.lanterns, device: "tablet", name: "Tablet", from: 115 * time.Minute, watched: 118 * time.Minute, plays: 4 * time.Minute, stream: picture})
	seen(sitting{user: 1, item: i.lanterns, device: "tablet", name: "Tablet", plays: 20 * time.Minute, stream: picture})
	seen(sitting{user: 2, item: i.lanterns, device: "phone", name: "Phone", plays: 10 * time.Minute, stream: sound})
	seen(sitting{user: 2, item: i.lanterns, device: "phone", name: "Phone", plays: 10 * time.Minute, stream: picture})
	// Begun three times, by two people, and never finished.
	seen(sitting{user: 1, item: i.marsh, plays: 10 * time.Minute})
	seen(sitting{user: 2, item: i.marsh, plays: 10 * time.Minute})
	seen(sitting{user: 1, item: i.marsh, plays: 5 * time.Minute})
	// Three episodes of a show by one person, one by another.
	seen(finishing(1, i.lamp))
	seen(finishing(1, i.oil))
	seen(sitting{user: 1, item: i.storm, plays: 20 * time.Minute, waits: []time.Duration{time.Minute, time.Minute, time.Minute, time.Minute}})
	seen(sitting{user: 2, item: i.lamp, plays: 5 * time.Minute, stream: sound})
	// A file matched to nothing, and a movie somebody is in the middle of,
	// are in no figure.
	seen(sitting{user: 1, item: Item{Type: "file", ItemID: 11, Title: "unmatched"}, plays: 10 * time.Minute})
	if _, err := tr.Begin(t.Context(), Start{UserID: 1, UserName: "ann", RecordHistory: true, Device: DeviceFrom("tablet", "Tablet", "", "", "", ""), Item: i.orchard, Stream: Stream{Mode: "direct"}}); err != nil {
		t.Fatal(err)
	}
	// Watched from a download away from home, which the history missed, and
	// by someone whose history isn't recorded.
	watchState(t, conn, 1, "movie", 5, 8, time.Hour, false, c.t)
	watchState(t, conn, 3, "episode", 8, 25, time.Hour, false, c.t)

	c.t = time.Date(2026, 10, 29, 20, 0, 0, 0, time.UTC)
}

func titlesTracker(t *testing.T) (*Tracker, *clock, *sql.DB) {
	t.Helper()
	tr, c, conn := newTracker(t, noMin())
	seedTitles(t, conn)
	watchTitles(t, tr, c, conn)
	return tr, c, conn
}

func listed(t *testing.T, tr *Tracker, q TitlesQuery) (TitleList, []string) {
	t.Helper()
	list, err := tr.Titles(t.Context(), q)
	if err != nil {
		t.Fatalf("%+v: %v", q, err)
	}
	var names []string
	for _, l := range list.Items {
		names = append(names, nameOf(l.Kind, l.ID))
	}
	return list, names
}

// paged turns a list's pages to its end, handing each to fn, and gives the
// titles as they came. A page that starts where the last one did would go
// on for ever, so there can be no more of them than titles.
func paged(t *testing.T, tr *Tracker, q TitlesQuery, fn func(page int, list TitleList)) []string {
	t.Helper()
	var all []string
	for page := 0; ; page++ {
		list, names := listed(t, tr, q)
		if fn != nil {
			fn(page, list)
		}
		all = append(all, names...)
		if q.Cursor = list.NextCursor; q.Cursor == "" {
			return all
		}
		if int64(page) >= list.Total {
			t.Fatalf("%+v: more than %d pages of %d titles: %v", q, page, list.Total, all)
		}
	}
}

func (l *TitleList) line(t *testing.T, name string) TitleLine {
	t.Helper()
	for _, line := range l.Items {
		if nameOf(line.Kind, line.ID) == name {
			return line
		}
	}
	t.Fatalf("no line for %s", name)
	return TitleLine{}
}

// The figures, counted by hand from what the household did, and each list
// they are the total of.
func TestTitlesAndTheirFigures(t *testing.T) {
	t.Parallel()
	tr, _, _ := titlesTracker(t)
	for name, tc := range map[string]struct {
		q       TitlesQuery
		figures TitleFigures
		lists   map[string][]string
	}{
		"30 days": {TitlesQuery{Days: 30}, TitleFigures{Titles: 9, Watched: 5, Never: 1, NeverBytes: 400, NotInYear: 2, NotInYearBytes: 1100, ConvertedEveryTime: 1}, map[string][]string{
			TitlesWatched: {beaconToo, copperBay, harbor, marsh, lanterns}, TitlesNever: {orchard}, TitlesYear: {beacon, engines}, TitlesLeft: {marsh}, TitlesConverted: {lanterns},
		}},
		"all time": {TitlesQuery{}, TitleFigures{Titles: 9, Watched: 8, Never: 1, NeverBytes: 400, NotInYear: 2, NotInYearBytes: 1100, ConvertedEveryTime: 1}, map[string][]string{
			TitlesWatched: {beacon, beaconToo, copperBay, harbor, marsh, kiln, lanterns, engines}, TitlesNever: {orchard}, TitlesYear: {beacon, engines}, TitlesLeft: {marsh}, TitlesConverted: {lanterns},
		}},
		"a week with nothing in it": {TitlesQuery{Days: 7}, TitleFigures{Titles: 9, Never: 1, NeverBytes: 400, NotInYear: 2, NotInYearBytes: 1100}, map[string][]string{
			TitlesWatched: nil, TitlesNever: {orchard}, TitlesYear: {beacon, engines}, TitlesLeft: nil, TitlesConverted: nil,
		}},
		"the movies' library": {TitlesQuery{Days: 30, LibraryID: 1}, TitleFigures{Titles: 5, Watched: 3, Never: 1, NeverBytes: 400, NotInYear: 1, NotInYearBytes: 100, ConvertedEveryTime: 1}, map[string][]string{
			TitlesWatched: {copperBay, marsh, lanterns}, TitlesNever: {orchard}, TitlesYear: {beacon}, TitlesLeft: {marsh}, TitlesConverted: {lanterns},
		}},
		"the shows' library": {TitlesQuery{Days: 30, LibraryID: 2}, TitleFigures{Titles: 3, Watched: 1, NotInYear: 1, NotInYearBytes: 1000}, map[string][]string{
			TitlesWatched: {harbor}, TitlesNever: nil, TitlesYear: {engines}, TitlesLeft: nil, TitlesConverted: nil,
		}},
		"the other library with a copy of one of the movies": {TitlesQuery{Days: 30, LibraryID: 3}, TitleFigures{Titles: 1, Watched: 1}, map[string][]string{
			TitlesWatched: {beaconToo}, TitlesNever: nil, TitlesYear: nil, TitlesLeft: nil, TitlesConverted: nil,
		}},
		"a library that isn't there": {TitlesQuery{LibraryID: 9}, TitleFigures{}, map[string][]string{TitlesWatched: nil, TitlesNever: nil}},
	} {
		for filter, want := range tc.lists {
			q := tc.q
			q.Filter, q.Sort = filter, "title"
			list, got := listed(t, tr, q)
			if !slices.Equal(got, want) {
				t.Errorf("%s, %s: %v, want %v", name, filter, got, want)
			}
			if list.Figures == nil || *list.Figures != tc.figures {
				t.Errorf("%s, %s: figures %+v, want %+v", name, filter, list.Figures, tc.figures)
			}
			var bytes int64
			for _, l := range list.Items {
				bytes += l.Bytes
				if (l.Reason != nil) != (filter == TitlesConverted || slices.Contains(tc.lists[TitlesConverted], nameOf(l.Kind, l.ID))) {
					t.Errorf("%s, %s: %s has reason %+v", name, filter, l.Title, l.Reason)
				}
			}
			if list.Total != int64(len(want)) {
				t.Errorf("%s, %s: total %d, want %d", name, filter, list.Total, len(want))
			}
			if of := map[string]int64{TitlesNever: tc.figures.NeverBytes, TitlesYear: tc.figures.NotInYearBytes}; of[filter] != 0 && of[filter] != bytes {
				t.Errorf("%s, %s: the lines take %d, the figure says %d", name, filter, bytes, of[filter])
			}
		}
	}
}

func TestATitlesLine(t *testing.T) {
	t.Parallel()
	tr, _, _ := titlesTracker(t)
	list, _ := listed(t, tr, TitlesQuery{Days: 30})
	minutes := func(m int64) int64 { return m * 60_000 }
	for name, want := range map[string]TitleLine{
		// Two files in two folders are one title: a trailer and a missing
		// file are no part of what it takes.
		copperBay: {Kind: "movie", ID: 2, Title: "Clouds over Copper Bay", Year: 2001, LibraryID: 1, Library: "Movies", FileCount: 2, Bytes: 230,
			Viewings: 2, People: 2, PlayedMs: minutes(34), Finished: 1, Original: 1, SoundConverted: 1, EverWatched: true},
		// A show is one line: all its episodes' viewings and files. The
		// file with two episodes is one, and the special is a file but no
		// episode.
		harbor: {Kind: "show", ID: 1, Title: "Harbor Lights", LibraryID: 2, Library: "TV", Episodes: 4, FileCount: 4, Bytes: 71,
			Viewings: 4, People: 2, PlayedMs: minutes(33) + 40_000, Finished: 2, Original: 3, SoundConverted: 1, EverWatched: true},
		// Known from someone's own place alone.
		beaconToo: {Kind: "movie", ID: 5, Title: "Beacon at Dawn", Year: 1995, LibraryID: 3, Library: "Old movies", FileCount: 1, Bytes: 50, EverWatched: true},
	} {
		got := list.line(t, name)
		if got.LastAt == nil || got.LastAt.Format("2006-01") != "2026-10" {
			t.Errorf("%s was last watched %v", name, got.LastAt)
		}
		if got.LastAt = nil; !reflect.DeepEqual(got, want) {
			t.Errorf("%s:\n%+v\nwant\n%+v", name, got, want)
		}
	}
	// The picture was converted for three of the four, on the tablet twice:
	// it is the main reason, and mostly the tablet's.
	converted := list.line(t, lanterns)
	if converted.Viewings != 4 || converted.Original != 0 || converted.PictureConverted != 3 || converted.SoundConverted != 1 || converted.Finished != 1 {
		t.Errorf("converted every time: %+v", converted.TitlePlays)
	}
	if r := converted.Reason; r == nil || r.Reason != "video-format" || r.Plays != 3 || r.Mostly == nil || r.Mostly.Device == nil || r.Mostly.Device.Name != "Tablet" || r.Mostly.Plays != 2 {
		t.Errorf("why: %s", jsonText(r))
	}
	// Someone whose history isn't recorded watched it, which says that it
	// was and nothing else.
	list, _ = listed(t, tr, TitlesQuery{})
	if l := list.line(t, kiln); !l.EverWatched || l.LastAt != nil || l.Viewings != 0 || l.People != 0 {
		t.Errorf("watched by someone not recorded: %+v", l)
	}
	if l := list.line(t, engines); !l.EverWatched || l.LastAt != nil {
		t.Errorf("marked as watched: %+v", l)
	}
}

// Every sort goes both ways, with the titles that have nothing to go by last
// in each, and turning its pages gives each title once.
func TestTitlesSortAndPage(t *testing.T) {
	t.Parallel()
	tr, _, conn := titlesTracker(t)
	// Many alike, so that the order between them has to hold too.
	for i := range 30 {
		mustExec(t, conn, `INSERT INTO movies (id, library_id, tmdb_id, title) VALUES (?1, 1, ?1, ?2)`, 100+i, fmt.Sprintf("Alike %d", i%5))
		mustExec(t, conn, `INSERT INTO media_files (library_id, path, size, mtime, movie_id) VALUES (1, ?, ?, '', ?)`, fmt.Sprintf("/movies/alike-%d.mkv", i), 10*(i%3), 100+i)
		watchState(t, conn, 1+int64(i%2), "movie", int64(100+i), 0, 0, true, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	}
	share := func(n, of int64) (float64, bool) { return float64(n) / float64(max(of, 1)), of > 0 }
	by := map[string]func(TitleLine) (float64, bool){
		"viewings": func(l TitleLine) (float64, bool) { return float64(l.Viewings), true },
		"people":   func(l TitleLine) (float64, bool) { return float64(l.People), true },
		"time":     func(l TitleLine) (float64, bool) { return float64(l.PlayedMs), true },
		"size":     func(l TitleLine) (float64, bool) { return float64(l.Bytes), true },
		"finished": func(l TitleLine) (float64, bool) { return share(l.Finished, l.Viewings) },
		"played":   func(l TitleLine) (float64, bool) { return share(l.Viewings-l.Original, l.Viewings) },
		"last": func(l TitleLine) (float64, bool) {
			if l.LastAt == nil {
				return 0, false
			}
			return float64(l.LastAt.UnixMilli()), true
		},
		"title": nil,
	}
	for sort, value := range by {
		for _, order := range []string{"asc", "desc"} {
			q := TitlesQuery{Sort: sort, Order: order}
			whole, all := listed(t, tr, q)
			if whole.Total != 38 || len(all) != 38 || whole.NextCursor != "" {
				t.Fatalf("%s %s: %d lines of %d", sort, order, len(all), whole.Total)
			}
			for i := 1; i < len(whole.Items); i++ {
				a, b := whole.Items[i-1], whole.Items[i]
				want, got := 0, strings.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title))
				if value != nil {
					va, oka := value(a)
					vb, okb := value(b)
					if !oka && okb {
						t.Errorf("%s %s: %s, with nothing to go by, comes before %s", sort, order, a.Title, b.Title)
					}
					if oka != okb {
						continue
					}
					got = cmp.Compare(va, vb)
				}
				if want = -1; order == "desc" {
					want = 1
				}
				if got == -want {
					t.Errorf("%s %s: %s comes before %s", sort, order, a.Title, b.Title)
				}
			}
			for _, limit := range []int{1, 7, 38} {
				q := q
				q.Limit = limit
				got := paged(t, tr, q, func(page int, list TitleList) {
					if (list.Figures != nil) != (page == 0) || list.Total != 38 {
						t.Errorf("%s %s: page %d has figures %v and total %d", sort, order, page, list.Figures, list.Total)
					}
				})
				if !slices.Equal(got, all) {
					t.Errorf("%s %s, %d at a time:\n%v\nwant\n%v", sort, order, limit, got, all)
				}
			}
			var each []string
			if err := tr.EachTitle(t.Context(), q, func(l TitleLine) error { each = append(each, nameOf(l.Kind, l.ID)); return nil }); err != nil || !slices.Equal(each, all) {
				t.Errorf("%s %s, all at once: %v (%v)", sort, order, each, err)
			}
		}
	}
	// Without an order, a title goes from A and everything else from the most.
	for sort, order := range map[string]string{"": "desc", "size": "desc", "title": "asc"} {
		_, plain := listed(t, tr, TitlesQuery{Sort: sort})
		if _, told := listed(t, tr, TitlesQuery{Sort: cmp.Or(sort, "viewings"), Order: order}); !slices.Equal(plain, told) {
			t.Errorf("sorted by %q alone: %v, want %v", sort, plain, told)
		}
	}
}

// Of two titles with the same share, the one with more viewings says more:
// it comes first whichever way the order goes.
func TestTitlesWithTheSameShare(t *testing.T) {
	t.Parallel()
	tr, _, _ := titlesTracker(t)
	for _, tc := range []struct {
		sort, order string
		want        []string
	}{
		// Half: Harbor Lights two of four, Clouds over Copper Bay one of two.
		{"finished", "desc", []string{beacon, harbor, copperBay, lanterns, marsh}},
		{"finished", "asc", []string{marsh, lanterns, harbor, copperBay, beacon}},
		// None: Marsh Light of three, Beacon at Dawn of one.
		{"played", "desc", []string{lanterns, copperBay, harbor, marsh, beacon}},
		{"played", "asc", []string{marsh, beacon, harbor, copperBay, lanterns}},
	} {
		if _, got := listed(t, tr, TitlesQuery{Sort: tc.sort, Order: tc.order}); !slices.Equal(got[:5], tc.want) {
			t.Errorf("%s %s: %v, want %v", tc.sort, tc.order, got[:5], tc.want)
		}
	}
}

// Every list takes every sort, the ones that say little of it too: the last
// time a title was watched, of those that never were. Page by page and all at
// once it is the same lines in the same order.
func TestEveryListTakesEverySort(t *testing.T) {
	t.Parallel()
	tr, _, conn := titlesTracker(t)
	mustExec(t, conn, `UPDATE media_files SET size = 400 WHERE movie_id = 1`)
	mustExec(t, conn, `DELETE FROM watch_state`)
	for _, filter := range []string{TitlesWatched, TitlesNever, TitlesYear, TitlesLeft, TitlesConverted} {
		for _, sort := range []string{"title", "viewings", "people", "time", "last", "finished", "played", "size"} {
			for _, order := range []string{"", "asc", "desc"} {
				q := TitlesQuery{Filter: filter, Sort: sort, Order: order}
				_, all := listed(t, tr, q)
				if len(all) == 0 {
					t.Fatalf("%s has nothing to sort", filter)
				}
				pages := paged(t, tr, TitlesQuery{Filter: filter, Sort: sort, Order: order, Limit: 1}, nil)
				var each []string
				if err := tr.EachTitle(t.Context(), q, func(l TitleLine) error { each = append(each, nameOf(l.Kind, l.ID)); return nil }); err != nil {
					t.Fatal(err)
				}
				if !slices.Equal(pages, all) || !slices.Equal(each, all) {
					t.Errorf("%s by %s %s: %v, by pages %v, all at once %v", filter, sort, order, all, pages, each)
				}
			}
		}
	}
}

// A page starts after the last line of the one before, whatever has become
// of that title since.
func TestAPageOfTitlesAfterOneIsGone(t *testing.T) {
	t.Parallel()
	tr, _, conn := titlesTracker(t)
	_, all := listed(t, tr, TitlesQuery{Sort: "title"})
	first, _ := listed(t, tr, TitlesQuery{Sort: "title", Limit: 3})
	last := first.Items[2]
	mustExec(t, conn, `UPDATE media_files SET status = 'missing' WHERE id IN (SELECT media_file_id FROM episode_files) OR movie_id = ?`, last.ID)
	_, rest := listed(t, tr, TitlesQuery{Sort: "title", Cursor: first.NextCursor})
	want := slices.DeleteFunc(slices.Clone(all[3:]), func(n string) bool { return strings.HasPrefix(n, "show") })
	if !slices.Equal(rest, want) {
		t.Errorf("after %s went: %v, want %v", last.Title, rest, want)
	}
	for name, q := range map[string]TitlesQuery{
		"another sort's":  {Sort: "size", Cursor: first.NextCursor},
		"the other way's": {Sort: "title", Order: "desc", Cursor: first.NextCursor},
		"the history's":   {Sort: "title", Cursor: encodeCursor(cursor{place: "2026-10-01T00:00:00.000Z", id: 4})},
		"made up":         {Sort: "title", Cursor: "zzz"},
	} {
		if _, err := tr.Titles(t.Context(), q); !errors.Is(err, ErrBadCursor) {
			t.Errorf("a cursor that is %s: %v", name, err)
		}
	}
}

// A title of any length, in any letters, makes a cursor an address can hold.
func TestACursorFromALongTitle(t *testing.T) {
	t.Parallel()
	tr, _, conn := newTracker(t, noMin())
	seedTitles(t, conn)
	long := strings.Repeat("é|", 600)
	for i := range 3 {
		mustExec(t, conn, `UPDATE movies SET title = ? WHERE id = ?`, fmt.Sprintf("%s%d", long, 9-i), []int{1, 3, 7}[i])
	}
	q := TitlesQuery{Filter: TitlesNever, Kind: "movie", LibraryID: 1, Sort: "title", Limit: 1}
	got := paged(t, tr, q, func(_ int, list TitleList) {
		if len(list.NextCursor) > 2000 {
			t.Fatalf("a cursor of %d characters", len(list.NextCursor))
		}
	})
	if want := []string{copperBay, lanterns, beacon, orchard, marsh}; !slices.Equal(got, want) {
		t.Errorf("%v, want %v", got, want)
	}
}

func TestTitlesByNameAndKind(t *testing.T) {
	t.Parallel()
	tr, _, conn := titlesTracker(t)
	mustExec(t, conn, `UPDATE movies SET title = 'Café Nocturne' WHERE id = 6`)
	for name, tc := range map[string]struct {
		q    TitlesQuery
		want []string
	}{
		"a word":                         {TitlesQuery{Q: "beacon"}, []string{beacon, beaconToo}},
		"words in any order, and parts":  {TitlesQuery{Q: " BAY  cloud "}, []string{copperBay}},
		"letters with accents":           {TitlesQuery{Q: "cafe"}, []string{lanterns}},
		"signs a database reads as more": {TitlesQuery{Q: "%"}, nil},
		"movies":                         {TitlesQuery{Kind: "movie"}, []string{beacon, beaconToo, lanterns, copperBay, marsh}},
		"shows":                          {TitlesQuery{Kind: "show"}, []string{harbor, kiln, engines}},
		"shows of the movies' library":   {TitlesQuery{Kind: "show", LibraryID: 1}, nil},
		"a word, among those left":       {TitlesQuery{Q: "light", Filter: TitlesLeft}, []string{marsh}},
	} {
		tc.q.Sort = "title"
		list, got := listed(t, tr, tc.q)
		if !slices.Equal(got, tc.want) || list.Total != int64(len(tc.want)) {
			t.Errorf("%s: %v of %d, want %v", name, got, list.Total, tc.want)
		}
		// The figures are the library's, whatever the list is kept to.
		if tc.q.LibraryID == 0 && list.Figures.Titles != 9 {
			t.Errorf("%s: figures of %d titles", name, list.Figures.Titles)
		}
	}
	// The order by title is the one the library's own pages have.
	_, got := listed(t, tr, TitlesQuery{Sort: "title", Kind: "show", Name: func(_ string, id int64, _ string) string { return fmt.Sprint(9 - id) }})
	if want := []string{kiln, engines, harbor}; !slices.Equal(got, want) {
		t.Errorf("by the names given: %v, want %v", got, want)
	}
}

// A history that is trimmed doesn't turn what it had into titles nobody
// watched: people's own places and marks still say, and so does what was
// brought from Plex. Only where all of those are silent is a title one the
// server can't know of, and the reply says from when it does.
func TestTitlesWhoseHistoryIsTrimmed(t *testing.T) {
	t.Parallel()
	tr, c, conn := newTracker(t, noMin())
	seedTitles(t, conn)
	if list, _ := listed(t, tr, TitlesQuery{Filter: TitlesNever}); list.KnownFrom != "" || list.KeptFrom != "" || list.Total != 9 {
		t.Errorf("with no history: %d never watched, known from %q", list.Total, list.KnownFrom)
	}
	old := time.Date(2024, 10, 5, 20, 0, 0, 0, time.UTC)
	for _, it := range []Item{titleItems.beacon, titleItems.copperBay, titleItems.orchard, titleItems.marsh, titleItems.lamp} {
		c.t = old
		watch(t, tr, c, finishing(1, it))
	}
	watchState(t, conn, 1, "movie", 1, 1, 0, true, old.Add(5*time.Minute)) // the play's own finish
	mustExec(t, conn, `INSERT INTO plex_history_events (machine_identifier, source_epoch, user_id, plex_user_id, source_key, fingerprint, item_type, item_id, title, viewed_at, imported_at)
		VALUES ('m', 'e', 1, 1, 'k', 'f', 'movie', 2, 'x', '2024-02-01T20:00:00.000Z', '2026-10-01T00:00:00.000Z')`)
	watchState(t, conn, 2, "movie", 7, 0, 0, true, old.AddDate(0, 1, 0))
	watchState(t, conn, 2, "episode", 2, 21, time.Second, false, old) // a glance is no viewing
	c.t = time.Date(2026, 10, 29, 20, 0, 0, 0, time.UTC)
	watch(t, tr, c, sitting{user: 2, item: titleItems.lanterns, plays: time.Minute})

	list, never := listed(t, tr, TitlesQuery{Filter: TitlesNever, Sort: "title"})
	if want := []string{beaconToo, kiln, engines}; !slices.Equal(never, want) || list.KnownFrom != "2024-10-05" || list.KeptFrom != "" {
		t.Errorf("before: never watched %v, known from %q, kept from %q; want %v", never, list.KnownFrom, list.KeptFrom, want)
	}

	cfg := noMin()
	cfg.RetentionDays, cfg.MinPlay = 90, 2*time.Minute
	tr.SetConfig(cfg)
	if n, err := tr.Trim(t.Context()); err != nil || n != 5 {
		t.Fatalf("trimmed %d plays: %v", n, err)
	}
	list, never = listed(t, tr, TitlesQuery{Filter: TitlesNever, Sort: "title"})
	if want := []string{beaconToo, harbor, kiln, engines, orchard}; !slices.Equal(never, want) {
		t.Errorf("after: never watched %v, want %v", never, want)
	}
	if list.KnownFrom != "2026-07-31" || list.KeptFrom != "2026-07-31" {
		t.Errorf("known from %q, kept from %q", list.KnownFrom, list.KeptFrom)
	}
	if list, _ := listed(t, tr, TitlesQuery{Days: 30}); list.KnownFrom != "2026-07-31" || list.KeptFrom != "" {
		t.Errorf("30 days: known from %q, kept from %q", list.KnownFrom, list.KeptFrom)
	}
	list, year := listed(t, tr, TitlesQuery{Filter: TitlesYear, Sort: "title"})
	if want := []string{beacon, copperBay, marsh}; !slices.Equal(year, want) {
		t.Errorf("not in a year: %v, want %v", year, want)
	}
	for name, want := range map[string]string{beacon: "2024-10-05T20:05:00.000Z", copperBay: "2024-02-01T20:00:00.000Z", marsh: ""} {
		got := ""
		if l := list.line(t, name); l.LastAt != nil {
			got = db.FormatTime(*l.LastAt)
		}
		if got != want {
			t.Errorf("%s was last watched %q, want %q", name, got, want)
		}
	}
	// All that was watched and all that never was are all there is.
	list, _ = listed(t, tr, TitlesQuery{})
	if f := list.Figures; f.Watched+f.Never != f.Titles {
		t.Errorf("figures %+v", f)
	}
}

// What keeps a title out of a list people clear out from: any sign that
// someone watched it this year, and anyone having finished it.
func TestTitlesNotInAYearOrLeft(t *testing.T) {
	t.Parallel()
	tr, c, conn := titlesTracker(t)
	is := func(filter, name string) bool {
		t.Helper()
		_, names := listed(t, tr, TitlesQuery{Filter: filter})
		return slices.Contains(names, name)
	}
	day := func(ago int) time.Time { return c.t.AddDate(0, 0, -ago) }
	for name, tc := range map[string]struct {
		user, file int64
		ago        int
		want       bool
	}{
		"a mark made this year":                         {2, 0, 300, false},
		"an older mark":                                 {2, 0, 366, true},
		"a play this year the history missed":           {2, 1, 300, false},
		"one by someone whose history isn't recorded":   {3, 1, 300, false},
		"an older one by someone who isn't recorded":    {3, 1, 366, true},
		"the first day of the year that ends today":     {2, 1, 364, false},
		"the last day before the year that ends today ": {2, 1, 365, true},
	} {
		mustExec(t, conn, `DELETE FROM watch_state WHERE item_type = 'movie' AND item_id = 1`)
		watchState(t, conn, tc.user, "movie", 1, tc.file, time.Hour, tc.file == 0, day(tc.ago))
		if got := is(TitlesYear, beacon); got != tc.want {
			t.Errorf("%s: not watched in a year is %v", name, got)
		}
	}
	if !is(TitlesLeft, marsh) {
		t.Error("three viewings and none finished is not one left")
	}
	watchState(t, conn, 3, "movie", 7, 0, 0, true, c.t)
	if is(TitlesLeft, marsh) {
		t.Error("one somebody marked as watched is still one left")
	}
	// Plex keeps only what was watched to the end.
	mustExec(t, conn, `DELETE FROM watch_state WHERE item_type = 'movie' AND item_id = 7`)
	mustExec(t, conn, `INSERT INTO plex_history_events (machine_identifier, source_epoch, user_id, plex_user_id, source_key, fingerprint, item_type, item_id, title, viewed_at, imported_at)
		VALUES ('m', 'e', 2, 2, 'k', 'f', 'movie', 7, 'x', '2024-02-01T20:00:00.000Z', '2026-10-01T00:00:00.000Z')`)
	if is(TitlesLeft, marsh) {
		t.Error("one somebody finished in Plex is still one left")
	}
	mustExec(t, conn, `DELETE FROM plex_history_events`)
	// In a period with two of its three viewings it has too few.
	mustExec(t, conn, `UPDATE plays SET started_at = '2026-08-01T00:00:00.000Z' WHERE id = (SELECT MIN(id) FROM plays WHERE history_item_id = (SELECT id FROM history_items WHERE movie_id = 7))`)
	tr.TitlesMoved()
	if _, names := listed(t, tr, TitlesQuery{Days: 30, Filter: TitlesLeft}); names != nil {
		t.Errorf("left, of 30 days: %v", names)
	}
	if !is(TitlesLeft, marsh) {
		t.Error("nor is it one left for all time")
	}
}

// Nobody ever finished what is started and left, in the period or before
// it: someone who did, and began it again since, has a place that says they
// have not.
func TestATitleFinishedBeforeThePeriodIsNotLeft(t *testing.T) {
	t.Parallel()
	tr, c, conn := titlesTracker(t)
	now := c.t
	watchState(t, conn, 1, "movie", 7, 10, 5*time.Minute, false, now)
	left := func(days int) bool {
		t.Helper()
		_, names := listed(t, tr, TitlesQuery{Days: days, Filter: TitlesLeft})
		return slices.Contains(names, marsh)
	}
	if !left(30) || !left(0) {
		t.Fatal("begun three times by two people and never finished, and it is not one left")
	}
	c.t = time.Date(2026, 8, 1, 20, 0, 0, 0, time.UTC)
	watch(t, tr, c, finishing(1, titleItems.marsh))
	c.t = now
	if left(30) || left(0) {
		t.Errorf("finished in August: left in the last 30 days %v, of all time %v", left(30), left(0))
	}
	list, _ := listed(t, tr, TitlesQuery{Days: 30})
	if l := list.line(t, marsh); l.Viewings != 3 || l.Finished != 0 {
		t.Errorf("its line for the period: %+v", l)
	}
}

// A viewing that took several sittings is one, with all their time, finished
// when the last of them was. A play still going on is in none of it, though
// how far it has come is saved as it goes.
func TestTitlesCountViewingsAndNotSittings(t *testing.T) {
	t.Parallel()
	tr, c, conn := titlesTracker(t)
	mustExec(t, conn, `INSERT INTO users (id, name, password_hash) VALUES (4, 'dee', 'x')`)
	check := func(when string, want TitlePlays) {
		t.Helper()
		list, _ := listed(t, tr, TitlesQuery{Days: 30})
		page, err := tr.Title(t.Context(), "movie", 2)
		if err != nil {
			t.Fatal(err)
		}
		for where, got := range map[string]TitlePlays{"its line": list.line(t, copperBay).TitlePlays, "its page": page.TitlePlays} {
			if got.LastAt = nil; !reflect.DeepEqual(got, want) {
				t.Errorf("%s, %s:\n%+v\nwant\n%+v", when, where, got, want)
			}
		}
	}
	minutes := func(m int64) int64 { return m * 60_000 }
	want := TitlePlays{Viewings: 2, People: 2, PlayedMs: minutes(34), Finished: 1, Original: 1, SoundConverted: 1, EverWatched: true}
	check("before", want)
	// bob goes on from the half hour he left it at, and once more to the end.
	watch(t, tr, c, sitting{user: 2, item: titleItems.copperBay, from: 30 * time.Minute, plays: 10 * time.Minute})
	c.add(time.Hour)
	watch(t, tr, c, finishing(2, titleItems.copperBay))
	want.PlayedMs, want.Finished, want.Original, want.SoundConverted = minutes(48), 2, 2, 0
	check("in three sittings", want)
	id := watch(t, tr, c, sitting{user: 4, item: titleItems.copperBay, plays: 20 * time.Minute, running: true})
	var saved int64
	if err := conn.QueryRowContext(t.Context(), `SELECT played_ms FROM plays WHERE public_id = ? AND stopped_at IS NULL`, id).Scan(&saved); err != nil || saved == 0 {
		t.Fatalf("a play going on has %d ms saved: %v", saved, err)
	}
	tr.TitlesMoved() // read afresh, as after any other play ends
	check("while dee is watching", want)
}

// An episode the library has two files of is one episode, with both files.
func TestAnEpisodeWithTwoFiles(t *testing.T) {
	t.Parallel()
	tr, _, conn := titlesTracker(t)
	mustExec(t, conn, `INSERT INTO media_files (id, library_id, path, size, mtime) VALUES (30, 2, '/tv/h/s01e01 4k.mkv', 500, '')`)
	mustExec(t, conn, `INSERT INTO episode_files (episode_id, media_file_id) VALUES (2, 30)`)
	list, _ := listed(t, tr, TitlesQuery{})
	page, err := tr.Title(t.Context(), "show", 1)
	if err != nil {
		t.Fatal(err)
	}
	for where, l := range map[string]LibraryTitle{"its line": list.line(t, harbor).LibraryTitle, "its page": page.LibraryTitle} {
		if l.Episodes != 4 || l.FileCount != 5 || l.Bytes != 571 {
			t.Errorf("%s: %d episodes in %d files of %d bytes, want 4 in 5 of 571", where, l.Episodes, l.FileCount, l.Bytes)
		}
	}
}

// Why a title is always converted is why it was in the period, and not what
// it was over the years before.
func TestATitlesReasonIsThePeriods(t *testing.T) {
	t.Parallel()
	tr, c, _ := titlesTracker(t)
	now := c.t
	c.t = time.Date(2026, 8, 1, 20, 0, 0, 0, time.UTC)
	for range 4 {
		watch(t, tr, c, sitting{user: 2, item: titleItems.lanterns, device: "old", name: "Old TV", plays: 5 * time.Minute, stream: Stream{Mode: "audio", Quality: "original", Reasons: []string{"client cannot decode dts audio"}}})
		c.add(time.Hour)
	}
	c.t = now
	for days, want := range map[int]string{30: "video-format 3 Tablet", 0: "audio-format 5 Old TV"} {
		list, _ := listed(t, tr, TitlesQuery{Days: days, Filter: TitlesConverted})
		r := list.line(t, lanterns).Reason
		if r == nil || r.Mostly == nil || r.Mostly.Device == nil {
			t.Fatalf("%d days: %s", days, jsonText(r))
		}
		if got := fmt.Sprint(r.Reason, " ", r.Plays, " ", r.Mostly.Device.Name); got != want {
			t.Errorf("%d days: %q, want %q", days, got, want)
		}
	}
}

// Last watched is when the newest viewing there is started. A place someone
// has saved since is no viewing, and says so only of a title without one.
func TestLastWatchedIsTheNewestViewing(t *testing.T) {
	t.Parallel()
	tr, _, conn := titlesTracker(t)
	list, _ := listed(t, tr, TitlesQuery{})
	want := list.line(t, copperBay).LastAt
	watchState(t, conn, 1, "movie", 2, 2, time.Hour, false, time.Date(2026, 10, 20, 20, 0, 0, 0, time.UTC))
	list, _ = listed(t, tr, TitlesQuery{})
	page, err := tr.Title(t.Context(), "movie", 2)
	if err != nil {
		t.Fatal(err)
	}
	for where, got := range map[string]*time.Time{"its line": list.line(t, copperBay).LastAt, "its page": page.LastAt} {
		if got == nil || want == nil || !got.Equal(*want) {
			t.Errorf("%s: %v, want %v", where, got, want)
		}
	}
}

// A file played before anyone matched it has its plays under the file, and
// leaves nobody a place. Once it is a title's, that title was watched, though
// the history has it under another name and nothing says when.
func TestATitleWatchedBeforeItsFileWasMatched(t *testing.T) {
	t.Parallel()
	tr, c, conn := newTracker(t, noMin())
	seedTitles(t, conn)
	now := c.t
	unmatched := func(file int64) sitting {
		s := finishing(2, Item{Type: "file", ItemID: file, Title: fmt.Sprint("file ", file)})
		s.file = file
		return s
	}
	never := func() []string {
		t.Helper()
		_, names := listed(t, tr, TitlesQuery{Filter: TitlesNever, Sort: "title"})
		return names
	}
	// A film's, a year and a half ago.
	c.t = time.Date(2025, 3, 1, 20, 0, 0, 0, time.UTC)
	watch(t, tr, c, unmatched(6))
	// Another's, an episode's, and one of a film's that is still going on.
	c.t = now
	watch(t, tr, c, unmatched(11))
	watch(t, tr, c, unmatched(25))
	running := unmatched(8)
	running.running = true
	watch(t, tr, c, running)
	if got, want := never(), []string{beacon, beaconToo, copperBay, harbor, marsh, lanterns, engines}; !slices.Equal(got, want) {
		t.Errorf("never watched: %v, want %v", got, want)
	}
	mustExec(t, conn, `INSERT INTO movies (id, library_id, tmdb_id, title) VALUES (8, 1, 18, 'Found at Last')`)
	mustExec(t, conn, `UPDATE media_files SET movie_id = 8 WHERE id = 11`)
	list, all := listed(t, tr, TitlesQuery{Sort: "title"})
	if slices.Contains(never(), "movie 8") || list.Figures.Never != 7 || !slices.Contains(all, "movie 8") {
		t.Fatalf("once matched: never watched %v, watched %v", never(), all)
	}
	if l := list.line(t, "movie 8"); !l.EverWatched || l.LastAt != nil || l.Viewings != 0 || l.People != 0 {
		t.Errorf("its line: %+v", l)
	}
	page, err := tr.Title(t.Context(), "movie", 8)
	if err != nil || !page.EverWatched || page.LastAt != nil || page.Viewings != 0 || len(page.Watchers) != 0 {
		t.Errorf("its page: %s (%v)", jsonText(page), err)
	}
	if page, err := tr.Title(t.Context(), "show", 3); err != nil || !page.EverWatched {
		t.Errorf("the show's page: %s (%v)", jsonText(page), err)
	}
	if _, names := listed(t, tr, TitlesQuery{Days: 30}); slices.Contains(names, "movie 8") {
		t.Errorf("in a period it has no viewing in: %v", names)
	}
	// It is nothing to clear out until the play is a year old, either.
	if _, year := listed(t, tr, TitlesQuery{Filter: TitlesYear, Sort: "title"}); !slices.Equal(year, []string{orchard}) {
		t.Errorf("not in a year: %v", year)
	}
}

// A play that ends between the two reads a list is made of is in both or in
// neither: the count is kept until the history changes, and one that missed
// it would go on saying nobody watched the title.
func TestATitleFirstWatchedBetweenTwoReads(t *testing.T) {
	t.Parallel()
	tr, c, _ := titlesTracker(t)
	if _, err := tr.titleHistory(t.Context()); err != nil {
		t.Fatal(err)
	}
	watch(t, tr, c, finishing(1, movie(5, "Beacon at Dawn")))
	counts, err := tr.titlePlays(t.Context(), 30)
	if key := (titleID{id: 5}); err != nil || counts.plays[key].Viewings != 1 || counts.last[key] == "" {
		t.Errorf("counted %+v, last watched %q (%v)", counts.plays[key], counts.last[key], err)
	}
	for range 2 {
		list, _ := listed(t, tr, TitlesQuery{Days: 30})
		if l := list.line(t, beaconToo); l.Viewings != 1 || l.People != 1 || l.Finished != 1 || l.LastAt == nil {
			t.Errorf("the list after: %+v", l)
		}
	}
}

// People whose accounts are gone are told apart by the name their plays
// kept, and an account that is deleted takes what it watched with it.
func TestTitlesOfPeopleWhoAreGone(t *testing.T) {
	t.Parallel()
	tr, c, conn := titlesTracker(t)
	for _, name := range []string{"dee", "eli"} {
		id := watch(t, tr, c, finishing(1, titleItems.copperBay))
		mustExec(t, conn, `UPDATE plays SET user_id = NULL, user_name = ? WHERE public_id = ?`, name, id)
	}
	tr.TitlesMoved()
	list, _ := listed(t, tr, TitlesQuery{Days: 30})
	if l := list.line(t, copperBay); l.People != 4 || l.Viewings != 4 {
		t.Errorf("the line: %+v", l)
	}

	mustExec(t, conn, `UPDATE users SET is_admin = 1 WHERE id = 2`)
	mustExec(t, conn, `DELETE FROM users WHERE id = 1`)
	tr.ForgetUser(1)
	if _, never := listed(t, tr, TitlesQuery{Filter: TitlesNever, Sort: "title"}); !slices.Equal(never, []string{beacon, beaconToo, orchard}) {
		t.Errorf("never watched once ann is gone: %v", never)
	}
}

// Folders that move into another library bring their titles: two of one film
// become one, with the viewings of both, though nothing was played since.
func TestTitlesOfCombinedLibraries(t *testing.T) {
	t.Parallel()
	tr, c, conn := titlesTracker(t)
	watch(t, tr, c, finishing(2, movie(5, "Beacon at Dawn")))
	list, _ := listed(t, tr, TitlesQuery{})
	if one, two := list.line(t, beacon), list.line(t, beaconToo); one.Viewings != 1 || two.Viewings != 1 || one.Library != "Movies" || two.Library != "Old movies" {
		t.Errorf("in two libraries: %+v and %+v", one, two)
	}
	// What combining them does to the two rows.
	mustExec(t, conn, `UPDATE media_files SET library_id = 1, movie_id = 1 WHERE movie_id = 5`)
	mustExec(t, conn, `UPDATE plays SET history_item_id = (SELECT id FROM history_items WHERE movie_id = 1) WHERE history_item_id = (SELECT id FROM history_items WHERE movie_id = 5)`)
	mustExec(t, conn, `DELETE FROM history_items WHERE movie_id = 5`)
	mustExec(t, conn, `DELETE FROM movies WHERE id = 5`)
	tr.TitlesMoved()
	list, _ = listed(t, tr, TitlesQuery{})
	if one := list.line(t, beacon); one.Viewings != 2 || one.People != 2 || one.FileCount != 2 || one.Bytes != 150 || list.Figures.Titles != 8 {
		t.Errorf("combined: %+v of %d", one, list.Figures.Titles)
	}
}

// historyOf is what the history has of some words: each viewing's title,
// and what it opens.
func historyOf(t *testing.T, tr *Tracker, q string) []string {
	t.Helper()
	page, err := tr.History(t.Context(), Filter{Q: q})
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, r := range page.Items {
		out = append(out, strings.TrimSpace(fmt.Sprintf("%s %s %s %s", r.Item.Type, r.Item.ShowTitle, r.Item.Title,
			jsonText(map[string]*int64{"movie": r.Item.MovieID, "show": r.Item.ShowID, "episode": r.Item.EpisodeID}))))
	}
	return out
}

func viewingsOf(t *testing.T, tr *Tracker, f Filter) int64 {
	t.Helper()
	page, err := tr.History(t.Context(), f)
	if err != nil {
		t.Fatal(err)
	}
	return page.Total
}

// The id of a movie that is deleted is given to the next one added when it
// was the newest. The history of the old one stays under its name, and none
// of it is the new one's.
func TestAMovieWithADeletedOnesID(t *testing.T) {
	t.Parallel()
	tr, c, conn := titlesTracker(t)
	watchState(t, conn, 1, "movie", 7, 10, time.Hour, false, c.t)
	mustExec(t, conn, `INSERT INTO plex_history_events (machine_identifier, source_epoch, user_id, plex_user_id, source_key, fingerprint, item_type, item_id, title, viewed_at, imported_at)
		VALUES ('m', 'e', 2, 2, 'k', 'f', 'movie', 7, 'x', '2024-02-01T20:00:00.000Z', '2026-10-01T00:00:00.000Z')`)
	old := historyOf(t, tr, "marsh")
	if want := `movie  Marsh Light {"episode":null,"movie":7,"show":null}`; len(old) != 3 || old[0] != want {
		t.Fatalf("while it is there: %v, want %q thrice", old, want)
	}
	mustExec(t, conn, `DELETE FROM movies WHERE id = 7`)
	if page, err := tr.Title(t.Context(), "movie", 7); err != nil || !page.Gone || page.Title != "Marsh Light" || page.Viewings != 3 || viewingsOf(t, tr, Filter{MovieID: 7}) != 3 {
		t.Errorf("until its id is taken it has its page: %s (%v)", jsonText(page), err)
	}

	mustExec(t, conn, `INSERT INTO movies (library_id, tmdb_id, title) VALUES (1, 99, 'New Arrival')`)
	mustExec(t, conn, `INSERT INTO media_files (library_id, path, size, mtime, movie_id) VALUES (1, '/movies/new.mkv', 77, '', (SELECT id FROM movies WHERE tmdb_id = 99))`)
	_, never := listed(t, tr, TitlesQuery{Filter: TitlesNever, Sort: "title"})
	if want := []string{marsh, orchard}; !slices.Equal(never, want) {
		t.Fatalf("never watched: %v, want %v with the old id", never, want)
	}
	page, err := tr.Title(t.Context(), "movie", 7)
	if err != nil || page.Title != "New Arrival" || page.Viewings != 0 || len(page.Watchers) != 0 || page.EverWatched {
		t.Errorf("the new one's page: %s (%v)", jsonText(page), err)
	}
	if n := viewingsOf(t, tr, Filter{MovieID: 7}); n != 0 {
		t.Errorf("the history of the new one has %d viewings", n)
	}
	// And once someone watches it, the two are still apart.
	watch(t, tr, c, finishing(2, movie(7, "New Arrival")))
	if got, want := historyOf(t, tr, "marsh"), `movie  Marsh Light {"episode":null,"movie":null,"show":null}`; len(got) != 3 || got[0] != want {
		t.Errorf("the old one's: %v, want %q thrice", got, want)
	}
	if n := viewingsOf(t, tr, Filter{MovieID: 7}); n != 1 {
		t.Errorf("the history of the new one has %d viewings, want 1", n)
	}
	list, _ := listed(t, tr, TitlesQuery{})
	if l := list.line(t, marsh); l.Title != "New Arrival" || l.Viewings != 1 || l.People != 1 {
		t.Errorf("the new one's line: %+v", l)
	}
	cards, err := tr.Cards(t.Context(), StatsQuery{})
	if err != nil {
		t.Fatal(err)
	}
	top := map[string]string{}
	for _, m := range cards.PopularMovies {
		top[m.Title] = fmt.Sprint(m.Plays, " ", jsonText(m.MovieID))
	}
	if top["Marsh Light"] != "3 null" || top["New Arrival"] != "1 7" {
		t.Errorf("the most popular movies: %v", top)
	}
}

// A show's id is its episodes' to keep too, and theirs are taken as well.
func TestAShowWithADeletedOnesID(t *testing.T) {
	t.Parallel()
	tr, c, conn := titlesTracker(t)
	mustExec(t, conn, `INSERT INTO users (id, name, password_hash) VALUES (4, 'dee', 'x')`)
	ash := episode(8, 3, "Old Kiln", "Ash", 1, 1)
	watch(t, tr, c, sitting{user: 2, item: ash, plays: 10 * time.Minute})
	c.add(time.Hour)
	watch(t, tr, c, sitting{user: 2, item: ash, from: 10 * time.Minute, plays: 10 * time.Minute})
	running := watch(t, tr, c, sitting{user: 4, item: ash, plays: time.Minute, running: true})
	mustExec(t, conn, `DELETE FROM shows WHERE id = 3`)
	if page, err := tr.Title(t.Context(), "show", 3); err != nil || !page.Gone || page.Title != "Old Kiln" || page.Viewings != 1 {
		t.Errorf("until its id is taken it has its page: %s (%v)", jsonText(page), err)
	}

	mustExec(t, conn, `INSERT INTO shows (library_id, tmdb_id, title) VALUES (2, 99, 'New Harvest')`)
	mustExec(t, conn, `INSERT INTO seasons (show_id, number) VALUES (3, 1)`)
	mustExec(t, conn, `INSERT INTO episodes (season_id, show_id, number, title) VALUES ((SELECT id FROM seasons WHERE show_id = 3), 3, 1, 'Seed')`)
	mustExec(t, conn, `INSERT INTO episode_files (episode_id, media_file_id) VALUES (8, 25)`)
	// Someone was still watching the old one.
	if _, err := tr.Heartbeat(t.Context(), running, 4, 0, Report{PositionMs: 90_000, State: StateStopped, Stalls: -1}); err != nil {
		t.Fatal(err)
	}
	if _, never := listed(t, tr, TitlesQuery{Filter: TitlesNever, Sort: "title"}); !slices.Contains(never, kiln) {
		t.Errorf("never watched: %v, want the new show, %s, in it", never, kiln)
	}
	page, err := tr.Title(t.Context(), "show", 3)
	if err != nil || page.Title != "New Harvest" || page.Viewings != 0 || len(page.Watchers) != 0 || page.EverWatched || page.Seasons[0].Episodes[0].ID != 8 {
		t.Errorf("the new one's page: %s (%v)", jsonText(page), err)
	}
	if show, ep := viewingsOf(t, tr, Filter{ShowID: 3}), viewingsOf(t, tr, Filter{EpisodeID: 8}); show != 0 || ep != 0 {
		t.Errorf("the history of the new one has %d viewings, and of its episode %d", show, ep)
	}
	watch(t, tr, c, finishing(1, episode(8, 3, "New Harvest", "Seed", 1, 1)))
	if got, want := historyOf(t, tr, "kiln"), `episode Old Kiln Ash {"episode":null,"movie":null,"show":null}`; len(got) != 2 || got[0] != want || got[1] != want {
		t.Errorf("the old one's: %v, want %q twice", got, want)
	}
	if show, ep := viewingsOf(t, tr, Filter{ShowID: 3}), viewingsOf(t, tr, Filter{EpisodeID: 8}); show != 1 || ep != 1 {
		t.Errorf("the history of the new one has %d viewings, and of its episode %d, want 1 and 1", show, ep)
	}
	cards, err := tr.Cards(t.Context(), StatsQuery{})
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range cards.TopShows {
		if s.ShowID != nil && *s.ShowID == 3 && (s.Title != "New Harvest" || s.Plays != 1) {
			t.Errorf("the new one among the most watched: %+v", s)
		}
	}
}

// An episode's id can be taken by another show's, while the show it was of
// keeps its own.
func TestAnEpisodeWithADeletedOnesID(t *testing.T) {
	t.Parallel()
	tr, c, conn := titlesTracker(t)
	watch(t, tr, c, finishing(2, episode(8, 3, "Old Kiln", "Ash", 1, 1)))
	mustExec(t, conn, `DELETE FROM shows WHERE id = 3`)
	mustExec(t, conn, `INSERT INTO episodes (season_id, show_id, number, title) VALUES (4, 2, 2, 'Two')`)
	two := episode(8, 2, "Quiet Engines", "Two", 1, 2)
	watch(t, tr, c, finishing(1, two))
	if got, want := historyOf(t, tr, "kiln"), []string{`episode Old Kiln Ash {"episode":null,"movie":null,"show":3}`}; !slices.Equal(got, want) {
		t.Errorf("the old one's: %v, want %v", got, want)
	}
	for id, want := range map[int64]string{3: "Old Kiln: Ash 1", 2: "Quiet Engines: One 0, Two 1"} {
		page, err := tr.Title(t.Context(), "show", id)
		if err != nil {
			t.Fatal(err)
		}
		var episodes []string
		for _, e := range page.Seasons[0].Episodes {
			episodes = append(episodes, fmt.Sprint(e.Title, " ", e.Viewings))
		}
		if got := page.Title + ": " + strings.Join(episodes, ", "); got != want {
			t.Errorf("show %d: %q, want %q", id, got, want)
		}
	}
}
