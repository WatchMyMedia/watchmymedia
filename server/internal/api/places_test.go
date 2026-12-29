package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"watchmymedia/server/internal/activity"
	"watchmymedia/server/internal/geoip"
	"watchmymedia/server/internal/geoip/geoiptest"
	"watchmymedia/server/internal/netguard"
)

// placesEnv is a historyEnv whose server can look up where addresses are,
// from stand-ins for both of the places the databases are fetched from.
type placesEnv struct {
	*historyEnv
	places *geoip.Service
	mirror *geoiptest.Mirror
	mm     *geoiptest.MaxMind
	logged *syncBuffer
}

// notLookedUp is the town the databases of a placesEnv have for addresses
// that aren't on the internet.
const notLookedUp = "Homeville"

func newPlacesEnv(t *testing.T) *placesEnv {
	t.Helper()
	e := &placesEnv{mirror: geoiptest.NewMirror(t), mm: geoiptest.NewMaxMind(t), logged: &syncBuffer{}}
	at := time.Date(2026, 12, 1, 2, 0, 0, 0, time.UTC)
	// It knows addresses at home and on the tailnet too, as no real one
	// does: what is said of those is never from it.
	towns := geoiptest.DBIPTown(at)
	for _, prefix := range []string{"192.168.0.0/16", "100.64.0.0/10", "fc00::/7", "127.0.0.0/8"} {
		towns.Records[prefix] = geoiptest.City(notLookedUp, geoiptest.Region, geoiptest.Country, geoiptest.CountryCode)
	}
	e.mirror.Publish("2026-12", towns, geoiptest.DBIPProvider(at), nil)
	e.mm.Publish(at, geoiptest.GeoLiteTown(at), geoiptest.GeoLiteProvider(at))
	e.historyEnv = newHistoryEnv(t, activity.Config{Group: true}, func(d *Deps) {
		d.Log = slog.New(slog.NewTextHandler(e.logged, nil))
		e.places = geoip.New(geoip.Options{Settings: d.Settings, Dir: filepath.Join(d.DataDir, "geoip"), URL: e.mirror.URL, MaxMindURL: e.mm.URL, Version: "test", Log: slog.New(slog.DiscardHandler)})
		d.Places = e.places
	})
	if err := e.places.Load(t.Context()); err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); e.places.Run(ctx) }()
	t.Cleanup(func() { stop(); <-done; e.places.Close() })
	return e
}

// put changes the settings as the admin, and returns them.
func (e *placesEnv) put(body string, status int) (s Settings, r reply) {
	e.t.Helper()
	r = doJSON(e.t, e.client, http.MethodPut, e.URL+"/api/settings", body, &s)
	if r.StatusCode != status {
		e.t.Fatalf("%s -> %d %s, want %d", body, r.StatusCode, r.Body, status)
	}
	return s, r
}

// until waits for the lookup to be in a state.
func (e *placesEnv) until(state string) PlacesSettings {
	e.t.Helper()
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(time.Millisecond) {
		var s Settings
		e.get(e.client, "/settings", &s)
		if s.Places.State == state {
			return *s.Places
		}
		if time.Now().After(deadline) {
			e.t.Fatalf("it is %+v, not %s", s.Places, state)
		}
	}
}

// lookup holds what the pages with near on them are told of the lookup.
func (e *placesEnv) lookup(state, source string) {
	e.t.Helper()
	var p ActivityPlaces
	if r := e.get(e.client, "/activity/places", &p); p != (ActivityPlaces{Lookup: state, Source: source}) {
		e.t.Errorf("the lookup is %s, want %q from %q", r.Body, state, source)
	}
}

func (e *placesEnv) place(addr string) (p ActivityAddressPlace, r reply) {
	e.t.Helper()
	r = e.get(e.client, "/activity/addresses/"+addr+"/place", &p)
	return p, r
}

