package api

import (
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"watchmymedia/server/internal/activity"
	"watchmymedia/server/internal/auth"
	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/opensubtitles"
	"watchmymedia/server/internal/playback"
	"watchmymedia/server/internal/probe"
	"watchmymedia/server/internal/settings"
	"watchmymedia/server/internal/subtitles"
)

// setupReply is what Settings says for setup and Setup & features.
type setupReply struct {
	HouseholdLanguages *HouseholdLanguages `json:"householdLanguages"`
	SetupPutAway       []string            `json:"setupPutAway"`
	Away               *AwaySettings       `json:"away"`
	Subtitles          struct {
		Languages []string `json:"languages"`
	} `json:"subtitles"`
}

func readSetup(t *testing.T, e *testEnv) setupReply {
	t.Helper()
	var s setupReply
	if r := doJSON(t, e.client, http.MethodGet, e.URL+"/api/settings", "", &s); r.StatusCode != http.StatusOK {
		t.Fatalf("settings -> %d", r.StatusCode)
	}
	return s
}

func putSetup(t *testing.T, e *testEnv, body string) reply {
	t.Helper()
	return doJSON(t, e.client, http.MethodPut, e.URL+"/api/settings", body, nil)
}

// A new server's Settings says there is nothing kept yet, rather than
// leaving the fields out as an older server does.
func TestSetupSettingsOnANewServer(t *testing.T) {
	t.Parallel()
	e := newTestServer(t)
	s := readSetup(t, e)
	if s.HouseholdLanguages == nil || s.HouseholdLanguages.Audio == nil || len(s.HouseholdLanguages.Audio) != 0 || s.HouseholdLanguages.Subtitles == nil || len(s.HouseholdLanguages.Subtitles) != 0 {
		t.Errorf("household languages %+v", s.HouseholdLanguages)
	}
	if s.SetupPutAway == nil || len(s.SetupPutAway) != 0 {
		t.Errorf("put away %v", s.SetupPutAway)
	}
	if s.Away == nil || s.Away.Answer != "" || s.Away.ReachedFromOutside {
		t.Errorf("away %+v", s.Away)
	}
	if !slices.Equal(s.Subtitles.Languages, []string{"en"}) {
		t.Errorf("the subtitle search's languages are %v, not English", s.Subtitles.Languages)
	}
}

// Settings counts the accounts, and those who play with the household's
// languages: no list of their own of either kind, a list saved empty
// counting as none.
func TestHouseholdLanguagesCountWhoFollows(t *testing.T) {
	t.Parallel()
	e := newTestServer(t)
	counts := func() (int64, int64) {
		t.Helper()
		h := readSetup(t, e).HouseholdLanguages
		if h == nil || h.People == nil || h.Following == nil {
			t.Fatalf("no counts in %+v", h)
		}
		return *h.People, *h.Following
	}
	if people, following := counts(); people != 1 || following != 1 {
		t.Errorf("the admin alone: %d people, %d following", people, following)
	}
	save := func(token, body string) {
		t.Helper()
		if r := doJSON(t, nil, http.MethodPut, e.URL+"/api/me/preferences", body, nil, "Authorization", "Bearer "+token); r.StatusCode != http.StatusOK {
			t.Fatalf("saving %s -> %d %s", body, r.StatusCode, r.Body)
		}
	}
	createUser(t, e, "robin", "password2")
	robin := deviceLogin(t, e.URL, "robin", "password2", "robins-phone", "Robin's phone")
	createUser(t, e, "sasha", "password3")
	sasha := deviceLogin(t, e.URL, "sasha", "password3", "sashas-phone", "Sasha's phone")
	save(robin.Token, `{"subtitles":{"languages":["fr"]}}`)
	save(sasha.Token, `{"audio":{"languages":[]},"subtitles":{"languages":[]}}`)
	if people, following := counts(); people != 3 || following != 2 {
		t.Errorf("with a member's own subtitles: %d people, %d following", people, following)
	}
	save(sasha.Token, `{"audio":{"languages":["de"]}}`)
	save(robin.Token, `{"subtitles":{"languages":[]}}`)
	if people, following := counts(); people != 3 || following != 2 {
		t.Errorf("after the members changed theirs: %d people, %d following", people, following)
	}
}

