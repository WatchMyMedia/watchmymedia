package activity

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"testing"
	"time"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/probe"
)

// A title's page and its line for all time say the same of it.
func TestATitlesPageAgreesWithItsLine(t *testing.T) {
	t.Parallel()
	tr, _, _ := titlesTracker(t)
	list, _ := listed(t, tr, TitlesQuery{})
	for _, l := range list.Items {
		page, err := tr.Title(t.Context(), l.Kind, l.ID)
		if err != nil {
			t.Fatal(err)
		}
		people := int64(0)
		for _, w := range page.Watchers {
			if w.Viewings > 0 {
				people++
			}
		}
		if people != l.People || page.People != int64(len(page.Watchers)) {
			t.Errorf("%s: %d of %d people with viewings, %d on its line", l.Title, people, page.People, l.People)
		}
		page.People = l.People
		if got, want := jsonText(page.TitlePlays), jsonText(l.TitlePlays); got != want {
			t.Errorf("%s:\n%s\nits line\n%s", l.Title, got, want)
		}
		if got, want := jsonText(page.LibraryTitle), jsonText(l.LibraryTitle); got != want {
			t.Errorf("%s:\n%s\nits line\n%s", l.Title, got, want)
		}
		if l.Reason != nil && jsonText(page.Conversions.Reasons[0]) != jsonText(l.Reason) {
			t.Errorf("%s: %s, its line %s", l.Title, jsonText(page.Conversions), jsonText(l.Reason))
		}
	}
}