// An address's place goes with the lookup's state, and only one away from
// home is looked up.
func TestWhereAnAddressIs(t *testing.T) {
	t.Parallel()
	e := newPlacesEnv(t)
	refused := func(c *http.Client, addr string, status int, header ...string) {
		t.Helper()
		if r := doJSON(t, c, http.MethodGet, e.URL+"/api/activity/addresses/"+addr+"/place", "", nil, header...); r.StatusCode != status {
			t.Errorf("%s -> %d %s, want %d", addr, r.StatusCode, r.Body, status)
		}
	}
	refused(e.member, geoiptest.InTown, http.StatusForbidden)
	refused(e.client, geoiptest.InTown, http.StatusForbidden, viewAsHeader, fmt.Sprint(e.memberID))
	refused(nil, geoiptest.InTown, http.StatusUnauthorized)
	refused(e.client, "nowhere", http.StatusUnprocessableEntity)
	refused(e.client, "203.0.113.0%2F24", http.StatusUnprocessableEntity)

	for _, header := range [][]string{nil, {viewAsHeader, fmt.Sprint(e.memberID)}} {
		c := e.member
		if header != nil {
			c = e.client
		}
		if r := doJSON(t, c, http.MethodGet, e.URL+"/api/activity/places", "", nil, header...); r.StatusCode != http.StatusForbidden {
			t.Errorf("the lookup's state for someone who isn't an admin -> %d %s", r.StatusCode, r.Body)
		}
	}

	// Off, which it is until an admin turns it on.
	e.lookup("off", "")
	if p, _ := e.place(geoiptest.InTown); p != (ActivityAddressPlace{IP: geoiptest.InTown, Network: "remote", Lookup: "off"}) {
		t.Errorf("while off: %+v", p)
	}
	if r := doJSON(t, e.client, http.MethodPost, e.URL+"/api/settings/places/fetch", "", nil); r.StatusCode != http.StatusConflict {
		t.Errorf("fetching while off -> %d", r.StatusCode)
	}

	// Fetching, for as long as the file takes.
	const town = "/geo/dbip-city-lite-2026-12.mmdb.gz"
	reached, held := make(chan struct{}), make(chan struct{})
	e.mirror.Answer(town, func(w http.ResponseWriter, _ *http.Request) {
		close(reached)
		<-held
		w.WriteHeader(http.StatusServiceUnavailable)
	})
	if s, _ := e.put(`{"placesEnabled":true}`, http.StatusOK); !s.Places.Enabled || s.Places.State != "fetching" || s.Places.Source != "dbip" || !s.Places.Available {
		t.Errorf("turned on: %+v", s.Places)
	}
	<-reached
	e.lookup("fetching", "")
	if p, _ := e.place(geoiptest.InTown); p.Lookup != "fetching" || p.Place != nil || p.Source != "" {
		t.Errorf("while fetching: %+v", p)
	}
	close(held)

	// Failed, with nothing in place.
	where, _, _ := strings.Cut(strings.TrimPrefix(e.mirror.URL, "http://"), "/")
	if s := e.until("failed"); s.Error != where+" answered 503 Service Unavailable" || s.CheckedAt == nil || s.DatabaseDate != nil || !s.Enabled {
		t.Errorf("failed: %+v", s)
	}
	e.lookup("failed", "")
	if p, _ := e.place(geoiptest.InTown); p.Lookup != "failed" || p.Place != nil {
		t.Errorf("after failing: %+v", p)
	}

	// Ready.
	e.mirror.Answer(town, nil)
	var asked PlacesSettings
	if r := doJSON(t, e.client, http.MethodPost, e.URL+"/api/settings/places/fetch", "", &asked); r.StatusCode != http.StatusOK || !asked.Enabled || asked.State == "failed" {
		t.Errorf("fetch again -> %d %+v", r.StatusCode, asked)
	}
	if s := e.until("ready"); s.Error != "" || s.SizeBytes == 0 || s.DatabaseDate == nil || !s.DatabaseDate.Equal(time.Date(2026, 12, 1, 2, 0, 0, 0, time.UTC)) || s.MaxMindKeySet || s.MaxMindAccountID != "" {
		t.Errorf("ready: %+v", s)
	}
	e.lookup("ready", "dbip")
	inTown := geoip.Place{Town: geoiptest.Town, Region: geoiptest.Region, Country: geoiptest.Country, CountryCode: geoiptest.CountryCode, Provider: geoiptest.ProviderName}
	for addr, want := range map[string]geoip.Place{
		geoiptest.InTown:             inTown,
		"::ffff:" + geoiptest.InTown: inTown,
		geoiptest.InCountry:          {Country: geoiptest.Country, CountryCode: geoiptest.CountryCode},
		geoiptest.InTown6:            {Town: geoiptest.Town6, Region: geoiptest.OtherRegion, Country: geoiptest.Country, CountryCode: geoiptest.CountryCode, Provider: geoiptest.ProviderName},
	} {
		p, r := e.place(addr)
		if p.IP != strings.TrimPrefix(addr, "::ffff:") || p.Network != "remote" || p.Own || p.Lookup != "ready" || p.Source != "dbip" || p.Place == nil || *p.Place != want {
			t.Errorf("%s = %s, want %+v", addr, r.Body, want)
		}
		noFiner(t, r.Body)
	}
	if p, _ := e.place(geoiptest.Unknown); p != (ActivityAddressPlace{IP: geoiptest.Unknown, Network: "remote", Lookup: "ready", Source: "dbip"}) {
		t.Errorf("one the database doesn't know: %+v", p)
	}
	// At home, on the tailnet and the server itself: nothing is looked up,
	// though the database would have an answer.
	if p := e.places.Find(netip.MustParseAddr("192.168.250.250")).Place; p == nil || p.Town != notLookedUp {
		t.Fatalf("the database has %+v for an address at home", p)
	}
	own := []string{"127.0.0.1", "::1"}
	for _, a := range interfaceAddrs() {
		own = append(own, a.String())
	}
	for _, addr := range own {
		if p, _ := e.place(addr); !p.Own || p.Place != nil || p.Source != "" || p.Lookup != "ready" {
			t.Errorf("the server's own %s: %+v", addr, p)
		}
	}
	for addr, network := range map[string]string{"192.168.250.250": "local", "fd00:1234::9": "local", "100.101.102.103": "tailnet"} {
		if slices.Contains(own, addr) {
			continue
		}
		if p, _ := e.place(addr); p != (ActivityAddressPlace{IP: addr, Network: network, Lookup: "ready"}) {
			t.Errorf("%s: %+v", addr, p)
		}
	}

	// Off again, everything goes.
	if s, _ := e.put(`{"placesEnabled":false}`, http.StatusOK); s.Places.Enabled || s.Places.State != "off" || s.Places.SizeBytes != 0 || s.Places.DatabaseDate != nil || s.Places.CheckedAt != nil {
		t.Errorf("turned off: %+v", s.Places)
	}
	if left, _ := filepath.Glob(filepath.Join(e.dataDir, "geoip", "*")); len(left) != 0 {
		t.Errorf("left on disk: %v", left)
	}
	e.lookup("off", "")
	if p, _ := e.place(geoiptest.InTown); p.Lookup != "off" || p.Place != nil {
		t.Errorf("off again: %+v", p)
	}
}

