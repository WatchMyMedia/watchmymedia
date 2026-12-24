package api

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"watchmymedia/server/internal/activity"
	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/plex/plextest"
)

// Imported history takes the search, days and kind that a person's own
// history does, and says how much there is.
func TestPlexHistoryFilters(t *testing.T) {
	t.Parallel()
	at := func(day, hour int) time.Time { return time.Date(2026, 12, day, hour, 0, 0, 0, historyZone) }
	srv, _ := newPlexTestServer(t, func(d *Deps) {
		d.Activity = activity.New(d.Conn, d.Bus, nil, activity.Options{Location: historyZone, Now: func() time.Time { return at(5, 22) }})
	})
	member, account := securityTestUser(t, srv, "kid")
	add := func(user int64, typ, title, show string, season, episode int64, viewed time.Time) {
		t.Helper()
		addPlexHistory(t, srv, user, typ, title, show, season, episode, viewed)
	}
	add(1, "movie", "Heat", "", 0, 0, at(1, 9))
	add(1, "episode", "System", "The Bear", 1, 1, at(1, 23))
	add(1, "episode", "Hands", "The Bear", 1, 2, at(2, 9))
	add(1, "episode", "Beef", "The Bear", 2, 1, at(3, 9))
	add(1, "movie", "Bear 100% Country", "", 0, 0, at(4, 9))
	add(account.ID, "movie", "Ronin", "", 0, 0, at(2, 9))
	type list struct {
		Items       []struct{ Title, Day, ViewedAt string }
		Next        *int64
		Today       string
		Total       *int64
		TotalCapped bool
	}
	read := func(c *http.Client, query string) (list, []string) {
		t.Helper()
		var l list
		if r := doJSON(t, c, http.MethodGet, srv.URL+"/api/plex-history?"+query, "", &l); r.StatusCode != http.StatusOK {
			t.Fatalf("%s -> %d %s", query, r.StatusCode, r.Body)
		}
		titles := []string{}
		for _, it := range l.Items {
			titles = append(titles, it.Title)
		}
		return l, titles
	}
	for query, want := range map[string][]string{
		"":                      {"Bear 100% Country", "Beef", "Hands", "System", "Heat"},
		"q=bear":                {"Bear 100% Country", "Beef", "Hands", "System"},
		"q=THE+hands":           {"Hands"},
		"q=100%25":              {"Bear 100% Country"},
		"q=bear+s01e02":         {"Hands"},
		"q=s1":                  {"Hands", "System"},
		"q=nothing":             {},
		"type=movie":            {"Bear 100% Country", "Heat"},
		"type=episode&q=system": {"System"},
		"from=2026-12-02":       {"Bear 100% Country", "Beef", "Hands"},
		"to=2026-12-01":         {"System", "Heat"}, // 11 in the evening here is the 2nd in UTC
		"from=2026-12-02&to=2026-12-03&type=episode": {"Beef", "Hands"},
	} {
		l, got := read(srv.client, query)
		if !slices.Equal(got, want) || l.Total == nil || *l.Total != int64(len(want)) || l.TotalCapped {
			t.Errorf("%q = %q (total %s), want %q", query, got, asJSON(t, l.Total), want)
		}
	}
	// Each says its day here, which from and to are: not the reader's, and
	// not that of the stored time, both of which may be the next.
	l, _ := read(srv.client, "")
	days := []string{}
	for _, it := range l.Items {
		days = append(days, it.Title+" "+it.Day)
		if _, got := read(srv.client, "from="+it.Day+"&to="+it.Day); !slices.Contains(got, it.Title) {
			t.Errorf("%s isn't among those of its day, %s: %q", it.Title, it.Day, got)
		}
	}
	if want := []string{"Bear 100% Country 2026-12-04", "Beef 2026-12-03", "Hands 2026-12-02", "System 2026-12-01", "Heat 2026-12-01"}; !slices.Equal(days, want) {
		t.Errorf("days are %q, want %q", days, want)
	}
	if l.Today != "2026-12-05" || !strings.HasPrefix(l.Items[3].ViewedAt, "2026-12-02T04:00") {
		t.Errorf("today is %q, and System was at %s", l.Today, l.Items[3].ViewedAt)
	}
	// A page at a time, the first with how many there are in all.
	first, got := read(srv.client, "q=bear&limit=3")
	if !slices.Equal(got, []string{"Bear 100% Country", "Beef", "Hands"}) || *first.Total != 4 || first.Next == nil {
		t.Fatalf("the first page: %q of %s", got, asJSON(t, first))
	}
	if second, got := read(srv.client, fmt.Sprintf("q=bear&limit=3&before=%d", *first.Next)); !slices.Equal(got, []string{"System"}) || second.Total != nil || second.Next != nil {
		t.Errorf("the second page: %q of %s", got, asJSON(t, second))
	}
	if _, got := read(member, ""); !slices.Equal(got, []string{"Ronin"}) {
		t.Errorf("a member's own: %q", got)
	}
	if r := doJSON(t, member, http.MethodGet, srv.URL+"/api/plex-history?userId=1&q=heat", "", nil); r.StatusCode != http.StatusForbidden {
		t.Errorf("a member searches another's -> %d", r.StatusCode)
	}
}