// The household's languages are everyone's who has saved none of their
// own: what the server plays them with, and what getPreferences says, so
// the apps choose the same. A list someone saved, an empty one too, is
// theirs.
func TestHouseholdLanguages(t *testing.T) {
	t.Parallel()
	e := newTestServer(t)
	if r := putSetup(t, e, `{"householdLanguages":{"audio":["fr","en-gb"],"subtitles":["pt-BR","de"]}}`); r.StatusCode != http.StatusOK {
		t.Fatalf("saving -> %d %s", r.StatusCode, r.Body)
	}
	s := readSetup(t, e)
	if !slices.Equal(s.HouseholdLanguages.Audio, []string{"fr", "en-GB"}) || !slices.Equal(s.HouseholdLanguages.Subtitles, []string{"pt-BR", "de"}) {
		t.Fatalf("kept %+v", s.HouseholdLanguages)
	}
	// The subtitle search starts from them, named as OpenSubtitles names
	// them, until an admin sets its own.
	if !slices.Equal(s.Subtitles.Languages, []string{"pt-br", "de"}) {
		t.Errorf("the subtitle search's languages are %v", s.Subtitles.Languages)
	}

	prefs := func(c *http.Client, header ...string) Preferences {
		t.Helper()
		var p Preferences
		if r := doJSON(t, c, http.MethodGet, e.URL+"/api/me/preferences", "", &p, header...); r.StatusCode != http.StatusOK {
			t.Fatalf("preferences -> %d", r.StatusCode)
		}
		return p
	}
	p := prefs(e.client)
	if !slices.Equal(p.Audio.Languages, []string{"fr", "en-GB"}) || !p.Audio.LanguagesFromHousehold ||
		!slices.Equal(p.Subtitles.Languages, []string{"pt-BR", "de"}) || !p.Subtitles.LanguagesFromHousehold {
		t.Fatalf("someone with no languages of their own has %+v and %+v", p.Audio, p.Subtitles)
	}
	// So does a person added later, a member.
	createUser(t, e, "robin", "password2")
	robin := deviceLogin(t, e.URL, "robin", "password2", "robins-phone", "Robin's phone")
	if p := prefs(nil, "Authorization", "Bearer "+robin.Token); !slices.Equal(p.Audio.Languages, []string{"fr", "en-GB"}) || !p.Subtitles.LanguagesFromHousehold {
		t.Errorf("a new member has %+v and %+v", p.Audio, p.Subtitles)
	}
	// What the server decides with is the same.
	loaded, err := loadPreferences(t.Context(), Deps{Queries: e.q, Settings: settings.New(e.q)}, 1)
	if err != nil || !slices.Equal(loaded.Audio.Languages, []string{"fr", "en-GB"}) || !slices.Equal(loaded.Subtitles.Languages, []string{"pt-BR", "de"}) {
		t.Errorf("the server plays with %+v, %+v (%v)", loaded.Audio, loaded.Subtitles, err)
	}

	// An empty list kept, as an earlier save left it, is no list: the
	// household's apply, marked so.
	for _, key := range []string{"audio.languages", "subtitles.languages"} {
		if err := e.q.UpsertUserPreference(t.Context(), db.UpsertUserPreferenceParams{UserID: 1, Key: key, Value: "[]"}); err != nil {
			t.Fatal(err)
		}
	}
	if p := prefs(e.client); !slices.Equal(p.Audio.Languages, []string{"fr", "en-GB"}) || !p.Audio.LanguagesFromHousehold ||
		!slices.Equal(p.Subtitles.Languages, []string{"pt-BR", "de"}) || !p.Subtitles.LanguagesFromHousehold {
		t.Errorf("with empty lists kept: %+v and %+v", p.Audio, p.Subtitles)
	}
	// Saving their own replaces them for that person alone; saving an empty
	// one goes back to the household's.
	if r := doJSON(t, e.client, http.MethodPut, e.URL+"/api/me/preferences", `{"audio":{"languages":["ja"]},"subtitles":{"languages":["ko"]}}`, nil); r.StatusCode != http.StatusOK {
		t.Fatalf("own languages -> %d %s", r.StatusCode, r.Body)
	}
	p = prefs(e.client)
	if !slices.Equal(p.Audio.Languages, []string{"ja"}) || p.Audio.LanguagesFromHousehold || !slices.Equal(p.Subtitles.Languages, []string{"ko"}) || p.Subtitles.LanguagesFromHousehold {
		t.Errorf("after saving their own: %+v and %+v", p.Audio, p.Subtitles)
	}
	if p := prefs(nil, "Authorization", "Bearer "+robin.Token); !slices.Equal(p.Audio.Languages, []string{"fr", "en-GB"}) {
		t.Errorf("someone else's save changed the member's to %v", p.Audio.Languages)
	}
	if r := doJSON(t, e.client, http.MethodPut, e.URL+"/api/me/preferences", `{"subtitles":{"languages":[]}}`, nil); r.StatusCode != http.StatusOK {
		t.Fatalf("clearing own subtitle languages -> %d %s", r.StatusCode, r.Body)
	}
	if p := prefs(e.client); !slices.Equal(p.Audio.Languages, []string{"ja"}) || !slices.Equal(p.Subtitles.Languages, []string{"pt-BR", "de"}) || !p.Subtitles.LanguagesFromHousehold {
		t.Errorf("after clearing their own subtitle languages: %+v and %+v", p.Audio, p.Subtitles)
	}

	// Someone on the household's audio languages who never chose how
	// subtitles start gets them for audio they don't follow, and saving the
	// mode alone, as an older app does, keeps that.
	if p := prefs(nil, "Authorization", "Bearer "+robin.Token); !p.Subtitles.ForeignAudio || p.Subtitles.Mode != "forced" {
		t.Errorf("a member on the household's audio has subtitles %+v", p.Subtitles)
	}
	if r := doJSON(t, nil, http.MethodPut, e.URL+"/api/me/preferences", `{"subtitles":{"mode":"forced"}}`, nil, "Authorization", "Bearer "+robin.Token); r.StatusCode != http.StatusOK {
		t.Fatalf("saving the mode -> %d %s", r.StatusCode, r.Body)
	}
	if v, err := e.q.ListUserPreferences(t.Context(), 2); err != nil || !slices.ContainsFunc(v, func(r db.ListUserPreferencesRow) bool { return r.Key == "subtitles.foreignAudio" && r.Value == "true" }) {
		t.Errorf("saving the mode alone kept %+v (%v)", v, err)
	}
	// One who chose turns it off for themselves.
	if r := doJSON(t, nil, http.MethodPut, e.URL+"/api/me/preferences", `{"subtitles":{"foreignAudio":false}}`, nil, "Authorization", "Bearer "+robin.Token); r.StatusCode != http.StatusOK {
		t.Fatalf("turning foreign audio off -> %d %s", r.StatusCode, r.Body)
	}
	if p := prefs(nil, "Authorization", "Bearer "+robin.Token); p.Subtitles.ForeignAudio || !p.Audio.LanguagesFromHousehold {
		t.Errorf("after turning foreign audio off: %+v, %+v", p.Audio, p.Subtitles)
	}

	// A language that isn't one is refused, with nothing in the request saved.
	if r := putSetup(t, e, `{"householdLanguages":{"audio":["not a language"]},"serverName":"Lantern House"}`); r.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("a bad language -> %d %s", r.StatusCode, r.Body)
	}
	if v, _ := e.q.GetSetting(t.Context(), "server.name"); v != "" {
		t.Errorf("the refused request renamed the server to %q", v)
	}
	many := make([]string, 17)
	for i := range many {
		many[i] = fmt.Sprintf(`"x-%03d"`, i)
	}
	if r := putSetup(t, e, `{"householdLanguages":{"subtitles":[`+strings.Join(many, ",")+`]}}`); r.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("17 languages -> %d", r.StatusCode)
	}
	// A list sent replaces the kept one; one not sent stays; an empty one clears.
	if r := putSetup(t, e, `{"householdLanguages":{"audio":[]}}`); r.StatusCode != http.StatusOK {
		t.Fatalf("clearing -> %d", r.StatusCode)
	}
	s = readSetup(t, e)
	if len(s.HouseholdLanguages.Audio) != 0 || !slices.Equal(s.HouseholdLanguages.Subtitles, []string{"pt-BR", "de"}) {
		t.Errorf("after clearing audio: %+v", s.HouseholdLanguages)
	}
	if p := prefs(nil, "Authorization", "Bearer "+robin.Token); len(p.Audio.Languages) != 0 || p.Audio.LanguagesFromHousehold {
		t.Errorf("with the household's audio cleared the member has %+v", p.Audio)
	}
	createUser(t, e, "sasha", "password3")
	sasha := deviceLogin(t, e.URL, "sasha", "password3", "sashas-phone", "Sasha's phone")
	if p := prefs(nil, "Authorization", "Bearer "+sasha.Token); p.Subtitles.ForeignAudio {
		t.Errorf("with no audio languages anywhere, foreign audio is %+v", p.Subtitles)
	}
	// Languages an admin set for the search win over the household's.
	if err := e.q.SetSetting(t.Context(), db.SetSettingParams{Key: "subtitles.languages", Value: "es"}); err != nil {
		t.Fatal(err)
	}
	if got := readSetup(t, e).Subtitles.Languages; !slices.Equal(got, []string{"es"}) {
		t.Errorf("with the search's own languages set: %v", got)
	}
}