func TestAShowsPage(t *testing.T) {
	t.Parallel()
	tr, c, conn := titlesTracker(t)
	// A special, the episode with no file, one the library never listed,
	// and what Plex and a mark add.
	watch(t, tr, c, finishing(2, titleItems.special))
	watch(t, tr, c, finishing(2, titleItems.calm))
	c.add(time.Hour)
	watch(t, tr, c, sitting{user: 1, item: episode(99, 1, "Harbor Lights", "The tide", 2, 4), plays: time.Minute})
	watchState(t, conn, 1, "episode", 5, 23, 0, true, c.t)
	watchState(t, conn, 3, "episode", 2, 21, 0, true, c.t)
	mustExec(t, conn, `INSERT INTO users (id, name, password_hash) VALUES (4, 'dee', 'x')`)
	watchState(t, conn, 4, "episode", 4, 0, 0, true, c.t)
	mustExec(t, conn, `INSERT INTO plex_history_events (machine_identifier, source_epoch, user_id, plex_user_id, source_key, fingerprint, item_type, item_id, title, viewed_at, imported_at)
		VALUES ('m', 'e', 4, 1, 'k', 'f', 'episode', 3, 'x', '2024-02-01T20:00:00.000Z', '2026-10-01T00:00:00.000Z')`)

	page, err := tr.Title(t.Context(), "show", 1)
	if err != nil {
		t.Fatal(err)
	}
	type ep struct {
		at                                   string
		gone                                 bool
		people, finished, viewings, troubled int64
	}
	var got []ep
	for _, s := range page.Seasons {
		for _, e := range s.Episodes {
			got = append(got, ep{fmt.Sprintf("%d×%d %s", s.Number, e.Number, e.Title), e.Gone, e.People, e.Finished, e.Viewings, e.Troubled})
		}
	}
	// In order with specials last. The third season has its episode with no
	// file, since somebody watched it; the second has only the one episode
	// the history knows, and no name.
	if want := []ep{
		{"1×1 The lamp", false, 2, 1, 2, 0},
		{"1×2 The oil", false, 2, 2, 1, 0},
		{"1×3 The wick", false, 1, 1, 0, 0},
		{"2×4 The tide", true, 1, 0, 1, 0},
		{"3×1 The storm", false, 1, 1, 1, 1},
		{"3×2 The calm", true, 1, 1, 1, 0},
		{"0×1 Before the lights", false, 1, 1, 1, 0},
	}; !slices.Equal(got, want) {
		t.Errorf("episodes:\n%+v\nwant\n%+v", got, want)
	}
	if page.Episodes != 6 || page.Viewings != 7 || page.Gone {
		t.Errorf("%d episodes, %d viewings, gone %v", page.Episodes, page.Viewings, page.Gone)
	}
	watchers := map[string]TitleWatcher{}
	for _, w := range page.Watchers {
		watchers[w.User.Name] = w
	}
	// Someone whose history isn't recorded is not named.
	if names := slices.Sorted(maps.Keys(watchers)); !slices.Equal(names, []string{"ann", "bob", "dee"}) {
		t.Errorf("watched by %v", names)
	}
	for name, want := range map[string]struct {
		at       EpisodeNumber
		place    int64
		done     bool
		episodes int64
		all      bool
	}{
		// Her own finish says more than the viewing, which stopped early.
		"ann": {EpisodeNumber{3, 1}, 5, true, 3, false},
		"bob": {EpisodeNumber{3, 2}, 6, true, 1, false},
		"dee": {EpisodeNumber{1, 3}, 3, true, 2, false},
	} {
		w := watchers[name]
		if w.Furthest == nil || w.Furthest.EpisodeNumber != want.at || w.Furthest.Place != want.place || w.Furthest.Finished != want.done || w.Episodes != want.episodes || w.Finished != want.all || w.Stopped != nil {
			t.Errorf("%s: %s", name, jsonText(w))
		}
	}
	// Finishing what the library has is finishing the show, whatever is
	// missing from it.
	for _, e := range []int64{2, 3, 4, 5} {
		mustExec(t, conn, `INSERT OR REPLACE INTO watch_state (user_id, item_type, item_id, completed, updated_at) VALUES (2, 'episode', ?, 1, ?)`, e, db.FormatTime(c.t))
	}
	page, err = tr.Title(t.Context(), "show", 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range page.Watchers {
		if w.Finished != (w.User.Name == "bob") {
			t.Errorf("%s has finished it: %v", w.User.Name, w.Finished)
		}
	}
	// A file that holds two episodes is one, and says both.
	var files []string
	for _, f := range page.Files {
		files = append(files, f.Name+" "+jsonText(f.Episodes))
	}
	if want := []string{
		`s01e01.mkv [{"seasonNumber":1,"episodeNumber":1}]`,
		`s01e02e03.mkv [{"seasonNumber":1,"episodeNumber":2},{"seasonNumber":1,"episodeNumber":3}]`,
		`s03e01.mkv [{"seasonNumber":3,"episodeNumber":1}]`,
		`s00e01.mkv [{"seasonNumber":0,"episodeNumber":1}]`,
	}; !slices.Equal(files, want) || page.Bytes != 71 || page.FileCount != 4 {
		t.Errorf("files %v of %d bytes", files, page.Bytes)
	}
	// Only marks: nobody has got further than a mark says, and the page
	// lists the episodes there are.
	page, err = tr.Title(t.Context(), "show", 2)
	if err != nil || len(page.Watchers) != 1 || page.Watchers[0].LastAt != nil || page.LastAt != nil || !page.EverWatched || !page.Watchers[0].Finished || len(page.Seasons) != 1 {
		t.Errorf("a show only marked: %s (%v)", jsonText(page), err)
	}
}

func TestAMoviesPage(t *testing.T) {
	t.Parallel()
	tr, c, conn := titlesTracker(t)
	probed, err := probe.Encode(&probe.MediaInfo{Audio: []probe.AudioStream{{Codec: "dts", Profile: "DTS-HD MA", Channels: 6}, {Codec: "aac", Channels: 2}}})
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, conn, `UPDATE media_files SET probe = ? WHERE id = 9`, string(probed))
	mustExec(t, conn, `UPDATE media_files SET probe = 'not a probe' WHERE id = 2`)
	page, err := tr.Title(t.Context(), "movie", 6)
	if err != nil {
		t.Fatal(err)
	}
	if page.Conversions.Plays != 4 || len(page.Conversions.Reasons) != 2 || page.Conversions.Reasons[0].Reason != "video-format" || page.Conversions.Reasons[1].Reason != "audio-format" {
		t.Errorf("why: %s", jsonText(page.Conversions))
	}
	// Each device it was converted for: how many of its viewings, and why.
	type device struct {
		name, who                string
		viewings, sound, picture int64
		reason                   string
		plays                    int64
	}
	var devices []device
	for _, d := range page.Devices {
		devices = append(devices, device{d.Device.Name, d.User.Name, d.Viewings, d.SoundConverted, d.PictureConverted, d.Reason.Reason, d.Reason.Plays})
		if d.Reason.Mostly != nil {
			t.Errorf("a device's own reason says what it mostly came from: %s", jsonText(d.Reason))
		}
	}
	if want := []device{{"Tablet", "ann", 2, 0, 2, "video-format", 2}, {"Phone", "bob", 2, 1, 1, "video-format", 1}}; !slices.Equal(devices, want) {
		t.Errorf("devices %+v, want %+v", devices, want)
	}
	if f := page.Files; len(f) != 1 || f[0].Name != "lanterns.mkv" || f[0].Container != "mkv" || f[0].VideoCodec != "hevc" || f[0].AudioCodec != "dts" || f[0].AudioProfile != "DTS-HD MA" || f[0].AudioChannels != 6 || f[0].Width != 3840 || f[0].Bytes != 60 || f[0].Episodes != nil {
		t.Errorf("files %s", jsonText(f))
	}
	if len(page.Seasons) != 0 || page.Gone {
		t.Errorf("a movie's page: %s", jsonText(page))
	}
	// One finished it, and the other stopped ten minutes in.
	for _, w := range page.Watchers {
		switch w.User.Name {
		case "ann":
			if !w.Finished || w.Stopped != nil || w.Viewings != 2 || w.PlayedMs != (24*time.Minute).Milliseconds() {
				t.Errorf("ann: %s", jsonText(w))
			}
		case "bob":
			if w.Finished || w.Stopped == nil || w.Stopped.PositionMs != (10*time.Minute).Milliseconds() || w.Stopped.DurationMs != (2*time.Hour).Milliseconds() {
				t.Errorf("bob: %s", jsonText(w))
			}
		}
	}
	// His own place, further on since, is where he stopped.
	watchState(t, conn, 2, "movie", 6, 9, time.Hour, false, c.t)
	page, err = tr.Title(t.Context(), "movie", 6)
	if err != nil {
		t.Fatal(err)
	}
	if w := page.Watchers[0]; w.User.Name != "bob" || w.Stopped == nil || w.Stopped.PositionMs != time.Hour.Milliseconds() {
		t.Errorf("bob, further on: %s", jsonText(page.Watchers))
	}
	// A device that is gone isn't listed, and what was converted for it is
	// still counted.
	mustExec(t, conn, `DELETE FROM devices WHERE name = 'Phone'`)
	page, err = tr.Title(t.Context(), "movie", 6)
	if err != nil || len(page.Devices) != 1 || page.Devices[0].Device.Name != "Tablet" || page.Conversions.Plays != 4 {
		t.Errorf("once the phone is gone: %s, %s (%v)", jsonText(page.Devices), jsonText(page.Conversions), err)
	}
	// Largest first, and never the trailer or the missing file.
	page, err = tr.Title(t.Context(), "movie", 2)
	if err != nil || len(page.Files) != 2 || page.Files[0].Name != "clouds 4k.mkv" || page.Bytes != 230 || page.Files[1].AudioProfile != "" || page.Files[1].AudioChannels != 0 {
		t.Errorf("two files: %s (%v)", jsonText(page.Files), err)
	}
}