// addPlexHistory adds a viewing imported from Plex.
func addPlexHistory(t *testing.T, e *testEnv, user int64, typ, title, show string, season, episode int64, viewed time.Time) {
	t.Helper()
	if _, err := e.conn.ExecContext(t.Context(), `INSERT INTO plex_history_events
		(machine_identifier, source_epoch, user_id, plex_user_id, source_key, fingerprint, item_type, title, show_title, season, episode, viewed_at, imported_at)
		VALUES ('m', 1, ?, 1, ?, 'f', ?, ?, ?, ?, ?, ?, ?)`,
		user, title+show+viewed.String(), typ, title, show, season, episode, db.FormatTime(viewed), db.FormatTime(viewed)); err != nil {
		t.Fatal(err)
	}
}

// What was watched here and what was imported from Plex are found by the
// same words, whatever the case, the accents and the alphabet they are typed
// in, and however many letters.
func TestBothHistoriesAreSearchedAlike(t *testing.T) {
	t.Parallel()
	e := newHistoryEnv(t, activity.Config{Group: true}, func(d *Deps) { usePlex(t, d, plextest.New(t)) })
	const (
		elite, cafe, brat, omega  = "Élite", "Cafe\u0301 Noir", "Брат", "Ωmega Män" // the café's accent is a letter of its own
		odysseas, winter, istinye = "Οδυσσεας", "Kış Uykusu", "İstinye"
		street, night, kiss, noi  = "Große Straße", "Strasse der Nacht", "Kiss Me", "Nội Thất"
	)
	for i, title := range []string{elite, cafe, brat, omega, odysseas, winter, istinye, street, night, kiss, noi} {
		watchedBothWays(e, int64(i+1), title)
	}
	for _, tc := range []struct {
		typed []string
		finds []string
	}{
		{[]string{"Élite", "élite", "ÉLITE", "elite", "E\u0301LITE", "lite", "él", "EL"}, []string{elite}},
		{[]string{"café", "CAFE", "cafe\u0301", "fé"}, []string{cafe}},
		{[]string{"Брат", "брат", "БРАТ", "бр", "БР"}, []string{brat}},
		{[]string{"ωmega", "mÄN", "man", "ÄN"}, []string{omega}},
		{[]string{"ΟΔΥΣΣΕΑΣ", "οδυσσεας", "οδυσσεασ", "ΑΣ", "ας"}, []string{odysseas}},
		{[]string{"kis uykusu", "KIŞ UYKUSU", "UYKUSU"}, []string{winter}},
		{[]string{"istinye", "ISTINYE", "İSTİNYE", "ıstınye", "i\u0307stinye"}, []string{istinye}},
		{[]string{"STRASSE", "strasse", "Straße", "STRAẞE", "aße"}, []string{street, night}},
		{[]string{"große", "GROSSE STRASSE", "grosse straße"}, []string{street}},
		{[]string{"KISS", "kıss", "kiß"}, []string{kiss}},
		{[]string{"nội thất", "NOI THAT", "thất"}, []string{noi}},
		{[]string{"kis", "KIS", "kıs", "KIŞ", "kış", "ki", "KI"}, []string{winter, kiss}},
		{[]string{"is", "İS", "ış"}, []string{winter, istinye, kiss}},
		{[]string{"st", "ST"}, []string{istinye, street, night}},
		{[]string{"ss", "ß", "ẞ"}, []string{street, night, kiss}},
	} {
		for _, q := range tc.typed {
			bothHistoriesHave(e, "q="+url.QueryEscape(q), tc.finds...)
		}
	}
}

