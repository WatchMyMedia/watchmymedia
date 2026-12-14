package plexsync

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/plex/plextest"
	"watchmymedia/server/internal/watchstate"
)

const (
	sharedToken = "synthetic-server-702"
	homeToken   = "synthetic-server-706"
	signalShow  = `{"ratingKey":"301","type":"show","title":"Signal Keepers","showOrdering":"tmdbAiring","Guid":[{"id":"tmdb://820001"}]}`
)

// sending is a connection with sending on for three people: the admin as
// Plex's owner (701), the viewer as the shared account 702 and a third as
// the Home profile 706, with the movies library linked to section 1 and TV
// to section 2. The service's clock runs ahead of the real one by ahead,
// so rows queued now are due once it is past two minutes.
type sending struct {
	*env
	c     PlexConnection
	third int64
	file  int64
	ahead atomic.Int64
}

// plexMovies is section 1 as each person sees it: Beacon and Copper never
// viewed, Dunes viewed once, and Harbor with no view count at all, as Plex
// leaves it out for an item nobody has viewed.
func plexMovies() []string {
	return []string{
		plextest.MovieJSON("101", "Beacon", "810001", "tt0810001", 0),
		plextest.MovieJSON("103", "Copper", "810003", "", 0),
		plextest.MovieJSON("104", "Dunes", "810004", "tt0810004", 1),
		`{"ratingKey":"105","type":"movie","title":"Harbor","Guid":[{"id":"tmdb://810005"}]}`,
	}
}

func plexEpisodes() []string {
	return []string{plextest.EpisodeJSON("201", "Pilot", "301", 1, 1, 0), plextest.EpisodeJSON("202", "Second", "301", 1, 2, 0)}
}

func sendSetup(t *testing.T) *sending {
	t.Helper()
	e := newEnv(t)
	ctx := t.Context()
	third, err := e.q.CreateUser(ctx, db.CreateUserParams{Name: "Fictional Third", PasswordHash: "x"})
	if err != nil {
		t.Fatal(err)
	}
	for _, token := range []string{"owner", sharedToken, homeToken} {
		e.f.SetItems(token, "1", plexMovies()...)
		e.f.SetItems(token, "2", plexEpisodes()...)
	}
	e.f.Set(func(f *plextest.Fake) { f.Shows["301"] = signalShow })
	c := e.connect()
	c = e.link(c, []PlexUserLink{{PlexUserID: 701, UserID: e.admin}, {PlexUserID: 702, UserID: e.viewer}, {PlexUserID: 706, UserID: third.ID}},
		[]PlexLibraryLink{{SectionID: 1, LibraryID: e.movies}, {SectionID: 2, LibraryID: e.tv}})
	now := db.FormatTime(time.Now())
	mf, err := e.q.UpsertMediaFile(ctx, db.UpsertMediaFileParams{LibraryID: e.movies, Path: "/movies/a.mkv", Size: 1, Mtime: now, AddedAt: now, Parsed: "{}", LastSeenAt: now, SeenInScan: 1})
	if err != nil {
		t.Fatal(err)
	}
	s := &sending{env: e, c: c, third: third.ID, file: mf.ID}
	e.svc.sendSpacing = time.Millisecond
	e.svc.now = func() time.Time { return time.Now().Add(time.Duration(s.ahead.Load())) }
	s.set(true, s.admin, s.viewer, s.third)
	return s
}

// set turns the admin's switch on or off for people.
func (s *sending) set(on bool, users ...int64) PlexSending {
	s.t.Helper()
	got, err := s.trySet(on, users...)
	if err != nil {
		s.t.Fatal(err)
	}
	return got
}

func (s *sending) trySet(on bool, users ...int64) (PlexSending, error) {
	s.t.Helper()
	cur, err := s.svc.Sending(s.t.Context(), s.c.ID)
	if err != nil {
		s.t.Fatal(err)
	}
	var people []PlexSendingSwitch
	for _, u := range users {
		people = append(people, PlexSendingSwitch{UserID: u, Enabled: on})
	}
	return s.svc.SetSending(s.t.Context(), s.c.ID, s.who, PlexSendingUpdate{Generation: cur.Generation, People: people})
}

// sendAt runs the send worker once with the service's clock d ahead.
func (s *sending) sendAt(d time.Duration) {
	s.t.Helper()
	s.ahead.Store(int64(d))
	if err := s.svc.sendDue(s.t.Context()); err != nil {
		s.t.Fatal(err)
	}
}

func (s *sending) mark(user int64, itemType string, id int64) {
	s.t.Helper()
	if err := s.watch.MarkWatched(s.t.Context(), user, itemType, id); err != nil {
		s.t.Fatal(err)
	}
}

// play reports a play of the items reaching the end.
func (s *sending) play(user int64, itemType string, ids ...int64) {
	s.t.Helper()
	if _, err := s.watch.Report(s.t.Context(), watchstate.Progress{UserID: user, ItemType: itemType, ItemIDs: ids, FileID: s.file, DurationMs: 1, Completed: true}); err != nil {
		s.t.Fatal(err)
	}
}

// sendRow is a row as the tests compare them.
type sendRow struct {
	itemID  int64
	status  string
	outcome string
	keys    string
}