// The household's audio languages turn subtitles on for audio nobody in it
// follows, for someone who has saved nothing at all, as their own would.
func TestHouseholdAudioTurnsSubtitlesOn(t *testing.T) {
	t.Parallel()
	e := newTestServer(t)
	if r := putSetup(t, e, `{"householdLanguages":{"audio":["en"],"subtitles":["en"]}}`); r.StatusCode != http.StatusOK {
		t.Fatalf("saving -> %d %s", r.StatusCode, r.Body)
	}
	if rows, err := e.q.ListUserPreferences(t.Context(), 1); err != nil || len(rows) != 0 {
		t.Fatalf("the admin has preferences %+v (%v)", rows, err)
	}
	subs := []probe.SubtitleStream{
		{Index: 2, Codec: "subrip", Language: "eng", Forced: true},
		{Index: 3, Codec: "subrip", Language: "eng"},
	}
	korean := languageFile(t, e, []probe.AudioStream{{Index: 1, Codec: "aac", Channels: 2, Language: "kor", Default: true}}, subs)
	english := languageFile(t, e, []probe.AudioStream{{Index: 1, Codec: "aac", Channels: 2, Language: "eng", Default: true}}, subs)
	for _, tc := range []struct {
		name string
		file db.MediaFile
		want string
	}{
		{"foreign audio", korean, "s3"},
		{"followed audio", english, "s2"},
	} {
		var d playback.Decision
		url := fmt.Sprintf("%s/api/files/%d/playback", e.URL, tc.file.ID)
		if code := doJSON(t, e.client, http.MethodPost, url, subtitleProfileBody(`,"subtitleMode":"auto"`), &d).StatusCode; code != 200 || d.SubtitleID != tc.want {
			t.Errorf("%s -> %d, subtitle %q, want %q", tc.name, code, d.SubtitleID, tc.want)
		}
	}
}

