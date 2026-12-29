package api

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"slices"
	"sync"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"watchmymedia/server/internal/activity"
	"watchmymedia/server/internal/geoip"
	"watchmymedia/server/internal/netguard"
)

// Roughly where the addresses in Activity are, looked up on this server's own
// disk (internal/geoip). A place is an admin's to see, it is looked up as it
// is read and never kept, and it is a town, or the part of a large city the
// database names, and nothing finer.

func init() {
	// The settings take other services' keys: a refusal quotes no value back,
	// as the AI keys' don't (withoutKeyValues).
	aiKeyOperations["updateSettings"] = true
}

// PlacesSettings is the lookup as Settings shows it.
type PlacesSettings struct {
	Enabled          bool       `json:"enabled" doc:"The server looks up where addresses are (off until an admin turns it on)."`
	Source           string     `json:"source" enum:"dbip,maxmind" doc:"Where the databases are fetched from: maxmind while a MaxMind key is kept, else dbip."`
	State            string     `json:"state" enum:"off,fetching,ready,failed" doc:"off; fetching, with no database yet and one on its way; ready, with a database in place, whatever became of the newest check; or failed, with none in place because it couldn't be fetched."`
	DatabaseDate     *time.Time `json:"databaseDate,omitempty" required:"false" doc:"When the town database in use was built, by its own account."`
	CheckedAt        *time.Time `json:"checkedAt,omitempty" required:"false" doc:"When the server last asked for a newer database."`
	SizeBytes        int64      `json:"sizeBytes,omitempty" required:"false" doc:"What the databases take on disk."`
	Error            string     `json:"error,omitempty" required:"false" doc:"Why the last check or fetch failed, in plain words; absent when it didn't. The last good database stays in place."`
	Available        bool       `json:"available" doc:"False on a server told never to reach the internet (updates.enabled or places.url in its configuration), where the lookup can't be turned on."`
	MaxMindAccountID string     `json:"maxmindAccountId,omitempty" required:"false" doc:"The MaxMind Account ID kept with a license key."`
	MaxMindKeySet    bool       `json:"maxmindKeySet" doc:"A MaxMind license key is kept. The key itself is in no reply."`
	// HiddenBy tells an admin why Activity has no address for the people a
	// proxy brings: nothing else does, since such a play has none to open.
	HiddenBy []AddressesHiddenBy `json:"hiddenBy,omitempty" required:"false" doc:"The proxies in front of this server that have left it without a client's address since it started. What comes through one is kept with no address, so Activity has none to show or to look up for it. Absent when there is none."`
}

// AddressesHiddenBy is a proxy whose clients the server has no address for.
type AddressesHiddenBy struct {
	Proxy string `json:"proxy" doc:"The proxy's own address, as the server sees it."`
	Why   string `json:"why" enum:"untrusted,no-forwarded-for,unnamed" doc:"untrusted: the proxy is not in network.trusted_proxies, so the server does not believe what it says of its clients. no-forwarded-for: it is not trusted either, and has forwarded a request with no client in X-Forwarded-For, the only header the server reads one from; listed as trusted as it is, everyone it forwards would count as the proxy's own machine. unnamed: it is trusted, and its X-Forwarded-For named no client."`
}

// hiddenBy is the proxies that leave the server without its clients'
// addresses, as the settings say them.
func hiddenBy(g *netguard.Guard) []AddressesHiddenBy {
	var out []AddressesHiddenBy
	for _, h := range g.Hiding() {
		why := "untrusted"
		switch {
		case h.Unnamed:
			why = "unnamed"
		case h.NoForwardedFor:
			why = "no-forwarded-for"
		}
		out = append(out, AddressesHiddenBy{Proxy: h.Proxy.String(), Why: why})
	}
	return out
}

// PlacesMaxMindUpdate is a MaxMind sign-in, or with both empty the end of it.
type PlacesMaxMindUpdate struct {
	AccountID  string `json:"accountId" maxLength:"20" doc:"The MaxMind Account ID, a number."`
	LicenseKey string `json:"licenseKey" maxLength:"200" doc:"A license key of that account. Write-only."`
}

type PlacesSettingsOutput struct{ Body PlacesSettings }