func (s *sending) rows(user int64) []sendRow {
	s.t.Helper()
	rows, err := s.conn.QueryContext(s.t.Context(), `SELECT item_id, status, outcome, plex_keys FROM plex_send_queue WHERE user_id = ? ORDER BY item_type, item_id, id`, user)
	if err != nil {
		s.t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var out []sendRow
	for rows.Next() {
		var r sendRow
		if err := rows.Scan(&r.itemID, &r.status, &r.outcome, &r.keys); err != nil {
			s.t.Fatal(err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		s.t.Fatal(err)
	}
	return out
}

func (s *sending) wantRows(user int64, want ...sendRow) {
	s.t.Helper()
	if got := s.rows(user); !slices.Equal(got, want) {
		s.t.Fatalf("user %d rows %+v, want %+v", user, got, want)
	}
}

// marks is every mark Plex was sent, each checked to be the one write:
// PUT with only the item's key and the library's identifier.
func (s *sending) marks() []plextest.Scrobble {
	s.t.Helper()
	got := s.f.Marks()
	for _, m := range got {
		if m.Method != http.MethodPut || len(m.Query) != 2 || len(m.Query["key"]) != 1 || m.Query["key"][0] != m.Key ||
			!slices.Equal(m.Query["identifier"], []string{"com.plexapp.plugins.library"}) {
			s.t.Fatalf("mark sent as %+v", m)
		}
	}
	return got
}

// markedBy sorts the marks by whose credential sent them; the owner's two
// credentials count as one.
func (s *sending) markedBy() map[string][]string {
	s.t.Helper()
	out := map[string][]string{}
	for _, m := range s.marks() {
		who := m.Token
		if who == plextest.OwnerDeviceToken || who == plextest.OwnerResourceToken {
			who = "owner"
		}
		out[who] = append(out[who], m.Key)
	}
	return out
}

// attemptViews is the view counts kept on the user's one row.
func (s *sending) attemptViews(user int64) string {
	s.t.Helper()
	var v string
	if err := s.conn.QueryRowContext(s.t.Context(), `SELECT attempt_views FROM plex_send_queue WHERE user_id = ?`, user).Scan(&v); err != nil {
		s.t.Fatal(err)
	}
	return v
}

func (s *sending) person(user int64) PlexSendingPerson {
	s.t.Helper()
	got, err := s.svc.Sending(s.t.Context(), s.c.ID)
	if err != nil {
		s.t.Fatal(err)
	}
	for _, p := range got.People {
		if p.UserID == user {
			return p
		}
	}
	s.t.Fatalf("user %d isn't in %+v", user, got.People)
	return PlexSendingPerson{}
}

func ownerViews(f *plextest.Fake, key string) int64 { return f.Views(plextest.OwnerDeviceToken, key) }

// Each person's marks go to Plex with their own credential, two minutes
// after they were made, and nobody else's do; a later import finds them
// watched on both sides.
func TestSendingMarksEachPersonAsThemselves(t *testing.T) {
	s := sendSetup(t)
	s.mark(s.admin, watchstate.Movie, s.ids["beacon"])
	s.play(s.viewer, watchstate.Movie, s.ids["copper"])
	s.mark(s.third, watchstate.Episode, s.ids["s1e1"])
	s.sendAt(time.Minute)
	if got := s.f.Marks(); len(got) != 0 {
		t.Fatalf("sent before two minutes: %+v", got)
	}
	s.sendAt(3 * time.Minute)
	want := map[string][]string{"owner": {"101"}, sharedToken: {"103"}, homeToken: {"201"}}
	if got := s.markedBy(); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("marked %v, want %v", got, want)
	}
	for _, v := range []struct {
		token, key string
		want       int64
	}{{plextest.OwnerDeviceToken, "101", 1}, {sharedToken, "103", 1}, {homeToken, "201", 1}, {sharedToken, "101", 0}, {homeToken, "103", 0}, {plextest.OwnerDeviceToken, "201", 0}} {
		if got := s.f.Views(v.token, v.key); got != v.want {
			t.Fatalf("%s %s views %d, want %d", v.token, v.key, got, v.want)
		}
	}
	s.wantRows(s.admin, sendRow{s.ids["beacon"], "done", OutcomeSent, "1:101"})
	s.wantRows(s.viewer, sendRow{s.ids["copper"], "done", OutcomeSent, "1:103"})
	s.wantRows(s.third, sendRow{s.ids["s1e1"], "done", OutcomeSent, "2:201"})
	for _, u := range []int64{s.admin, s.viewer, s.third} {
		p := s.person(u)
		if p.Status != "ready" || !p.Sending || p.Waiting != 0 || p.LastWeek.Sent != 1 || p.Total.Sent != 1 || len(p.Examples) != 1 || p.Examples[0].Outcome != OutcomeSent || p.Examples[0].Title+p.Examples[0].Show == "" {
			t.Fatalf("person %+v", p)
		}
	}
	mine, err := s.svc.MySending(t.Context(), s.viewer)
	if err != nil {
		t.Fatal(err)
	}
	if !mine.Available || !mine.On || !mine.Sending || mine.LastWeek.Sent != 1 || len(mine.Recent) != 1 || mine.Recent[0].Kind != watchstate.SendPlay {
		t.Fatalf("mine %+v", mine)
	}
	// Nothing goes twice.
	s.sendAt(time.Hour)
	if got := len(s.marks()); got != 3 {
		t.Fatalf("%d marks after another pass", got)
	}
	// An import now finds what was sent watched on both sides.
	p, err := s.svc.StartPreviewFor(t.Context(), s.c.ID, s.who)
	if err != nil {
		t.Fatal(err)
	}
	p = s.waitPreview(s.c, p.ID)
	for _, u := range p.Users {
		if u.Counts.AlreadyWatched != 1 {
			t.Fatalf("preview for %d: %+v", u.UserID, u.Counts)
		}
	}
}

// A Home profile that has a PIN now can't be marked as itself: its marks
// wait, no PIN is sent, and it can't be turned on again.
func TestAHomeProfileWithAPINWaits(t *testing.T) {
	s := sendSetup(t)
	s.f.Set(func(f *plextest.Fake) {
		f.HomeXML = strings.Replace(f.HomeXML, `<User id="706" title="Fictional Kid" username="" email="" restricted="1"/>`,
			`<User id="706" title="Fictional Kid" username="" email="" protected="1" restricted="1"/>`, 1)
	})
	s.mark(s.third, watchstate.Movie, s.ids["beacon"])
	s.mark(s.admin, watchstate.Movie, s.ids["copper"])
	s.sendAt(3 * time.Minute)
	if got, want := s.markedBy(), map[string][]string{"owner": {"103"}}; fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("marked %v", got)
	}
	s.wantRows(s.third, sendRow{s.ids["beacon"], "waiting", holdPIN, ""})
	if p := s.person(s.third); p.Status != "needs_pin" || p.Waiting != 1 {
		t.Fatalf("person %+v", p)
	}
	if pins := s.f.Pins(); len(pins) != 0 {
		t.Fatalf("PIN sent: %v", pins)
	}
	s.set(false, s.third)
	if _, err := s.trySet(true, s.third); err == nil {
		t.Fatal("a profile with a PIN was turned on")
	} else {
		wantCode(t, err, Invalid, "plex_user_not_ready")
	}
}

// startedJSON is an item started in Plex and not finished, as Plex gives
// it: a last viewed time and a position, and no view count.
func startedJSON(key, title, tmdb string, at int64) string {
	return fmt.Sprintf(`{"ratingKey":%q,"type":"movie","title":%q,"Guid":[{"id":"tmdb://%s"}],"viewOffset":60000,"lastViewedAt":%d}`, key, title, tmdb, at)
}

// A mark goes only when Plex shows the item watched, with a view count
// above 0; a play goes whatever Plex shows, since it is a viewing. An item
// only started in Plex is not watched there.
func TestAMarkSkipsWhatPlexShowsWatchedAndAPlayDoesNot(t *testing.T) {
	s := sendSetup(t)
	s.f.SetItems(homeToken, "1", startedJSON("103", "Copper", "810003", 1700000000))
	s.mark(s.admin, watchstate.Movie, s.ids["dunes"])
	s.mark(s.admin, watchstate.Movie, s.ids["harbor"])
	s.play(s.viewer, watchstate.Movie, s.ids["dunes"])
	s.mark(s.third, watchstate.Movie, s.ids["copper"])
	s.sendAt(3 * time.Minute)
	s.wantRows(s.admin, sendRow{s.ids["dunes"], "done", OutcomeAlreadyWatched, ""}, sendRow{s.ids["harbor"], "done", OutcomeSent, "1:105"})
	s.wantRows(s.viewer, sendRow{s.ids["dunes"], "done", OutcomeSent, "1:104"})
	s.wantRows(s.third, sendRow{s.ids["copper"], "done", OutcomeSent, "1:103"})
	if got, want := s.markedBy(), map[string][]string{"owner": {"105"}, sharedToken: {"104"}, homeToken: {"103"}}; fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("marked %v", got)
	}
}