// A subtitle search for someone with no list of their own asks for the
// admin's Fallback languages, and the household's only when there are none.
func TestSubtitleSearchLanguagesWithTheHousehold(t *testing.T) {
	t.Parallel()
	var downloads atomic.Int32
	provider := fakeOpenSubtitles(t, &downloads)
	e := newTestServerWith(t, func(d *Deps) {
		client := opensubtitles.New("key", "WatchMyMedia vtest", provider.URL+"/api/v1")
		d.OnlineSubtitles = subtitles.New(d.Queries, d.Settings, client, filepath.Join(d.DataDir, "subtitles-downloaded"), slog.New(slog.DiscardHandler))
	})
	file := languageFile(t, e, []probe.AudioStream{{Index: 1, Codec: "aac", Channels: 2, Language: "eng", Default: true}}, nil)
	searched := func() []string {
		t.Helper()
		var found subtitles.SubtitleSearch
		if r := doJSON(t, e.client, http.MethodGet, fmt.Sprintf("%s/api/files/%d/subtitles/search", e.URL, file.ID), "", &found); r.StatusCode != http.StatusOK {
			t.Fatalf("search -> %d %s", r.StatusCode, r.Body)
		}
		return found.Languages
	}
	if r := putSetup(t, e, `{"householdLanguages":{"subtitles":["pt-BR","de"]}}`); r.StatusCode != http.StatusOK {
		t.Fatalf("saving -> %d %s", r.StatusCode, r.Body)
	}
	if got := searched(); !slices.Equal(got, []string{"pt-br", "de"}) {
		t.Errorf("with the household's alone, searched %v", got)
	}
	if err := e.q.SetSetting(t.Context(), db.SetSettingParams{Key: "subtitles.languages", Value: "es,it"}); err != nil {
		t.Fatal(err)
	}
	if got := searched(); !slices.Equal(got, []string{"es", "it"}) {
		t.Errorf("with the admin's and the household's, searched %v", got)
	}
	// A person's own list is theirs to search.
	if r := doJSON(t, e.client, http.MethodPut, e.URL+"/api/me/preferences", `{"subtitles":{"languages":["fr"]}}`, nil); r.StatusCode != http.StatusOK {
		t.Fatalf("own languages -> %d %s", r.StatusCode, r.Body)
	}
	if got := searched(); !slices.Equal(got, []string{"fr"}) {
		t.Errorf("with their own, searched %v", got)
	}
}