// What a page counts, History lists: an episode's trouble opens as that
// episode's viewings with trouble, and a movie's or a show's as its own.
func TestATitlesTroubleIsTheHistorys(t *testing.T) {
	t.Parallel()
	tr, c, _ := titlesTracker(t)
	waits := []time.Duration{time.Minute, time.Minute, time.Minute}
	watch(t, tr, c, sitting{user: 2, item: titleItems.beacon, plays: time.Minute, waits: waits})
	watch(t, tr, c, sitting{user: 2, item: titleItems.lamp, plays: time.Minute, waits: waits})
	watch(t, tr, c, sitting{user: 2, item: titleItems.storm, plays: time.Minute, waits: waits})
	same := func(what string, f Filter, viewings, troubled int64) {
		t.Helper()
		for trouble, want := range map[bool]int64{false: viewings, true: troubled} {
			f.Trouble = trouble
			if page, err := tr.History(t.Context(), f); err != nil || page.Total != want {
				t.Errorf("%s, trouble %v: history has %d viewings, the page %d (%v)", what, trouble, page.Total, want, err)
			}
		}
	}
	movie, err := tr.Title(t.Context(), "movie", 1)
	if err != nil || movie.Troubled != 1 {
		t.Errorf("a movie with one of two in trouble: %d (%v)", movie.Troubled, err)
	}
	same("the movie", Filter{MovieID: 1}, movie.Viewings, movie.Troubled)
	show, err := tr.Title(t.Context(), "show", 1)
	if err != nil || show.Troubled != 3 {
		t.Errorf("a show with three: %d (%v)", show.Troubled, err)
	}
	same("the show", Filter{ShowID: 1}, show.Viewings, show.Troubled)
	for _, s := range show.Seasons {
		for _, e := range s.Episodes {
			same(e.Title, Filter{EpisodeID: e.ID}, e.Viewings, e.Troubled)
		}
	}
}