// A mark whose reply was lost had reached Plex: the next try finds the
// view and doesn't add another.
func TestALostReplyIsNotSentAgain(t *testing.T) {
	s := sendSetup(t)
	s.f.Set(func(f *plextest.Fake) { f.ScrobbleLost = true })
	s.mark(s.admin, watchstate.Movie, s.ids["beacon"])
	s.sendAt(3 * time.Minute)
	s.wantRows(s.admin, sendRow{s.ids["beacon"], "waiting", holdReach, ""})
	if got := s.attemptViews(s.admin); got != "1:101=0" {
		t.Fatalf("kept %q before the try", got)
	}
	s.f.Set(func(f *plextest.Fake) { f.ScrobbleLost = false })
	s.sendAt(10 * time.Minute)
	s.wantRows(s.admin, sendRow{s.ids["beacon"], "done", OutcomeSent, "1:101"})
	if got := ownerViews(s.f, "101"); got != 1 || len(s.marks()) != 1 {
		t.Fatalf("views %d after %d marks", got, len(s.marks()))
	}
}

// A server stopped while a mark was on its way to Plex finds the view when
// it starts again, or when the lease runs out, and sends nothing more.
func TestAServerStoppedMidSendDoesNotSendTwice(t *testing.T) {
	for _, restart := range []bool{true, false} {
		t.Run(fmt.Sprintf("restart=%t", restart), func(t *testing.T) {
			s := sendSetup(t)
			ctx, cancel := context.WithCancel(t.Context())
			s.f.Set(func(f *plextest.Fake) { f.OnScrobble = func(string, string) { cancel() } })
			s.mark(s.admin, watchstate.Movie, s.ids["beacon"])
			s.ahead.Store(int64(3 * time.Minute))
			if err := s.svc.sendDue(ctx); err == nil {
				t.Fatal("a stopped send finished")
			}
			s.f.Set(func(f *plextest.Fake) { f.OnScrobble = nil })
			s.wantRows(s.admin, sendRow{s.ids["beacon"], "sending", "", ""})
			if restart {
				svc := s.open()
				svc.sendSpacing, svc.now = time.Millisecond, s.svc.now
				s.svc = svc
				if err := s.q.ReleasePlexSendLeases(t.Context()); err != nil {
					t.Fatal(err)
				}
				s.sendAt(4 * time.Minute)
			} else {
				// Still leased: nothing goes until the lease runs out.
				s.sendAt(4 * time.Minute)
				s.wantRows(s.admin, sendRow{s.ids["beacon"], "sending", "", ""})
				s.sendAt(3*time.Minute + sendLease + time.Second)
			}
			s.wantRows(s.admin, sendRow{s.ids["beacon"], "done", OutcomeSent, "1:101"})
			if got := ownerViews(s.f, "101"); got != 1 || len(s.marks()) != 1 {
				t.Fatalf("views %d after %d marks", got, len(s.marks()))
			}
		})
	}
}