// The basics put away are one list for the server, which each admin adds
// to and takes from without overwriting another's.
func TestSetupPutAway(t *testing.T) {
	t.Parallel()
	e := newTestServer(t)
	change := func(body string) (int, []string) {
		t.Helper()
		var s setupReply
		r := doJSON(t, e.client, http.MethodPut, e.URL+"/api/settings", `{"setupPutAway":`+body+`}`, &s)
		return r.StatusCode, s.SetupPutAway
	}
	if code, got := change(`{"add":["subtitles","live-tv:guide-source"]}`); code != http.StatusOK || !slices.Equal(got, []string{"subtitles", "live-tv:guide-source"}) {
		t.Fatalf("adding -> %d %v", code, got)
	}
	if code, got := change(`{"add":["subtitles","away"],"remove":["live-tv:guide-source","never-put-away"]}`); code != http.StatusOK || !slices.Equal(got, []string{"subtitles", "away"}) {
		t.Errorf("adding again and removing -> %d %v", code, got)
	}
	for _, bad := range []string{`"Subtitles"`, `"away from home"`, `""`, `"` + strings.Repeat("a", 65) + `"`} {
		if code, _ := change(`{"add":[` + bad + `]}`); code != http.StatusUnprocessableEntity {
			t.Errorf("adding %s -> %d", bad, code)
		}
	}
	if got := readSetup(t, e).SetupPutAway; !slices.Equal(got, []string{"subtitles", "away"}) {
		t.Errorf("refused changes left %v", got)
	}
	// Two admins at once: both changes stand.
	var wg sync.WaitGroup
	for i := range 30 {
		wg.Go(func() {
			r := doJSON(t, e.client, http.MethodPut, e.URL+"/api/settings", fmt.Sprintf(`{"setupPutAway":{"add":["basic-%d"]}}`, i), nil)
			if r.StatusCode != http.StatusOK {
				t.Errorf("adding basic-%d -> %d", i, r.StatusCode)
			}
		})
	}
	wg.Wait()
	if got := readSetup(t, e).SetupPutAway; len(got) != 32 {
		t.Fatalf("%d put away, want 32: %v", len(got), got)
	}
	// 32 at most.
	if code, _ := change(`{"add":["one-more"]}`); code != http.StatusUnprocessableEntity {
		t.Errorf("a 33rd -> %d", code)
	}
	if code, got := change(`{"add":["one-more"],"remove":["away"]}`); code != http.StatusOK || len(got) != 32 || got[31] != "one-more" {
		t.Errorf("one in, one out -> %d %v", code, got)
	}
}

// What setup was told about watching away from home is kept, and whether
// anyone reached the server from outside in the last 30 days comes from
// what sign-ins and plays keep.
func TestAwayFromHome(t *testing.T) {
	t.Parallel()
	var tracker *activity.Tracker
	e := newTestServerWith(t, func(d *Deps) {
		tracker = activity.New(d.Conn, d.Bus, nil, activity.Options{Config: activity.Config{Group: true}})
		d.Activity = tracker
	})
	if r := putSetup(t, e, `{"awayAnswer":"home"}`); r.StatusCode != http.StatusOK {
		t.Fatalf("home -> %d %s", r.StatusCode, r.Body)
	}
	if a := readSetup(t, e).Away; a.Answer != "home" || a.ReachedFromOutside {
		t.Errorf("away %+v", a)
	}
	if r := putSetup(t, e, `{"awayAnswer":"elsewhere"}`); r.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("an answer that isn't one -> %d", r.StatusCode)
	}
	if r := putSetup(t, e, `{"awayAnswer":"away"}`); r.StatusCode != http.StatusOK || readSetup(t, e).Away.Answer != "away" {
		t.Errorf("away -> %d", r.StatusCode)
	}

	// The admin's sign-in, as if from elsewhere.
	signedInFrom := func(ip string, ago time.Duration) {
		t.Helper()
		if _, err := e.conn.ExecContext(t.Context(), `UPDATE sessions SET last_ip = ?, last_seen_at = ?`, ip, db.FormatTime(time.Now().Add(-ago))); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		ip   string
		ago  time.Duration
		want bool
	}{
		{"192.168.1.20", 0, false},
		{"100.101.102.103", 0, false}, // the tailnet
		{"203.0.113.7", time.Hour, true},
		{"203.0.113.7", 31 * 24 * time.Hour, false},
		{"", 0, false},               // through a proxy that names nobody
		{"not an address", 0, false}, // nothing the server could read
	} {
		signedInFrom(c.ip, c.ago)
		// Reading Settings is a request of this sign-in's, which may touch
		// it: ask the server directly.
		if got := reachedFromOutside(t.Context(), Deps{Queries: e.q, Activity: tracker, Log: slog.New(slog.DiscardHandler)}); got != c.want {
			t.Errorf("a sign-in from %q %v ago: reached from outside %v", c.ip, c.ago, got)
		}
	}
	// A play with no address, which Activity keeps as remote, isn't from
	// outside; one from the internet is.
	played := func(ip netip.Addr, id int64) {
		t.Helper()
		item := activity.Item{Type: "movie", ItemID: id, MovieID: &id, Title: fmt.Sprintf("Fictional film %d", id)}
		if _, err := tracker.Begin(t.Context(), activity.Start{UserID: 1, UserName: "admin", RecordHistory: true, Device: activity.DeviceFrom(fmt.Sprintf("dev-%d", id), "", "", "", "", "test"),
			IP: ip, Item: item, DurationMs: time.Hour.Milliseconds(), Stream: activity.Stream{Mode: "direct"}}); err != nil {
			t.Fatal(err)
		}
	}
	played(netip.Addr{}, 1)
	if readSetup(t, e).Away.ReachedFromOutside {
		t.Error("a play with no address counted as from outside")
	}
	played(netip.MustParseAddr("203.0.113.9"), 2)
	if !readSetup(t, e).Away.ReachedFromOutside {
		t.Error("a play from the internet didn't count")
	}
}