// noFiner fails for a reply with coordinates or a postal code in it.
func noFiner(t *testing.T, body []byte) {
	t.Helper()
	for _, s := range []string{"latitude", "longitude", "postal", geoiptest.PostalCode, "12.3", "98.7"} {
		if bytes.Contains(bytes.ToLower(body), []byte(strings.ToLower(s))) {
			t.Errorf("a reply has %q: %s", s, body)
		}
	}
}

// An admin's lists say what an away address is near, and no one else's do.
func TestWhatAnAddressIsNear(t *testing.T) {
	t.Parallel()
	e := newPlacesEnv(t)
	direct := activity.Stream{Mode: "direct"}
	e.startAt(geoiptest.InTown, 1, filmItem(1, "Lantern"), 0, direct).watch(time.Minute).stop()
	e.after(time.Hour)
	e.startAt(geoiptest.InTown, e.memberID, filmItem(2, "Harbor"), 0, direct).watch(time.Minute).stop()
	e.after(time.Hour)
	e.startAt(geoiptest.InRegion, e.memberID, filmItem(3, "Causeway"), 0, direct).watch(time.Minute).stop()
	e.after(time.Hour)
	e.start(e.memberID, filmItem(4, "Orchard"), 0, direct).watch(time.Minute)

	// near is what every row of each list says, by its address.
	near := func(c *http.Client, header ...string) (map[string][]string, []byte) {
		t.Helper()
		out, all := map[string][]string{}, []byte{}
		read := func(path string, to any) {
			t.Helper()
			r := doJSON(t, c, http.MethodGet, e.URL+"/api"+path, "", to, header...)
			if r.StatusCode != http.StatusOK && r.StatusCode != http.StatusForbidden {
				t.Fatalf("%s -> %d %s", path, r.StatusCode, r.Body)
			}
			all = append(all, r.Body...)
		}
		add := func(list, ip, near string) { out[list] = append(out[list], ip+" "+near) }
		var live LiveActivity
		read("/activity", &live)
		for _, p := range live.Plays {
			add("now", p.IP, p.Near)
		}
		var page activity.Page
		read("/history", &page)
		for _, r := range page.Items {
			add("history", r.IP, r.Near)
			var g viewingEvents
			read(fmt.Sprintf("/history/%d", r.GroupID), &g)
			for _, s := range g.Items {
				add("sittings", s.IP, s.Near)
			}
		}
		var devices struct{ Items []activity.DeviceEntry }
		read("/activity/devices", &devices)
		for _, d := range devices.Items {
			add("devices", d.LastIP, d.Near)
			var one activity.DeviceDetail
			read(fmt.Sprintf("/activity/devices/%d", d.Device.ID), &one)
			add("device", one.LastIP, one.Near)
			for _, a := range one.Addresses {
				add("addresses", a.IP, a.Near)
			}
		}
		for _, l := range out {
			slices.Sort(l)
		}
		return out, all
	}

	if off, body := near(e.client); bytes.Contains(body, []byte(`"near"`)) || len(off["history"]) != 3 || len(off["now"]) != 1 {
		t.Errorf("while off: %v", off)
	}
	// Read before the lookup was ready, the tracker's own list of devices
	// is kept for a while: it is to stay as it was, and the reply's not.
	e.put(`{"placesEnabled":true}`, http.StatusOK)
	e.until("ready")
	got, body := near(e.client)
	town, region := geoiptest.InTown+" "+geoiptest.Town, geoiptest.InRegion+" "+geoiptest.OtherRegion
	want := map[string][]string{
		"now":       {"192.168.1.20 "},
		"history":   {region, town, town},
		"sittings":  {region, town, town},
		"devices":   {"192.168.1.20 ", town},
		"device":    {"192.168.1.20 ", town},
		"addresses": {region, town, town},
	}
	for list, rows := range want {
		if !slices.Equal(got[list], rows) {
			t.Errorf("%s: %q, want %q", list, got[list], rows)
		}
	}
	noFiner(t, body)

	// A play going on now, from away.
	e.startAt(geoiptest.InTown6, 1, filmItem(5, "Viaduct"), 0, direct)
	if got, _ := near(e.client); !slices.Contains(got["now"], geoiptest.InTown6+" "+geoiptest.Town6) {
		t.Errorf("now: %q", got["now"])
	}
	// A member sees their own viewings' addresses and nothing of where, one
	// going on now included.
	e.startAt(geoiptest.InTown6, e.memberID, filmItem(6, "Quarry"), 0, direct)
	if got, _ := near(e.member); !slices.Contains(got["now"], geoiptest.InTown6+" ") {
		t.Errorf("a member's own play from away isn't in their Now playing: %q", got["now"])
	}
	if got, _ := near(e.client); !slices.Equal(got["now"], []string{"192.168.1.20 ", geoiptest.InTown6 + " " + geoiptest.Town6, geoiptest.InTown6 + " " + geoiptest.Town6}) {
		t.Errorf("an admin's: %q", got["now"])
	}
	for who, header := range map[string][]string{"a member": nil, "an admin seeing the server as them": {viewAsHeader, fmt.Sprint(e.memberID)}} {
		c := e.member
		if header != nil {
			c = e.client
		}
		if got, body := near(c, header...); bytes.Contains(body, []byte(`"near"`)) || header == nil && len(got["history"]) != 2 {
			t.Errorf("%s reads %v", who, got)
		}
	}
	e.put(`{"placesEnabled":false}`, http.StatusOK)
	if _, body := near(e.client); bytes.Contains(body, []byte(`"near"`)) {
		t.Error("near is still said after turning it off")
	}
}