// A play started in Plex after a try that never arrived moves the item's
// last viewed time past the try but adds no view: the mark is sent.
func TestAPlayStartedInPlexIsNotTakenForAMark(t *testing.T) {
	s := sendSetup(t)
	ctx, cancel := context.WithCancel(t.Context())
	s.f.Set(func(f *plextest.Fake) {
		f.ScrobbleStatus = http.StatusServiceUnavailable
		f.OnScrobble = func(string, string) { cancel() }
	})
	s.mark(s.admin, watchstate.Movie, s.ids["beacon"])
	s.ahead.Store(int64(3 * time.Minute))
	if err := s.svc.sendDue(ctx); err == nil {
		t.Fatal("a stopped send finished")
	}
	s.wantRows(s.admin, sendRow{s.ids["beacon"], "sending", "", ""})
	movies := plexMovies()
	movies[0] = startedJSON("101", "Beacon", "810001", time.Now().Add(4*time.Minute).Unix())
	s.f.SetItems("owner", "1", movies...)
	s.f.Set(func(f *plextest.Fake) { f.ScrobbleStatus, f.OnScrobble = 0, nil })
	if err := s.q.ReleasePlexSendLeases(t.Context()); err != nil {
		t.Fatal(err)
	}
	s.sendAt(5 * time.Minute)
	s.wantRows(s.admin, sendRow{s.ids["beacon"], "done", OutcomeSent, "1:101"})
	if got := ownerViews(s.f, "101"); got != 1 || len(s.marks()) != 2 {
		t.Fatalf("views %d after %d marks", got, len(s.marks()))
	}
}

// Nothing goes against what people want: an unwatch within two minutes,
// either switch turned off, unlinking, deleting the account and
// disconnecting each stop what waits.
func TestNothingIsSentAgainstWishes(t *testing.T) {
	cases := []struct {
		name string
		do   func(s *sending)
		// dropped: the row is kept and counted as dropped; otherwise it
		// is gone.
		dropped bool
	}{
		{"unwatched within two minutes", func(s *sending) {
			if err := s.watch.MarkUnwatched(s.t.Context(), s.viewer, watchstate.Movie, s.ids["beacon"]); err != nil {
				s.t.Fatal(err)
			}
		}, false},
		{"the admin turns it off", func(s *sending) { s.set(false, s.viewer) }, true},
		{"the person turns it off", func(s *sending) {
			got, err := s.svc.SetMySending(s.t.Context(), s.viewer, MyPlexSendingUpdate{On: false})
			if err != nil {
				s.t.Fatal(err)
			}
			if !got.Available || got.On || got.Sending {
				s.t.Fatalf("mine %+v", got)
			}
		}, true},
		{"unlinked", func(s *sending) {
			s.c = s.link(s.c, []PlexUserLink{{PlexUserID: 701, UserID: s.admin}}, []PlexLibraryLink{{SectionID: 1, LibraryID: s.movies}, {SectionID: 2, LibraryID: s.tv}})
		}, true},
		{"switched off as it is sent", func(s *sending) {
			if _, err := s.conn.ExecContext(s.t.Context(), `UPDATE plex_user_links SET send_watched = 0 WHERE user_id = ?`, s.viewer); err != nil {
				s.t.Fatal(err)
			}
		}, true},
		{"the account deleted", func(s *sending) {
			if err := s.q.DeleteUser(s.t.Context(), s.viewer); err != nil {
				s.t.Fatal(err)
			}
		}, false},
		{"disconnected", func(s *sending) {
			if err := s.svc.Disconnect(s.t.Context(), s.c.ID); err != nil {
				s.t.Fatal(err)
			}
		}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := sendSetup(t)
			s.mark(s.viewer, watchstate.Movie, s.ids["beacon"])
			tc.do(s)
			s.sendAt(3 * time.Minute)
			if got := s.marks(); len(got) != 0 {
				t.Fatalf("sent %+v", got)
			}
			if !tc.dropped {
				s.wantRows(s.viewer)
				return
			}
			s.wantRows(s.viewer, sendRow{s.ids["beacon"], "done", OutcomeDropped, ""})
			var n int64
			if err := s.conn.QueryRowContext(t.Context(), `SELECT dropped FROM plex_send_counts WHERE user_id = ?`, s.viewer).Scan(&n); err != nil || n != 1 {
				t.Fatalf("dropped %d, %v", n, err)
			}
		})
	}
	// Turned off, a person's marks don't queue at all.
	s := sendSetup(t)
	if _, err := s.svc.SetMySending(t.Context(), s.viewer, MyPlexSendingUpdate{On: false}); err != nil {
		t.Fatal(err)
	}
	s.mark(s.viewer, watchstate.Movie, s.ids["copper"])
	s.wantRows(s.viewer)
}

// Plex down for a day holds every mark, and they go once it is back.
func TestPlexDownForADayThenBack(t *testing.T) {
	s := sendSetup(t)
	s.mark(s.admin, watchstate.Movie, s.ids["beacon"])
	s.mark(s.viewer, watchstate.Movie, s.ids["copper"])
	s.f.Set(func(f *plextest.Fake) { f.Down = http.StatusServiceUnavailable })
	for _, d := range []time.Duration{3 * time.Minute, time.Hour, 6 * time.Hour, 24 * time.Hour} {
		s.sendAt(d)
	}
	s.wantRows(s.admin, sendRow{s.ids["beacon"], "waiting", holdReach, ""})
	if p := s.person(s.admin); p.Status != "retrying" || p.Waiting != 1 {
		t.Fatalf("person %+v", p)
	}
	if got, err := s.svc.MySending(t.Context(), s.admin); err != nil || got.Status != "retrying" {
		t.Fatalf("mine %+v, %v", got, err)
	}
	s.f.Set(func(f *plextest.Fake) { f.Down = 0 })
	s.sendAt(31 * time.Hour)
	s.wantRows(s.admin, sendRow{s.ids["beacon"], "done", OutcomeSent, "1:101"})
	s.wantRows(s.viewer, sendRow{s.ids["copper"], "done", OutcomeSent, "1:103"})
	if ownerViews(s.f, "101") != 1 || s.f.Views(sharedToken, "103") != 1 {
		t.Fatal("not sent once each")
	}
}