// A number of days is the same ones in both histories: today and those
// before it where the server is. Of days and dates together, those in both.
func TestBothHistoriesKeepTheSameDays(t *testing.T) {
	t.Parallel()
	e := newHistoryEnv(t, activity.Config{Group: true}, func(d *Deps) { usePlex(t, d, plextest.New(t)) })
	at := func(day, hour, minute int) time.Time {
		return time.Date(2026, 12, day, hour, minute, 0, 0, historyZone)
	}
	for i, w := range []struct {
		title string
		at    time.Time
	}{
		{"late on the 3rd", at(3, 23, 50)}, // the 4th in UTC
		{"early on the 4th", at(4, 0, 0)},
		{"late on the 4th", at(4, 23, 50)},
		{"this morning", at(5, 0, 0)},
		{"this evening", at(5, 21, 0)}, // the 6th in UTC
	} {
		e.at(w.at)
		watchedBothWays(e, int64(i+1), w.title)
	}
	e.at(at(5, 22, 0))
	third, fourth, today := []string{"late on the 3rd"}, []string{"early on the 4th", "late on the 4th"}, []string{"this morning", "this evening"}
	for query, want := range map[string][][]string{
		"":                                     {third, fourth, today},
		"days=0":                               {third, fourth, today},
		"days=1":                               {today},
		"days=2":                               {fourth, today},
		"days=3":                               {third, fourth, today},
		"days=3650":                            {third, fourth, today},
		"days=2&q=late":                        {{"late on the 4th"}},
		"days=2&from=2026-12-05":               {today},
		"days=2&from=2026-12-03":               {fourth, today},
		"days=2&to=2026-12-04":                 {fourth},
		"days=3&from=2026-12-04&to=2026-12-04": {fourth},
		"days=1&to=2026-12-04":                 {},
		"days=0&from=2026-12-04":               {fourth, today},
	} {
		bothHistoriesHave(e, query, slices.Concat(want...)...)
	}
}

// watchedBothWays has a film watched here now, and imported from Plex too.
func watchedBothWays(e *historyEnv, id int64, title string) {
	e.t.Helper()
	addPlexHistory(e.t, e.testEnv, 1, "movie", title, "", 0, 0, e.time())
	e.start(1, filmItem(id, title), 0, activity.Stream{}).watch(time.Minute).stop()
}

// bothHistoriesHave checks which titles a query lists of what was watched
// here and of what was imported from Plex: the same.
func bothHistoriesHave(e *historyEnv, query string, want ...string) {
	e.t.Helper()
	var here activity.Page
	e.get(e.client, "/history?"+query, &here)
	var imported struct{ Items []struct{ Title string } }
	e.get(e.client, "/plex-history?"+query, &imported)
	var plex []string
	for _, it := range imported.Items {
		plex = append(plex, it.Title)
	}
	slices.Sort(want)
	for from, got := range map[string][]string{"watched here": seen(here), "imported": plex} {
		slices.Sort(got)
		if !slices.Equal(got, want) {
			e.t.Errorf("%q finds %q among those %s, want %q", query, got, from, want)
		}
	}
}