// The browsers on one line have what they are near too, and the list they
// came from is left alone, since it is the next reply's as well.
func TestNearLeavesTheTrackersListAlone(t *testing.T) {
	t.Parallel()
	e := newPlacesEnv(t)
	e.put(`{"placesEnabled":true}`, http.StatusOK)
	e.until("ready")
	n := newNearer(Deps{Places: e.places}, true)
	list := []activity.DeviceEntry{{LastIP: geoiptest.InTown, Network: "remote", Browsers: []activity.DeviceEntry{{LastIP: geoiptest.InTown6, Network: "remote"}, {LastIP: "192.168.1.20", Network: "local"}, {LastIP: "100.101.102.103", Network: "tailnet"}}}}
	got := n.devices(list)
	if got[0].Near != geoiptest.Town || got[0].Browsers[0].Near != geoiptest.Town6 || got[0].Browsers[1].Near != "" || got[0].Browsers[2].Near != "" {
		t.Errorf("filled in as %+v", got)
	}
	if list[0].Near != "" || list[0].Browsers[0].Near != "" {
		t.Errorf("the tracker's list was written to: %+v", list)
	}
	// The server's own public address is a proxy's in front of it, and says
	// nothing of whoever is behind that.
	n.own = func() []netip.Addr { return []netip.Addr{netip.MustParseAddr(geoiptest.InTown)} }
	if got := n.of(geoiptest.InTown, "remote"); got != "" {
		t.Errorf("the server's own address is near %q", got)
	}
	// A reply that has spent its time on this goes without the rest.
	n.until = time.Now().Add(-time.Second)
	if got := n.of(geoiptest.InTown6, "remote"); got != "" {
		t.Errorf("past its time it still looks up %q", got)
	}
	for _, d := range []Deps{{}, {Places: e.places}} {
		if n := newNearer(d, d.Places == nil); n != nil || n.of(geoiptest.InTown, "remote") != "" {
			t.Errorf("near for no admin, or with no lookup: %+v", n)
		}
	}
}