// Down for seven days, marks count as Couldn't send; Send again sends
// them once.
func TestPlexDownForAWeekThenSendAgain(t *testing.T) {
	s := sendSetup(t)
	s.mark(s.admin, watchstate.Movie, s.ids["beacon"])
	s.mark(s.admin, watchstate.Movie, s.ids["copper"])
	s.f.Set(func(f *plextest.Fake) { f.Down = http.StatusServiceUnavailable })
	s.sendAt(3 * time.Minute)
	week := 8 * 24 * time.Hour
	s.sendAt(week)
	s.wantRows(s.admin, sendRow{s.ids["beacon"], "done", OutcomeCouldntSend, ""}, sendRow{s.ids["copper"], "done", OutcomeCouldntSend, ""})
	if p := s.person(s.admin); p.Retryable != 2 || p.LastWeek.CouldntSend != 2 || p.Total.CouldntSend != 2 || p.Waiting != 0 {
		t.Fatalf("person %+v", p)
	}
	s.f.Set(func(f *plextest.Fake) { f.Down = 0 })
	got, err := s.svc.RetrySending(t.Context(), s.c.ID, PlexSendRetry{UserIDs: []int64{s.admin}})
	if err != nil || got.Queued != 2 {
		t.Fatalf("send again %+v, %v", got, err)
	}
	if p := s.person(s.admin); p.Retryable != 0 || p.Total.CouldntSend != 0 || p.Waiting != 2 {
		t.Fatalf("person %+v", p)
	}
	s.sendAt(week + time.Minute)
	s.wantRows(s.admin, sendRow{s.ids["beacon"], "done", OutcomeSent, "1:101"}, sendRow{s.ids["copper"], "done", OutcomeSent, "1:103"})
	if ownerViews(s.f, "101") != 1 || ownerViews(s.f, "103") != 1 {
		t.Fatal("not sent once each")
	}
	if got, err := s.svc.RetrySending(t.Context(), s.c.ID, PlexSendRetry{}); err != nil || got.Queued != 0 {
		t.Fatalf("send again twice %+v, %v", got, err)
	}
}

// Plex asking for time is given it.
func TestPlexAskingToWaitIsHonoured(t *testing.T) {
	s := sendSetup(t)
	s.f.Set(func(f *plextest.Fake) { f.ScrobbleStatus, f.ScrobbleRetryAfter = http.StatusTooManyRequests, "7200" })
	s.mark(s.admin, watchstate.Movie, s.ids["beacon"])
	s.sendAt(3 * time.Minute)
	var due string
	if err := s.conn.QueryRowContext(t.Context(), `SELECT due_at FROM plex_send_queue WHERE user_id = ?`, s.admin).Scan(&due); err != nil {
		t.Fatal(err)
	}
	if at := db.ParseTime(due); at.Before(time.Now().Add(3*time.Minute + 2*time.Hour - time.Minute)) {
		t.Fatalf("due at %s, sooner than Plex asked", due)
	}
	s.f.Set(func(f *plextest.Fake) { f.ScrobbleStatus = 0 })
	s.sendAt(time.Hour)
	s.wantRows(s.admin, sendRow{s.ids["beacon"], "waiting", holdReach, ""})
	s.sendAt(3 * time.Hour)
	s.wantRows(s.admin, sendRow{s.ids["beacon"], "done", OutcomeSent, "1:101"})
}