// What an admin has seen of the features goes with their account: empty
// for an account that was there before, the server's version for one made
// since, and the version the server runs when they say they have seen it.
func TestFeaturesSeen(t *testing.T) {
	t.Parallel()
	e := newTestServerWith(t, func(d *Deps) {
		d.Version = "v3.6.0"
		d.Auth.SetVersion("v3.6.0")
	})
	me := func(c *http.Client, header ...string) auth.User {
		t.Helper()
		var u auth.User
		if r := doJSON(t, c, http.MethodGet, e.URL+"/api/auth/me", "", &u, header...); r.StatusCode != http.StatusOK {
			t.Fatalf("me -> %d", r.StatusCode)
		}
		return u
	}
	status := func() *auth.FeaturesSeen {
		t.Helper()
		var s AuthStatus
		if r := doJSON(t, e.client, http.MethodGet, e.URL+"/api/auth/status", "", &s); r.StatusCode != http.StatusOK || s.User == nil {
			t.Fatalf("status -> %d", r.StatusCode)
		}
		return s.User.FeaturesSeen
	}
	mark := func(c *http.Client, body string, header ...string) int {
		t.Helper()
		return doJSON(t, c, http.MethodPost, e.URL+"/api/auth/me/features-seen", body, nil, header...).StatusCode
	}
	if seen := me(e.client).FeaturesSeen; seen == nil || *seen != (auth.FeaturesSeen{}) {
		t.Fatalf("an admin from before has seen %+v", seen)
	}
	if seen := status(); seen == nil || *seen != (auth.FeaturesSeen{}) {
		t.Fatalf("the auth status says %+v", seen)
	}
	if code := mark(e.client, `{"page":true}`); code != http.StatusNoContent {
		t.Fatalf("page -> %d", code)
	}
	if seen := me(e.client).FeaturesSeen; *seen != (auth.FeaturesSeen{Page: "v3.6.0"}) {
		t.Errorf("after the page %+v", seen)
	}
	if code := mark(e.client, `{"strip":true}`); code != http.StatusNoContent {
		t.Fatalf("strip -> %d", code)
	}
	if code := mark(e.client, `{}`); code != http.StatusNoContent {
		t.Fatalf("nothing -> %d", code)
	}
	if seen := status(); *seen != (auth.FeaturesSeen{Page: "v3.6.0", Strip: "v3.6.0"}) {
		t.Errorf("after both %+v", seen)
	}
	if code := mark(e.client, `{"setupStrip":true}`); code != http.StatusNoContent {
		t.Fatalf("setup strip -> %d", code)
	}
	if seen := me(e.client).FeaturesSeen; *seen != (auth.FeaturesSeen{Page: "v3.6.0", Strip: "v3.6.0", SetupStrip: "v3.6.0"}) {
		t.Errorf("after setup's steps %+v", seen)
	}
	// A version is the server's own: a client can't send one.
	if code := mark(e.client, `{"page":true,"version":"v9.9.9"}`); code != http.StatusUnprocessableEntity {
		t.Errorf("sending a version -> %d", code)
	}

	// An account made now starts at the server's version, but for setup's
	// steps, which a new admin still has to do; a member has nothing to see
	// and can't say so.
	if r := doJSON(t, e.client, http.MethodPost, e.URL+"/api/users", `{"name":"sam","password":"password3","isAdmin":true}`, nil); r.StatusCode != http.StatusCreated {
		t.Fatalf("new admin -> %d", r.StatusCode)
	}
	sam := deviceLogin(t, e.URL, "sam", "password3", "sams-tablet", "Sam's tablet")
	if seen := me(nil, "Authorization", "Bearer "+sam.Token).FeaturesSeen; seen == nil || *seen != (auth.FeaturesSeen{Page: "v3.6.0", Strip: "v3.6.0"}) {
		t.Errorf("a new admin has seen %+v", seen)
	}
	if code := mark(nil, `{"setupStrip":true}`, "Authorization", "Bearer "+sam.Token); code != http.StatusNoContent {
		t.Fatalf("a new admin's setup strip -> %d", code)
	}
	if seen := me(nil, "Authorization", "Bearer "+sam.Token).FeaturesSeen; *seen != (auth.FeaturesSeen{Page: "v3.6.0", Strip: "v3.6.0", SetupStrip: "v3.6.0"}) {
		t.Errorf("a new admin after setup's steps %+v", seen)
	}
	createUser(t, e, "robin", "password2")
	robin := deviceLogin(t, e.URL, "robin", "password2", "robins-phone", "Robin's phone")
	if seen := me(nil, "Authorization", "Bearer "+robin.Token).FeaturesSeen; seen != nil {
		t.Errorf("a member has seen %+v", seen)
	}
	if code := mark(nil, `{"page":true}`, "Authorization", "Bearer "+robin.Token); code != http.StatusForbidden {
		t.Errorf("a member marking -> %d", code)
	}
	if code := mark(nil, `{"page":true}`); code != http.StatusUnauthorized {
		t.Errorf("signed out -> %d", code)
	}
}