// ActivityPlaces is whether addresses can be looked up now, and from what.
type ActivityPlaces struct {
	Lookup string `json:"lookup" enum:"off,fetching,ready,failed" doc:"Whether addresses can be looked up now, as Settings' places.state says."`
	Source string `json:"source,omitempty" required:"false" enum:"dbip,maxmind" doc:"The database in use, when ready, whose credit goes with the place."`
}

type ActivityPlacesOutput struct{ Body ActivityPlaces }

func activityPlaces(f geoip.Found) ActivityPlaces {
	return ActivityPlaces{Lookup: string(f.State), Source: f.Source}
}

// ActivityAddressPlace is roughly where an address is.
type ActivityAddressPlace struct {
	IP      string `json:"ip"`
	Network string `json:"network" enum:"local,tailnet,remote" doc:"local (at home), tailnet or remote, as getActivityAddress says."`
	// Own tells an admin that a proxy hides the viewers.
	Own bool `json:"own,omitempty" required:"false" doc:"The address is this server's own: loopback or one of its interfaces. Plays from elsewhere that have it came through a proxy that isn't passing viewers' addresses on."`
	ActivityPlaces
	Place *geoip.Place `json:"place,omitempty" required:"false" doc:"Roughly where the address is: a town, or the part of a large city the database names, and nothing finer. Absent unless ready, for an address at home, on the tailnet or the server's own, and for one the database doesn't know."`
}

type ActivityAddressPlaceOutput struct{ Body ActivityAddressPlace }

func registerPlaces(h huma.API, deps Deps) {
	huma.Register(h, huma.Operation{
		OperationID: "getActivityAddressPlace",
		Method:      http.MethodGet,
		Path:        Prefix + "/activity/addresses/{address}/place",
		Summary:     "Roughly where an address is, and whose network it is on (admin)",
		Description: "Looked up in a database on the server's own disk: the address is sent nowhere. Any address is answered, whether or not anything played from it.",
		Tags:        []string{"activity"},
	}, func(ctx context.Context, in *AddressInput) (*ActivityAddressPlaceOutput, error) {
		if err := readsAsAdmin(ctx); err != nil {
			return nil, err
		}
		ip, err := in.addr()
		if err != nil {
			return nil, err
		}
		ip = ip.Unmap()
		out := &ActivityAddressPlaceOutput{Body: ActivityAddressPlace{IP: ip.String(), Network: netguard.Classify(ip), Own: ownAddress(ip)}}
		if out.Body.Network != netguard.NetRemote || out.Body.Own {
			out.Body.Lookup = string(deps.Places.Lookup().State)
			return out, nil
		}
		found := deps.Places.Find(ip)
		out.Body.ActivityPlaces, out.Body.Place = activityPlaces(found), found.Place
		return out, nil
	})

	huma.Register(h, huma.Operation{
		OperationID: "getActivityPlaces",
		Method:      http.MethodGet,
		Path:        Prefix + "/activity/places",
		Summary:     "Whether addresses can be looked up now, and from which database (admin)",
		Description: "For the credit a page with near on it owes the database. No address is looked up.",
		Tags:        []string{"activity"},
	}, func(ctx context.Context, _ *struct{}) (*ActivityPlacesOutput, error) {
		if err := readsAsAdmin(ctx); err != nil {
			return nil, err
		}
		return &ActivityPlacesOutput{Body: activityPlaces(deps.Places.Lookup())}, nil
	})

	huma.Register(h, adminOp(h, huma.Operation{
		OperationID: "fetchPlaces",
		Method:      http.MethodPost,
		Path:        Prefix + "/settings/places/fetch",
		Summary:     "Ask for a newer database of where addresses are, now (admin)",
		Description: "The check runs in the background, and a database is fetched only when there is a newer one; read the settings again for how it went. 409 while the lookup is off.",
		Tags:        []string{"settings"},
	}), func(context.Context, *struct{}) (*PlacesSettingsOutput, error) {
		if err := placesError(deps.Places.FetchNow()); err != nil {
			return nil, err
		}
		return &PlacesSettingsOutput{Body: *placesSettings(deps)}, nil
	})
}