// Which Plex item a mark goes to: only one the import would trust.
func TestSendingFindsTheRightPlexItem(t *testing.T) {
	t.Run("only an edition", func(t *testing.T) {
		s := sendSetup(t)
		s.f.SetItems("owner", "1", `{"ratingKey":"111","type":"movie","title":"Beacon","editionTitle":"Fictional Cut","Guid":[{"id":"tmdb://810001"}],"viewCount":0}`)
		s.mark(s.admin, watchstate.Movie, s.ids["beacon"])
		s.sendAt(3 * time.Minute)
		s.wantRows(s.admin, sendRow{s.ids["beacon"], "done", OutcomeNeedsCloserMatch, ""})
	})
	t.Run("another episode order", func(t *testing.T) {
		s := sendSetup(t)
		s.f.Set(func(f *plextest.Fake) { f.Shows["301"] = strings.Replace(signalShow, "tmdbAiring", "dvd", 1) })
		s.mark(s.admin, watchstate.Episode, s.ids["s1e1"])
		s.sendAt(3 * time.Minute)
		s.wantRows(s.admin, sendRow{s.ids["s1e1"], "done", OutcomeNeedsCloserMatch, ""})
	})
	t.Run("a special", func(t *testing.T) {
		s := sendSetup(t)
		s.f.SetItems("owner", "2", append(plexEpisodes(), plextest.EpisodeJSON("203", "Special", "301", 0, 1, 0))...)
		s.mark(s.admin, watchstate.Episode, s.ids["s0e1"])
		s.sendAt(3 * time.Minute)
		s.wantRows(s.admin, sendRow{s.ids["s0e1"], "done", OutcomeNeedsCloserMatch, ""})
	})
	t.Run("a file of two episodes", func(t *testing.T) {
		s := sendSetup(t)
		s.play(s.admin, watchstate.Episode, s.ids["s1e1"], s.ids["s1e2"])
		s.sendAt(3 * time.Minute)
		s.wantRows(s.admin, sendRow{s.ids["s1e1"], "done", OutcomeSent, "2:201"}, sendRow{s.ids["s1e2"], "done", OutcomeSent, "2:202"})
	})
	t.Run("rematched before it went", func(t *testing.T) {
		s := sendSetup(t)
		s.mark(s.admin, watchstate.Movie, s.ids["beacon"])
		if err := s.watch.Move(t.Context(), watchstate.Movie, []watchstate.Move{{From: s.ids["beacon"], To: s.ids["harbor"]}}); err != nil {
			t.Fatal(err)
		}
		s.sendAt(3 * time.Minute)
		s.wantRows(s.admin, sendRow{s.ids["beacon"], "done", OutcomeDropped, ""})
		if got := s.marks(); len(got) != 0 {
			t.Fatalf("sent %+v", got)
		}
	})
	t.Run("in a library the person can't see", func(t *testing.T) {
		s := sendSetup(t)
		s.f.Set(func(f *plextest.Fake) { f.Visible = map[string][]string{sharedToken: {"1"}} })
		s.mark(s.viewer, watchstate.Episode, s.ids["s1e1"])
		s.sendAt(3 * time.Minute)
		s.wantRows(s.viewer, sendRow{s.ids["s1e1"], "done", OutcomeNoAccess, ""})
	})
	t.Run("in two linked libraries", func(t *testing.T) {
		s := sendSetup(t)
		s.f.Set(func(f *plextest.Fake) {
			f.Sections = strings.Replace(f.Sections, `"size":3,"Directory":[`, `"size":4,"Directory":[{"key":"4","uuid":"fictional-movies-two","title":"Fictional Movies Two","type":"movie"},`, 1)
		})
		s.f.SetItems("owner", "4", plextest.MovieJSON("401", "Beacon", "810001", "tt0810001", 0))
		s.c = s.link(s.c, []PlexUserLink{{PlexUserID: 701, UserID: s.admin}}, []PlexLibraryLink{{SectionID: 1, LibraryID: s.movies}, {SectionID: 4, LibraryID: s.movies}})
		s.set(true, s.admin)
		s.mark(s.admin, watchstate.Movie, s.ids["beacon"])
		s.sendAt(3 * time.Minute)
		s.wantRows(s.admin, sendRow{s.ids["beacon"], "done", OutcomeSent, "1:101,4:401"})
		if ownerViews(s.f, "101") != 1 || ownerViews(s.f, "401") != 1 {
			t.Fatal("not marked in both")
		}
	})
	t.Run("gone from Plex", func(t *testing.T) {
		s := sendSetup(t)
		s.mark(s.admin, watchstate.Movie, s.ids["copper"])
		s.sendAt(3 * time.Minute) // reads the index
		// Beacon and Dunes were added to Plex again, under other keys.
		movies := plexMovies()
		movies[0] = plextest.MovieJSON("121", "Beacon", "810001", "tt0810001", 0)
		movies[2] = plextest.MovieJSON("124", "Dunes", "810004", "tt0810004", 1)
		s.f.SetItems("owner", "1", movies...)
		s.mark(s.admin, watchstate.Movie, s.ids["beacon"])
		s.mark(s.admin, watchstate.Movie, s.ids["dunes"])
		// Read a minute ago: both wait for the library to be read again.
		s.sendAt(4 * time.Minute)
		s.wantRows(s.admin, sendRow{s.ids["beacon"], "waiting", holdIndex, ""}, sendRow{s.ids["copper"], "done", OutcomeSent, "1:103"},
			sendRow{s.ids["dunes"], "waiting", holdIndex, ""})
		s.sendAt(15 * time.Minute)
		s.wantRows(s.admin, sendRow{s.ids["beacon"], "done", OutcomeSent, "1:121"}, sendRow{s.ids["copper"], "done", OutcomeSent, "1:103"},
			sendRow{s.ids["dunes"], "done", OutcomeAlreadyWatched, ""})
		// Harbor, in that read, is removed from Plex: read again, it is
		// not on Plex.
		s.f.SetItems("owner", "1", movies[:3]...)
		s.mark(s.admin, watchstate.Movie, s.ids["harbor"])
		s.sendAt(30 * time.Minute)
		if got := s.rows(s.admin); got[3] != (sendRow{s.ids["harbor"], "done", OutcomeNotOnPlex, ""}) {
			t.Fatalf("rows %+v", got)
		}
		if ownerViews(s.f, "101") != 0 || ownerViews(s.f, "121") != 1 {
			t.Fatal("marked the old key")
		}
	})
}

// The check of marks made before sending was turned on counts them as an
// import would, and sends once what the admin chose to.
func TestCheckingEarlierMarks(t *testing.T) {
	s := sendSetup(t)
	ctx := t.Context()
	s.set(false, s.admin)
	// Copper is only started in Plex: not watched there.
	movies := plexMovies()
	movies[1] = startedJSON("103", "Copper", "810003", 1700000000)
	s.f.SetItems("owner", "1", movies...)
	for _, name := range []string{"beacon", "copper", "dunes"} {
		s.mark(s.admin, watchstate.Movie, s.ids[name])
	}
	harbor, err := targetFor(ctx, s.q, watchstate.Movie, s.ids["harbor"])
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.watch.Import(ctx, s.admin, 7, []watchstate.Target{harbor}); err != nil {
		t.Fatal(err)
	}
	s.set(true, s.admin)
	s.wantRows(s.admin)
	check, err := s.svc.StartSendCheck(ctx, s.c.ID, s.who, PlexSendCheckStart{UserIDs: []int64{s.admin}})
	if err != nil {
		t.Fatal(err)
	}
	s.svc.mu.Lock()
	done := s.svc.sendChecks[s.c.ID].done
	s.svc.mu.Unlock()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("check did not finish")
	}
	check, err = s.svc.GetSendCheck(ctx, s.c.ID, check.ID)
	if err != nil {
		t.Fatal(err)
	}
	if check.Status != "complete" || len(check.People) != 1 {
		t.Fatalf("check %+v", check)
	}
	want := PlexSendCheckCounts{WillSend: 2, AlreadyWatched: 1, FromPlex: 1}
	if got := check.People[0].Counts; got != want {
		t.Fatalf("counts %+v, want %+v", got, want)
	}
	if _, err := s.svc.SendChecked(ctx, s.c.ID, Requester{UserID: s.admin, Session: "another-session"}, check.ID); err == nil {
		t.Fatal("another session sent the check")
	}
	got, err := s.svc.SendChecked(ctx, s.c.ID, s.who, check.ID)
	if err != nil || got.Queued != 2 {
		t.Fatalf("send %+v, %v", got, err)
	}
	if _, err := s.svc.SendChecked(ctx, s.c.ID, s.who, check.ID); err == nil {
		t.Fatal("a check was sent twice")
	}
	// Due at once, without the two minutes.
	s.sendAt(0)
	s.wantRows(s.admin, sendRow{s.ids["beacon"], "done", OutcomeSent, "1:101"}, sendRow{s.ids["copper"], "done", OutcomeSent, "1:103"})
	if got := s.markedBy(); fmt.Sprint(got) != fmt.Sprint(map[string][]string{"owner": {"101", "103"}}) {
		t.Fatalf("marked %v", got)
	}
}

