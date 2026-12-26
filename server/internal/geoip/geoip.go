// Package geoip says roughly where an address on the internet is, to the
// town, and which network it is registered to, from a database on the
// server's own disk: no address is ever sent anywhere to be looked up.
//
// It is off until an admin turns it on. The databases hold coordinates and
// postal codes too, which are finer than anything the server should know of
// a viewer: nothing here reads them, and Place has no field for them.
package geoip

import (
	"context"
	"errors"
	"net/netip"
	"time"
)

// Where the databases come from.
const (
	// SourceDBIP is DB-IP's free databases, from the copy on
	// downloads.watchmy.media: no account and no key.
	SourceDBIP = "dbip"
	// SourceMaxMind is MaxMind's GeoLite2, fetched from MaxMind with the
	// admin's own account.
	SourceMaxMind = "maxmind"
)

// State is whether addresses can be looked up now.
type State string

const (
	// Off is the lookup not turned on, or a server told never to reach the
	// internet.
	Off State = "off"
	// Fetching is on, with no database in place yet and one on its way.
	Fetching State = "fetching"
	// Ready is on with a database in place, whatever became of the newest
	// check for a newer one.
	Ready State = "ready"
	// Failed is on with no database in place, because it couldn't be
	// fetched.
	Failed State = "failed"
)

// Place is roughly where an address is and whose network it is on. Each part
// is there only when the database has it.
type Place struct {
	Town        string `json:"town,omitempty" required:"false"`
	Region      string `json:"region,omitempty" required:"false" doc:"The state, county or province, as the database has it."`
	Country     string `json:"country,omitempty" required:"false"`
	CountryCode string `json:"countryCode,omitempty" required:"false" example:"GB" doc:"The country's two letters (ISO 3166-1)."`
	Provider    string `json:"provider,omitempty" required:"false" doc:"Who the address's network is registered to, as a rule the internet provider."`
	WithinKm    int    `json:"withinKm,omitempty" required:"false" doc:"How far from the town the address may be, in kilometers. MaxMind's database only."`
	TimeZone    string `json:"timeZone,omitempty" required:"false" example:"Europe/London" doc:"The time zone there, by its IANA name. MaxMind's database only."`
}

// Near is the place in a word or two, for a list: the town, else the region,
// else the country.
func (p Place) Near() string {
	switch {
	case p.Town != "":
		return p.Town
	case p.Region != "":
		return p.Region
	}
	return p.Country
}

// Status is the lookup as Settings shows it.
type Status struct {
	Enabled bool
	// Available is false on a server told never to reach the internet,
	// which can't fetch a database.
	Available bool
	// Source is where the databases are fetched from.
	Source string
	State  State
	// DatabaseDate is when the town database in use was built, by its own
	// account, and CheckedAt when a newer one was last asked for; zero when
	// there is none and it never was.
	DatabaseDate, CheckedAt time.Time
	// SizeBytes is what the databases take on disk.
	SizeBytes int64
	// Error is why the newest check or fetch failed, in plain words; empty
	// when it didn't.
	Error string
	// AccountID is the MaxMind account whose key is kept. The key itself is
	// never given out.
	AccountID string
	KeySet    bool
}

// Found is what a lookup came to.
type Found struct {
	State State
	// Source is the database in use, when Ready.
	Source string
	// Place is nil when the database doesn't know the address, or there is
	// none to ask.
	Place *Place
}

// Service looks addresses up. A nil Service is one that is off for good.
type Service struct{}

// Status is how the lookup stands.
func (s *Service) Status() Status {
	return Status{Source: SourceDBIP, State: Off}
}

// Find looks an address up in the database on disk. It makes no request.
func (s *Service) Find(netip.Addr) Found {
	return Found{State: Off}
}

// What a change of the settings or a fetch is refused for.
var (
	// ErrUnavailable is a server told never to reach the internet.
	ErrUnavailable = errors.New("this server is told never to reach the internet, so it can't fetch the databases")
	// ErrOff is asking for a fetch while the lookup is off.
	ErrOff = errors.New("looking up where addresses are is off")
	// ErrSignIn is a MaxMind sign-in that can't be one.
	ErrSignIn = errors.New("enter both a MaxMind Account ID, which is a number, and a license key")
	// ErrRefused is MaxMind turning the sign-in down.
	ErrRefused = errors.New("MaxMind refused the Account ID and license key")
)

// SetEnabled turns the lookup on, which fetches the databases, or off, which
// deletes them.
func (s *Service) SetEnabled(_ context.Context, on bool) error {
	if on {
		return ErrUnavailable
	}
	return nil
}

// SetMaxMind keeps a MaxMind sign-in once MaxMind has taken it, and has the
// databases fetched from there. An empty one forgets the sign-in, deletes
// MaxMind's databases and goes back to DB-IP's.
func (s *Service) SetMaxMind(_ context.Context, accountID, licenseKey string) error {
	if accountID == "" && licenseKey == "" {
		return nil
	}
	return ErrUnavailable
}

// FetchNow has the job ask for a newer database now.
func (s *Service) FetchNow() error { return ErrUnavailable }