// ownAddress reports whether a is this machine's own.
func ownAddress(a netip.Addr) bool {
	return a.IsLoopback() || slices.Contains(interfaceAddrs(), a.WithZone(""))
}

// nearWithin is how long one reply may spend on looking up what its
// addresses are near: a list is worth more than the towns in it, and a slow
// disk that hasn't read the database lately may take a tenth of a second for
// each address. The ones left out are there the next time it is asked for.
const nearWithin = time.Second

// nearer says what the addresses of one reply are near. A nil one says
// nothing and costs nothing: whoever asks isn't an admin, or the lookup isn't
// ready.
type nearer struct {
	places *geoip.Service
	own    func() []netip.Addr
	until  time.Time
}

func newNearer(deps Deps, admin bool) *nearer {
	if !admin || deps.Places.Lookup().State != geoip.Ready {
		return nil
	}
	return &nearer{places: deps.Places, own: sync.OnceValue(interfaceAddrs), until: time.Now().Add(nearWithin)}
}

// of is the town, or what is known of where it is, that an address away from
// home is near; "" for any other and for the server's own.
func (n *nearer) of(ip, network string) string {
	if n == nil || network != netguard.NetRemote || time.Now().After(n.until) {
		return ""
	}
	a, err := netip.ParseAddr(ip)
	if err != nil || slices.Contains(n.own(), a.Unmap()) {
		return ""
	}
	return n.places.Near(a.Unmap())
}

func (n *nearer) history(rows []activity.HistoryRow) {
	if n == nil {
		return
	}
	for i := range rows {
		rows[i].Near = n.of(rows[i].IP, rows[i].Network)
	}
}

// devices is the entries with what they are near. The tracker keeps the
// list it gave out for the next who asks, so it is a copy that is filled in.
func (n *nearer) devices(entries []activity.DeviceEntry) []activity.DeviceEntry {
	if n == nil || entries == nil {
		return entries
	}
	entries = slices.Clone(entries)
	for i := range entries {
		e := &entries[i]
		e.Near, e.Browsers = n.of(e.LastIP, e.Network), n.devices(e.Browsers)
	}
	return entries
}

func placesSettings(deps Deps) *PlacesSettings {
	s := deps.Places.Status()
	when := func(t time.Time) *time.Time {
		if t.IsZero() {
			return nil
		}
		return new(t.UTC())
	}
	return &PlacesSettings{Enabled: s.Enabled, Source: s.Source, State: string(s.State), DatabaseDate: when(s.DatabaseDate), CheckedAt: when(s.CheckedAt),
		SizeBytes: s.SizeBytes, Error: s.Error, Available: s.Available, MaxMindAccountID: s.AccountID, MaxMindKeySet: s.KeySet,
		HiddenBy: hiddenBy(deps.Net)}
}

// savePlacesMaxMind keeps a MaxMind sign-in MaxMind has taken, or forgets the
// one there is.
func savePlacesMaxMind(ctx context.Context, deps Deps, in PlacesMaxMindUpdate) error {
	err := deps.Places.SetMaxMind(ctx, in.AccountID, in.LicenseKey)
	if f, ok := errors.AsType[*geoip.Failure](err); ok {
		// Not the key's fault: nothing is saved, and trying again may work.
		deps.Log.WarnContext(ctx, "could not check a MaxMind license key", "err", f, "cause", f.Unwrap())
		if errors.Is(f, geoip.ErrWait) {
			return otherService("MaxMind", huma.Error429TooManyRequests("MaxMind allows no more requests for now, so the key couldn't be checked and isn't saved; try again later"))
		}
		return otherService("MaxMind", huma.Error503ServiceUnavailable("the key couldn't be checked, so it isn't saved: "+f.Error()+"; try again"))
	}
	return placesError(err)
}

// placesError is what a change the lookup refuses is answered with; any
// other error stays as it is.
func placesError(err error) error {
	switch {
	case errors.Is(err, geoip.ErrUnavailable), errors.Is(err, geoip.ErrOff):
		return huma.Error409Conflict(err.Error())
	case errors.Is(err, geoip.ErrSignIn), errors.Is(err, geoip.ErrRefused):
		return huma.Error422UnprocessableEntity(err.Error())
	}
	return err
}