// A show of 500 episodes marked watched at once queues in the mark's one
// transaction, and the worker holds no write lock while it talks to Plex.
func TestALongShowQueuesOnceAndSendsWithoutHoldingTheDatabase(t *testing.T) {
	s := sendSetup(t)
	ctx := t.Context()
	sh, err := s.q.UpsertShow(ctx, db.UpsertShowParams{LibraryID: s.tv, TmdbID: 820002, Title: "Long Signal", Genres: "[]", Credits: "[]"})
	if err != nil {
		t.Fatal(err)
	}
	se, err := s.q.UpsertSeason(ctx, db.UpsertSeasonParams{ShowID: sh.ID, Number: 1})
	if err != nil {
		t.Fatal(err)
	}
	var items []string
	for n := range 500 {
		if _, err := s.q.UpsertEpisode(ctx, db.UpsertEpisodeParams{SeasonID: se.ID, ShowID: sh.ID, Number: int64(n + 1), AirDate: new("2024-01-01")}); err != nil {
			t.Fatal(err)
		}
		items = append(items, plextest.EpisodeJSON(fmt.Sprint(5001+n), "Part", "302", 1, n+1, 0))
	}
	s.f.SetItems("owner", "2", items...)
	s.f.Set(func(f *plextest.Fake) {
		f.Shows["302"] = `{"ratingKey":"302","type":"show","title":"Long Signal","showOrdering":"tmdbAiring","Guid":[{"id":"tmdb://820002"}]}`
	})
	if err := s.watch.MarkShow(ctx, s.admin, sh.ID, true); err != nil {
		t.Fatal(err)
	}
	var rows, revisions int64
	if err := s.conn.QueryRowContext(ctx, `SELECT COUNT(*), COUNT(DISTINCT revision) FROM plex_send_queue WHERE user_id = ? AND status = 'waiting'`, s.admin).Scan(&rows, &revisions); err != nil {
		t.Fatal(err)
	}
	if rows != 500 || revisions != 1 {
		t.Fatalf("%d rows in %d changes", rows, revisions)
	}
	// Each mark Plex receives writes to the database while the worker
	// waits for the reply.
	var mu sync.Mutex
	var writeErrs []error
	s.f.Set(func(f *plextest.Fake) {
		f.OnScrobble = func(string, string) {
			wctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			err := s.q.Transaction(wctx, func(q *db.Queries) error {
				return q.SetPlexSendPreference(wctx, db.SetPlexSendPreferenceParams{UserID: s.viewer, Off: 0})
			})
			mu.Lock()
			if err != nil {
				writeErrs = append(writeErrs, err)
			}
			mu.Unlock()
		}
	})
	s.sendAt(3 * time.Minute)
	if len(writeErrs) != 0 {
		t.Fatalf("writes blocked while sending: %v", writeErrs[0])
	}
	if got := len(s.marks()); got != 500 {
		t.Fatalf("%d marks", got)
	}
	var sent int64
	if err := s.conn.QueryRowContext(ctx, `SELECT sent FROM plex_send_counts WHERE user_id = ?`, s.admin).Scan(&sent); err != nil || sent != 500 {
		t.Fatalf("sent %d, %v", sent, err)
	}
}

// The worker's requests to Plex go one at a time, spaced so there are at
// most five a second. The marks are timed as they leave the worker, which
// is what the spacing holds, rather than when the fake answers them.
func TestSendingIsPaced(t *testing.T) {
	if sendSpacing != 200*time.Millisecond {
		t.Fatalf("spacing %s: more than five requests a second", sendSpacing)
	}
	s := sendSetup(t)
	s.svc.sendSpacing = 40 * time.Millisecond
	sent := timeRequests(t, s.svc)
	for _, name := range []string{"beacon", "copper", "harbor"} {
		s.mark(s.admin, watchstate.Movie, s.ids[name])
	}
	s.sendAt(3 * time.Minute)
	var at []time.Time
	for _, r := range sent() {
		if r.path == "/:/scrobble" {
			at = append(at, r.at)
		}
	}
	if len(at) != 3 {
		t.Fatalf("%d marks", len(at))
	}
	// A read of the item goes before each mark, so two marks are two
	// spacings apart (80 ms), and would be one (40 ms) if either went
	// unpaced. Half a spacing is left for a busy machine: a mark can leave
	// a moment after its turn comes, and on 2026-12-14 one left 11 ms after
	// on a loaded Mac, and two marks 14 ms closer than the spacing on
	// GitHub's Windows runner.
	for i := 1; i < len(at); i++ {
		if gap := at[i].Sub(at[i-1]); gap < 60*time.Millisecond {
			t.Fatalf("marks %s apart", gap)
		}
	}
}

// Every request the worker makes waits its turn, not only the marks: here
// the first batch also signs in, lists the people, and reads both linked
// libraries to index them, page by page and show by show. An import, which
// an admin starts, still reads at full speed.
func TestEveryRequestOfTheWorkerIsPaced(t *testing.T) {
	s := sendSetup(t)
	const spacing = 50 * time.Millisecond
	s.svc.sendSpacing = spacing
	sent := timeRequests(t, s.svc)
	s.mark(s.admin, watchstate.Movie, s.ids["beacon"])
	s.sendAt(3 * time.Minute)
	got := sent()
	var paths []string
	for _, r := range got {
		paths = append(paths, r.path)
	}
	for _, want := range []string{"/library/sections/1/all", "/library/sections/2/all", "/library/metadata/301", "/:/scrobble"} {
		if !slices.Contains(paths, want) {
			t.Fatalf("no %s among %v", want, paths)
		}
	}
	// Less a little for a busy machine, as above; unpaced, these reads
	// went a millisecond or two apart.
	for i := 1; i < len(got); i++ {
		if gap := got[i].at.Sub(got[i-1].at); gap < spacing*3/5 {
			t.Errorf("%s went %s after %s", got[i].path, gap, got[i-1].path)
		}
	}

	s.svc.sendSpacing = time.Hour
	p, err := s.svc.StartPreviewFor(t.Context(), s.c.ID, s.who)
	if err != nil {
		t.Fatal(err)
	}
	if p = s.waitPreview(s.c, p.ID); p.Status != "complete" {
		t.Fatalf("preview %+v", p)
	}
}