// MaxMind's sign-in is checked before it is kept, and the key is in no reply
// and no line of the log, whatever becomes of it.
func TestMaxMindKeyInSettings(t *testing.T) {
	t.Parallel()
	e := newPlacesEnv(t)
	var said [][]byte
	put := func(body string, status int) Settings {
		t.Helper()
		s, r := e.put(body, status)
		said = append(said, r.Body)
		return s
	}
	signIn := func(id, key string) string {
		return fmt.Sprintf(`{"placesMaxMind":{"accountId":%q,"licenseKey":%q}}`, id, key)
	}
	const wrong = "a-key-that-was-revoked"
	put(signIn(geoiptest.AccountID, wrong), http.StatusUnprocessableEntity)
	put(signIn(geoiptest.AccountID, ""), http.StatusUnprocessableEntity)
	put(signIn("", geoiptest.LicenseKey), http.StatusUnprocessableEntity)
	put(signIn("me@example.com", geoiptest.LicenseKey), http.StatusUnprocessableEntity)
	// Too long, and under a name the settings don't have: the refusal is the
	// document's own, which quotes what was sent for any other operation.
	put(signIn(geoiptest.AccountID, strings.Repeat(geoiptest.LicenseKey, 20)), http.StatusUnprocessableEntity)
	put(fmt.Sprintf(`{"placesMaxMind":{"accountId":"1","licenseKey":"x","key":%q}}`, geoiptest.LicenseKey), http.StatusUnprocessableEntity)
	e.mm.Answer("/GeoLite2-City/download", geoiptest.Status(http.StatusInternalServerError))
	_, r := e.put(signIn(geoiptest.AccountID, geoiptest.LicenseKey), http.StatusServiceUnavailable)
	said = append(said, r.Body)
	// Each of what can go wrong has a status and words of its own.
	for _, c := range []struct {
		answer http.HandlerFunc
		status int
		detail string
	}{
		{geoiptest.Status(http.StatusUnauthorized), http.StatusUnprocessableEntity, "MaxMind refused the Account ID and license key"},
		{geoiptest.Status(http.StatusTooManyRequests), http.StatusTooManyRequests, "MaxMind allows no more requests for now, so the key couldn't be checked and isn't saved; try again later"},
		{geoiptest.Status(http.StatusInternalServerError), http.StatusServiceUnavailable, "the key couldn't be checked, so it isn't saved: MaxMind answered 500 Internal Server Error; try again"},
		{func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }, http.StatusServiceUnavailable, "the key couldn't be checked, so it isn't saved: could not reach MaxMind; try again"},
	} {
		e.mm.Answer("/GeoLite2-City/download", c.answer)
		_, r := e.put(signIn(geoiptest.AccountID, geoiptest.LicenseKey), c.status)
		var problem struct{ Detail string }
		if err := json.Unmarshal(r.Body, &problem); err != nil || problem.Detail != c.detail {
			t.Errorf("%d says %q, want %q", c.status, problem.Detail, c.detail)
		}
		said = append(said, r.Body)
	}
	e.mm.Answer("/GeoLite2-City/download", nil)
	if s := e.until("off"); s.MaxMindKeySet || s.MaxMindAccountID != "" || s.Source != "dbip" {
		t.Errorf("one of them was kept: %+v", s)
	}

	// The key and the switch in one request.
	s := put(fmt.Sprintf(`{"placesEnabled":true,"placesMaxMind":{"accountId":%q,"licenseKey":%q}}`, geoiptest.AccountID, geoiptest.LicenseKey), http.StatusOK)
	if !s.Places.MaxMindKeySet || s.Places.MaxMindAccountID != geoiptest.AccountID || s.Places.Source != "maxmind" || !s.Places.Enabled {
		t.Errorf("with a key: %+v", s.Places)
	}
	e.until("ready")
	p, r := e.place(geoiptest.InTown)
	if p.Source != "maxmind" || p.Place == nil || p.Place.WithinKm != geoiptest.WithinKm || p.Place.TimeZone != geoiptest.TimeZone {
		t.Errorf("from MaxMind's: %s", r.Body)
	}
	noFiner(t, r.Body)
	e.lookup("ready", "maxmind")
	said = append(said, r.Body, e.get(e.client, "/settings", nil).Body)
	if seen := e.mirror.Seen(); len(seen) != 0 {
		t.Errorf("with MaxMind's key it asked %v too", seen)
	}

	s = put(signIn("", ""), http.StatusOK)
	if s.Places.MaxMindKeySet || s.Places.MaxMindAccountID != "" || s.Places.Source != "dbip" {
		t.Errorf("without the key: %+v", s.Places)
	}
	e.until("ready")
	if p, _ := e.place(geoiptest.InTown); p.Source != "dbip" {
		t.Errorf("back at DB-IP's: %+v", p)
	}
	for _, b := range append(said, []byte(e.logged.String())) {
		if bytes.Contains(b, []byte(geoiptest.LicenseKey)) || bytes.Contains(b, []byte(wrong)) {
			t.Errorf("a key is said: %s", b)
		}
	}
	if r := doJSON(t, e.member, http.MethodPut, e.URL+"/api/settings", `{"placesEnabled":false}`, nil); r.StatusCode != http.StatusForbidden {
		t.Errorf("a member turning it off -> %d", r.StatusCode)
	}
}