// The update status carries this release's notes, and none on a build that
// is no release.
func TestCurrentNotesOnADevelopmentBuild(t *testing.T) {
	t.Parallel()
	e := newTestServer(t)
	r := doJSON(t, e.client, http.MethodGet, e.URL+"/api/settings/updates", "", nil)
	if r.StatusCode != http.StatusOK || strings.Contains(string(r.Body), "currentNotes") {
		t.Errorf("a development build's update status -> %d %s", r.StatusCode, r.Body)
	}
}

// A release's build has its notes in the update status, with checking for
// updates off.
func TestCurrentNotesOnARelease(t *testing.T) {
	t.Parallel()
	e := newTestServerWith(t, func(d *Deps) {
		d.Version = "v3.6.0-rc.1"
		d.releaseNotes = fstest.MapFS{
			"notes/.gitkeep": {},
			"notes/3.6.0.md": {Data: []byte("What 3.6.0 changes.\n\n- One fictional thing\n")},
		}
	})
	var status UpdateStatus
	if r := doJSON(t, e.client, http.MethodGet, e.URL+"/api/settings/updates", "", &status); r.StatusCode != http.StatusOK {
		t.Fatalf("update status -> %d %s", r.StatusCode, r.Body)
	}
	if status.Enabled || status.CurrentNotes != "What 3.6.0 changes.\n\n- One fictional thing" {
		t.Errorf("a release's update status: enabled %v, notes %q", status.Enabled, status.CurrentNotes)
	}
}