// sentRequest is a request the service sent to Plex or plex.tv, and when it
// left: after its turn, for the worker's.
type sentRequest struct {
	at   time.Time
	path string
}

// timeRequests records the requests svc sends, as they leave its paced
// clients, until the test ends. It returns what has been sent so far.
func timeRequests(t *testing.T, svc *Service) func() []sentRequest {
	t.Helper()
	var mu sync.Mutex
	var sent []sentRequest
	for _, c := range []*http.Client{svc.cloud, svc.server} {
		paced := c.Transport.(*pacedTransport)
		base := paced.base
		paced.base = roundTrip(func(r *http.Request) (*http.Response, error) {
			mu.Lock()
			sent = append(sent, sentRequest{at: time.Now(), path: r.URL.Path})
			mu.Unlock()
			return base.RoundTrip(r)
		})
		t.Cleanup(func() { paced.base = base })
	}
	return func() []sentRequest {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(sent)
	}
}

// A request whose context has ended takes no turn: nothing went, so the
// next request isn't held back for it.
func TestPaceSkipsACancelledRequest(t *testing.T) {
	s := &Service{sendSpacing: time.Hour}
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if err := s.pace(cancelled); err == nil {
		t.Fatal("a cancelled request was let go")
	}
	done := make(chan error, 1)
	go func() { done <- s.pace(t.Context()) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the next request waited for the cancelled one's turn")
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// Each person sees why their marks wait: a connection that needs an admin,
// a profile with a PIN, access Plex refused, or Plex out of reach.
func TestThePersonSeesWhyTheirMarksWait(t *testing.T) {
	s := sendSetup(t)
	mine := func(user int64) MyPlexSending {
		t.Helper()
		got, err := s.svc.MySending(t.Context(), user)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := mine(s.viewer).Status; got != "ready" {
		t.Fatalf("status %s before anything waits", got)
	}
	s.f.Set(func(f *plextest.Fake) {
		f.HomeXML = strings.Replace(f.HomeXML, `<User id="706" title="Fictional Kid" username="" email="" restricted="1"/>`,
			`<User id="706" title="Fictional Kid" username="" email="" protected="1" restricted="1"/>`, 1)
		f.SharesXML = `<MediaContainer></MediaContainer>`
	})
	s.mark(s.viewer, watchstate.Movie, s.ids["beacon"])
	s.mark(s.third, watchstate.Movie, s.ids["beacon"])
	s.sendAt(3 * time.Minute)
	if got := mine(s.viewer); got.Status != "access_refused" || got.Waiting != 1 {
		t.Fatalf("viewer %+v", got)
	}
	if got := mine(s.third).Status; got != "needs_pin" {
		t.Fatalf("third %s", got)
	}
	// The connection needing an admin to reconnect it holds everyone's.
	if _, err := s.conn.ExecContext(t.Context(), `UPDATE plex_connections SET credential_ref = NULL WHERE id = ?`, s.c.ID); err != nil {
		t.Fatal(err)
	}
	s.mark(s.admin, watchstate.Movie, s.ids["copper"])
	s.sendAt(10 * time.Minute)
	if got := mine(s.admin).Status; got != "on_hold" {
		t.Fatalf("admin %s", got)
	}
	if p := s.person(s.admin); p.Status != "on_hold" {
		t.Fatalf("person %+v", p)
	}
	if got := mine(s.admin); got.Waiting != 1 || len(s.marks()) != 0 {
		t.Fatalf("admin %+v after %d marks", got, len(s.marks()))
	}
	// Someone not linked has nothing to show.
	if got := mine(s.who.UserID + 100); got.Available || got.Status != "ready" {
		t.Fatalf("not linked %+v", got)
	}
}

// The person's own page names the Plex server and the admin who turned
// sending on; saving the switches again without changing one keeps it.
func TestThePersonSeesWhoTurnedSendingOn(t *testing.T) {
	s := sendSetup(t)
	ctx := t.Context()
	other, err := s.q.CreateUser(ctx, db.CreateUserParams{Name: "Fictional Admin Two", PasswordHash: "x", IsAdmin: 1})
	if err != nil {
		t.Fatal(err)
	}
	mine := func() MyPlexSending {
		t.Helper()
		got, err := s.svc.MySending(ctx, s.viewer)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := mine(); got.Server != "Fictional Server" || got.TurnedOnBy != "admin" {
		t.Fatalf("mine %+v", got)
	}
	setAs := func(who int64, on bool) {
		t.Helper()
		cur, err := s.svc.Sending(ctx, s.c.ID)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.svc.SetSending(ctx, s.c.ID, Requester{UserID: who, Session: "session-b"}, PlexSendingUpdate{Generation: cur.Generation,
			People: []PlexSendingSwitch{{UserID: s.viewer, Enabled: on}, {UserID: s.third, Enabled: true}}}); err != nil {
			t.Fatal(err)
		}
	}
	setAs(other.ID, true)
	if got := mine().TurnedOnBy; got != "admin" {
		t.Fatalf("saved unchanged, turned on by %q", got)
	}
	setAs(other.ID, false)
	if got := mine(); got.Available || got.Server != "" || got.TurnedOnBy != "" {
		t.Fatalf("off %+v", got)
	}
	setAs(other.ID, true)
	if got := mine().TurnedOnBy; got != "Fictional Admin Two" {
		t.Fatalf("turned on again by %q", got)
	}
	if err := s.q.DeleteUser(ctx, other.ID); err != nil {
		t.Fatal(err)
	}
	if got := mine(); !got.Available || got.TurnedOnBy != "" {
		t.Fatalf("after the admin's account went %+v", got)
	}
}