// A server told never to reach the internet says that it can't.
func TestPlacesWithoutTheInternet(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t)
	put := func(body string, status int) {
		t.Helper()
		if r := doJSON(t, srv.client, http.MethodPut, srv.URL+"/api/settings", body, nil); r.StatusCode != status {
			t.Errorf("%s -> %d %s, want %d", body, r.StatusCode, r.Body, status)
		}
	}
	put(`{"placesEnabled":true}`, http.StatusConflict)
	put(`{"placesEnabled":false}`, http.StatusOK)
	put(`{"placesMaxMind":{"accountId":"1","licenseKey":"x"}}`, http.StatusConflict)
	put(`{"placesMaxMind":{"accountId":"","licenseKey":""}}`, http.StatusOK)
	var s Settings
	doJSON(t, srv.client, http.MethodGet, srv.URL+"/api/settings", "", &s)
	if s.Places == nil || !reflect.DeepEqual(*s.Places, PlacesSettings{Source: "dbip", State: "off"}) {
		t.Errorf("places = %+v", s.Places)
	}
	var p ActivityAddressPlace
	if r := doJSON(t, srv.client, http.MethodGet, srv.URL+"/api/activity/addresses/"+geoiptest.InTown+"/place", "", &p); r.StatusCode != http.StatusOK || p.Lookup != "off" {
		t.Errorf("a place -> %d %+v", r.StatusCode, p)
	}
}