// An address an admin typed is asked which server it is, and the answer
// says only whether it is this one.
func TestCheckOutsideAddress(t *testing.T) {
	t.Parallel()
	e := newTestServer(t)
	check := func(address string) OutsideAddressCheck {
		t.Helper()
		var out OutsideAddressCheck
		if r := doJSON(t, e.client, http.MethodPost, e.URL+"/api/settings/outside-address/check", `{"address":"`+address+`"}`, &out); r.StatusCode != http.StatusOK {
			t.Fatalf("checking %q -> %d %s", address, r.StatusCode, r.Body)
		}
		if out.OK != (out.Reason == "") || out.Message == "" {
			t.Errorf("checking %q: %+v", address, out)
		}
		return out
	}
	// This server, at the address the test reaches it on, which is at home.
	if got := check(e.URL + "/settings?x=1"); !got.OK || got.Address != e.URL || !strings.Contains(got.Message, "only at home") {
		t.Errorf("this server: %+v", got)
	}
	// Saving nothing.
	if s := readSetup(t, e); s.Away == nil {
		t.Fatal("no settings")
	}
	if v, _ := e.q.GetSetting(t.Context(), "server.outside_address"); v != "" {
		t.Errorf("checking saved %q", v)
	}

	for _, typed := range []string{"", "https:/tv.example.net", "ftp://tv.example.net", "two words"} {
		if got := check(typed); got.Reason != "invalid" || got.Address != "" {
			t.Errorf("%q: %+v", typed, got)
		}
	}

	const marker = "WORDS-OF-THE-OTHER-SERVER"
	serve := func(h http.HandlerFunc) string {
		t.Helper()
		s := httptest.NewServer(h)
		t.Cleanup(s.Close)
		return s.URL
	}
	other := serve(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprintf(w, `{"id":"another-server","name":"%s","apiLevel":53}`, marker)
	})
	missing := serve(func(w http.ResponseWriter, r *http.Request) { http.Error(w, marker, http.StatusNotFound) })
	proxy := serve(func(w http.ResponseWriter, r *http.Request) { http.Error(w, marker, http.StatusBadGateway) })
	large := serve(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"id":"` + strings.Repeat("x", 70<<10) + `"}`))
	})
	// Headers past 64 KB are no server's, even with this server's identity
	// after them.
	var id string
	if err := e.conn.QueryRowContext(t.Context(), "SELECT value FROM settings WHERE key = 'server.id'").Scan(&id); err != nil {
		t.Fatal(err)
	}
	headers := serve(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Padding", strings.Repeat("x", 70<<10))
		_, _ = fmt.Fprintf(w, `{"id":%q,"apiLevel":53}`, id)
	})
	// No redirect is followed, wherever it leads, and each says where.
	thisServer := strings.Replace(e.URL, "127.0.0.1", "localhost", 1)
	elsewhere := serve(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, thisServer+"/api/server", http.StatusFound)
	})
	var sameHost string
	sameHost = serve(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/moved/api/server", http.StatusMovedPermanently)
	})
	tlsServer := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	t.Cleanup(tlsServer.Close)
	toHTTPS := serve(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, tlsServer.URL+r.URL.Path, http.StatusPermanentRedirect)
	})
	for _, c := range []struct {
		address, reason, words string
	}{
		{other, "not_this_server", "Another WatchMyMedia server"},
		{missing, "not_this_server", "isn't this server"},
		{proxy, "not_this_server", "proxy"},
		{large, "not_this_server", "isn't this server"},
		{headers, "not_this_server", "isn't this server"},
		{elsewhere, "not_this_server", "sends visitors on to " + thisServer + " rather than answering itself. Type " + thisServer + " and check"},
		{sameHost, "not_this_server", "sends visitors on to " + sameHost + "/moved/api/server rather than answering itself, so it isn't this server"},
		{toHTTPS, "not_this_server", "sends visitors on to " + tlsServer.URL + " rather than answering itself. Type " + tlsServer.URL},
	} {
		got := check(c.address)
		if got.OK || got.Reason != c.reason || !strings.Contains(got.Message, c.words) {
			t.Errorf("%s: %+v, want %s saying %q", c.address, got, c.reason, c.words)
		}
		if strings.Contains(got.Message, marker) {
			t.Errorf("%s: the reply's words were said back: %q", c.address, got.Message)
		}
	}
	// From https to http, with the test's certificate trusted, is no
	// different.
	trusting := newOutsideChecker(5*time.Second, time.Second)
	trusting.client.Transport.(*http.Transport).TLSClientConfig = tlsServer.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
	toHTTP := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, e.URL+r.URL.Path, http.StatusFound)
	}))
	t.Cleanup(toHTTP.Close)
	trusting.client.Transport.(*http.Transport).TLSClientConfig.RootCAs.AddCert(toHTTP.Certificate())
	if got := checkOutsideAddress(t.Context(), trusting.client, "test", id, toHTTP.URL); got.OK || got.Reason != "not_this_server" || !strings.Contains(got.Message, "sends visitors on to "+e.URL+" rather than answering itself") {
		t.Errorf("https to http: %+v", got)
	}

	// Nothing listening, a certificate that isn't valid, and nothing in time.
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closed := "http://" + l.Addr().String()
	_ = l.Close()
	if got := check(closed); got.Reason != "unreachable" || !strings.Contains(got.Message, "Nothing answered") {
		t.Errorf("nothing listening: %+v", got)
	}
	if got := check(tlsServer.URL); got.Reason != "unreachable" || !strings.Contains(got.Message, "certificate") {
		t.Errorf("a certificate of nobody's: %+v", got)
	}
	release := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(slow.Close)
	t.Cleanup(func() { close(release) })
	if got := checkOutsideAddress(t.Context(), newOutsideChecker(100*time.Millisecond, time.Second).client, "test", "an-id", slow.URL); got.Reason != "unreachable" || !strings.Contains(got.Message, "within a few seconds") {
		t.Errorf("nothing in time: %+v", got)
	}
}

// TestOutsideAddressChecksOneAtATime: a check that comes while another runs
// waits for it, and is refused in words once it has waited longer than a
// check can take.
func TestOutsideAddressChecksOneAtATime(t *testing.T) {
	t.Parallel()
	checker := newOutsideChecker(5*time.Second, 50*time.Millisecond)
	e := newTestServerWith(t, func(d *Deps) { d.outsideChecker = checker })
	arrived, release := make(chan struct{}, 1), make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		arrived <- struct{}{}
		select {
		case <-release:
		case <-r.Context().Done():
		}
		http.Error(w, "not here", http.StatusNotFound)
	}))
	t.Cleanup(slow.Close)
	first := make(chan int, 1)
	go func() {
		r := doJSON(t, e.client, http.MethodPost, e.URL+"/api/settings/outside-address/check", `{"address":"`+slow.URL+`"}`, nil)
		first <- r.StatusCode
	}()
	<-arrived
	r := doJSON(t, e.client, http.MethodPost, e.URL+"/api/settings/outside-address/check", `{"address":"`+e.URL+`"}`, nil)
	if r.StatusCode != http.StatusTooManyRequests || !strings.Contains(string(r.Body), "another address is being checked") {
		t.Errorf("a second check while one runs: %d %s", r.StatusCode, r.Body)
	}
	close(release)
	if code := <-first; code != http.StatusOK {
		t.Errorf("the first check: %d", code)
	}
	var out OutsideAddressCheck
	if r := doJSON(t, e.client, http.MethodPost, e.URL+"/api/settings/outside-address/check", `{"address":"`+e.URL+`"}`, &out); r.StatusCode != http.StatusOK || !out.OK {
		t.Errorf("a check once the first is done: %d %s", r.StatusCode, r.Body)
	}
}