// A title whose files are gone is in no list, and keeps its page as long as
// the library or the history has something of it.
func TestAPageOfATitleThatIsGone(t *testing.T) {
	t.Parallel()
	tr, _, conn := titlesTracker(t)
	page, err := tr.Title(t.Context(), "movie", 4)
	if err != nil || !page.Gone || page.Title != "Nightjar" || page.LibraryID != 1 || page.Viewings != 1 || len(page.Files) != 0 || page.Bytes != 0 {
		t.Errorf("no file left: %s (%v)", jsonText(page), err)
	}
	mustExec(t, conn, `DELETE FROM movies WHERE id = 4`)
	mustExec(t, conn, `DELETE FROM episode_files WHERE episode_id IN (SELECT id FROM episodes WHERE show_id = 1)`)
	mustExec(t, conn, `DELETE FROM shows WHERE id = 1`)
	// Someone's place in an episode that has the number the show had.
	mustExec(t, conn, `INSERT INTO users (id, name, password_hash) VALUES (4, 'dee', 'x')`)
	watchState(t, conn, 4, "episode", 1, 0, 0, true, time.Date(2026, 10, 1, 20, 0, 0, 0, time.UTC))
	page, err = tr.Title(t.Context(), "movie", 4)
	if err != nil || !page.Gone || page.Title != "Nightjar" || page.Year != 1995 || page.LibraryID != 0 || page.Viewings != 1 {
		t.Errorf("not in the library: %s (%v)", jsonText(page), err)
	}
	page, err = tr.Title(t.Context(), "show", 1)
	if err != nil || !page.Gone || page.Title != "Harbor Lights" || page.Episodes != 3 || len(page.Seasons) != 2 || len(page.Watchers) != 2 {
		t.Fatalf("a show that is not: %s (%v)", jsonText(page), err)
	}
	for _, w := range page.Watchers {
		if w.User.Name == "ann" && (w.Furthest == nil || w.Furthest.Place != 3 || w.Finished) {
			t.Errorf("how far ann came: %s", jsonText(w))
		}
	}
	for _, gone := range []struct {
		kind string
		id   int64
	}{{"movie", 99}, {"show", 99}, {"show", 4}} {
		if _, err := tr.Title(t.Context(), gone.kind, gone.id); !errors.Is(err, sql.ErrNoRows) {
			t.Errorf("%s %d, which nothing has: %v", gone.kind, gone.id, err)
		}
	}
}

// A shape the web is written against, down to the lists that are empty and
// not absent.
func TestATitlesPageHasEveryList(t *testing.T) {
	t.Parallel()
	tr, _, conn := newTracker(t, noMin())
	seedTitles(t, conn)
	page, err := tr.Title(t.Context(), "movie", 3)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(jsonText(page)), &got); err != nil {
		t.Fatal(err)
	}
	for _, list := range []string{"watchers", "seasons", "devices", "files"} {
		if _, ok := got[list].([]any); !ok {
			t.Errorf("%s is %v", list, got[list])
		}
	}
	if got["everWatched"] != false || got["lastAt"] != nil || got["knownFrom"] != nil {
		t.Errorf("a movie nobody watched: %v", got)
	}
}

// Who watched it is still told where the history no longer does, and people
// whose accounts are gone by the names their plays kept.
func TestATitlesWatchers(t *testing.T) {
	t.Parallel()
	tr, c, conn := titlesTracker(t)
	for _, name := range []string{"dee", "eli"} {
		id := watch(t, tr, c, finishing(1, titleItems.copperBay))
		mustExec(t, conn, `UPDATE plays SET user_id = NULL, user_name = ? WHERE public_id = ?`, name, id)
	}
	page, err := tr.Title(t.Context(), "movie", 2)
	if err != nil {
		t.Fatal(err)
	}
	var who []string
	for _, w := range page.Watchers {
		who = append(who, fmt.Sprintf("%s %d", w.User.Name, w.User.ID))
	}
	if want := []string{"eli 0", "dee 0", "bob 2", "ann 1"}; !slices.Equal(who, want) || page.People != 4 {
		t.Errorf("the page: %v, want %v", who, want)
	}

	watchState(t, conn, 1, "movie", 1, 1, 0, true, time.Date(2025, 3, 1, 20, 4, 0, 0, time.UTC))
	cfg := noMin()
	cfg.RetentionDays = 90
	tr.SetConfig(cfg)
	if _, err := tr.Trim(t.Context()); err != nil {
		t.Fatal(err)
	}
	// From when the history knows is said of one nobody watched too.
	page, err = tr.Title(t.Context(), "movie", 3)
	if err != nil || page.EverWatched || page.KnownFrom != "2026-07-31" || page.KeptFrom != "2026-07-31" {
		t.Errorf("one nobody watched: %s (%v)", jsonText(page), err)
	}
	page, err = tr.Title(t.Context(), "movie", 1)
	if err != nil || page.Viewings != 0 || len(page.Watchers) != 1 || page.Watchers[0].User.Name != "ann" || !page.Watchers[0].Finished || page.Watchers[0].LastAt == nil || page.KnownFrom != "2026-07-31" {
		t.Errorf("once its viewings are trimmed: %s (%v)", jsonText(page), err)
	}
}