// The settings name the proxies that leave the server without its clients'
// addresses, and why each does: nothing in Activity can, as what came through
// one has no address to open.
func TestSettingsNameTheProxiesThatHideAddresses(t *testing.T) {
	t.Parallel()
	hidden := func(t *testing.T, srv *testEnv) []AddressesHiddenBy {
		t.Helper()
		var s Settings
		if r := doJSON(t, srv.client, http.MethodGet, srv.URL+"/api/settings", "", &s); r.StatusCode != http.StatusOK || s.Places == nil {
			t.Fatalf("the settings -> %d %s", r.StatusCode, r.Body)
		}
		return s.Places.HiddenBy
	}
	// A request the proxy forwards, with the header it names its client in:
	// whoever it is for, the server can't tell.
	through := func(t *testing.T, srv *testEnv, header, value string) {
		t.Helper()
		doJSON(t, srv.client, http.MethodGet, srv.URL+"/api/server", "", nil, header, value)
	}

	t.Run("one that isn't trusted", func(t *testing.T) {
		t.Parallel()
		srv := newTestServer(t)
		if got := hidden(t, srv); got != nil {
			t.Fatalf("with nothing forwarded yet: %+v", got)
		}
		through(t, srv, "X-Forwarded-For", "203.0.113.9")
		through(t, srv, "X-Forwarded-For", "203.0.113.10")
		want := []AddressesHiddenBy{{Proxy: "127.0.0.1", Why: "untrusted"}}
		if got := hidden(t, srv); !slices.Equal(got, want) {
			t.Errorf("hiddenBy = %+v, want %+v", got, want)
		}
		// Saving a setting answers with them too.
		var saved Settings
		if r := doJSON(t, srv.client, http.MethodPut, srv.URL+"/api/settings", `{"placesEnabled":false}`, &saved); r.StatusCode != http.StatusOK || saved.Places == nil || !slices.Equal(saved.Places.HiddenBy, want) {
			t.Fatalf("saving a setting -> %d %s", r.StatusCode, r.Body)
		}
		// A member is told nothing of the server's settings, these included.
		member, _ := securityTestUser(t, srv, "kid")
		if r := doJSON(t, member, http.MethodGet, srv.URL+"/api/settings", "", nil); r.StatusCode != http.StatusForbidden || bytes.Contains(r.Body, []byte("127.0.0.1")) {
			t.Errorf("a member reads the settings -> %d %s", r.StatusCode, r.Body)
		}
	})

	t.Run("one that sends no X-Forwarded-For", func(t *testing.T) {
		t.Parallel()
		srv := newTestServer(t)
		// It names its client in the header nginx's real_ip docs use, which the server doesn't read.
		through(t, srv, "X-Real-Ip", "203.0.113.9")
		want := []AddressesHiddenBy{{Proxy: "127.0.0.1", Why: "no-forwarded-for"}}
		if got := hidden(t, srv); !slices.Equal(got, want) {
			t.Errorf("hiddenBy = %+v, want %+v", got, want)
		}
	})

	t.Run("a trusted one that names nobody", func(t *testing.T) {
		t.Parallel()
		srv := newTestServerWith(t, func(d *Deps) {
			loopback := []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")}
			d.Net = netguard.New(loopback, loopback)
		})
		// It names a client: nothing is hidden.
		through(t, srv, "X-Forwarded-For", "203.0.113.9")
		if got := hidden(t, srv); got != nil {
			t.Fatalf("with every client named: %+v", got)
		}
		through(t, srv, "X-Forwarded-For", "unknown")
		want := []AddressesHiddenBy{{Proxy: "127.0.0.1", Why: "unnamed"}}
		if got := hidden(t, srv); !slices.Equal(got, want) {
			t.Errorf("hiddenBy = %+v, want %+v", got, want)
		}
	})

	t.Run("in the answer to asking for newer databases", func(t *testing.T) {
		t.Parallel()
		e := newPlacesEnv(t)
		e.put(`{"placesEnabled":true}`, http.StatusOK)
		e.until("ready")
		through(t, e.testEnv, "X-Forwarded-For", "203.0.113.9")
		var p PlacesSettings
		want := []AddressesHiddenBy{{Proxy: "127.0.0.1", Why: "untrusted"}}
		if r := doJSON(t, e.client, http.MethodPost, e.URL+"/api/settings/places/fetch", "", &p); r.StatusCode != http.StatusOK || !slices.Equal(p.HiddenBy, want) {
			t.Errorf("asking for newer databases -> %d %s, want hiddenBy %+v", r.StatusCode, r.Body, want)
		}
	})
}
