// Package geoip says roughly where an address on the internet is and which
// network it is registered to, from a database on the server's own disk: no
// address is ever sent anywhere to be looked up.
//
// It is off until an admin turns it on. A place is a town, or the part of a
// large city the database names, and nothing finer. The databases hold
// coordinates and postal codes too, which are more than the server should
// know of a viewer: nothing here reads them, and Place has no field for them.
package geoip

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/netip"
	"os"
	"strings"
	"sync"
	"time"

	"watchmymedia/server/internal/bgwork"
	"watchmymedia/server/internal/memo"
	"watchmymedia/server/internal/settings"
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
	Town        string `json:"town,omitempty" required:"false" doc:"The town, or the part of a large city the database names."`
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
	// ErrWait is the cause of a Failure that is a service saying it has been
	// asked too often.
	ErrWait = errors.New("asked too often")
)

// Options make a Service.
type Options struct {
	Settings *settings.Store
	// Dir is the folder the databases are kept in, which holds nothing
	// else.
	Dir string
	// URL is the folder DB-IP's databases are fetched from. Empty is a
	// server told never to reach the internet, MaxMind included.
	URL string
	// MaxMindURL is where MaxMind's are; empty is MaxMind's own address.
	MaxMindURL string
	// Version is the server's, said to both.
	Version string
	// Free is the space free on the disk that holds a folder; nil asks the
	// disk.
	Free func(dir string) (uint64, error)
	// Now is the clock; nil is the computer's.
	Now func() time.Time
	Log *slog.Logger
}

// Service looks addresses up, and keeps the databases it does so in. A nil
// Service is one that is off for good.
type Service struct {
	opts Options
	wake chan struct{}
	// silence is how long a download may send nothing, and least how long
	// any may take in all (within).
	silence, least time.Duration
	// flush has the disk hold what was written to a file.
	flush func(*os.File) error

	// changes is held through a change of the settings, so each is done
	// with before the next, and work by whatever writes or deletes a file:
	// a check from its start to its end, and the end of a change.
	changes, work sync.Mutex

	// mu guards the rest. A lookup holds it to read, so a database is never
	// closed under one.
	mu sync.RWMutex
	on bool
	account
	kept
	// asked is a check that is to come or under way, and stop ends the one
	// under way. None starts while changing.
	asked, changing bool
	stop            context.CancelFunc
	// open is every file in place, open, by its name, and using the two
	// that answer; nil when no town database is in place.
	open  map[string]*openFile
	using *pair
	// near is what the lists asked for last, for the pair in use.
	near *memo.Map[netip.Addr, string]
}

// account is a MaxMind account's sign-in.
type account struct{ id, key string }

// nearMost is how many addresses near holds: the lists name the same few
// again and again.
const nearMost = 4096

// New makes a service that is off; Load reads what the settings hold.
func New(opts Options) *Service {
	if opts.MaxMindURL == "" {
		opts.MaxMindURL = "https://download.maxmind.com/geoip/databases"
	}
	if opts.Free == nil {
		opts.Free = bgwork.FreeBytes
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Log == nil {
		opts.Log = slog.Default()
	}
	return &Service{opts: opts, wake: make(chan struct{}, 1), silence: time.Minute, least: 15 * time.Minute, flush: (*os.File).Sync,
		open: map[string]*openFile{}, near: memo.NewMap[netip.Addr, string](0, nearMost)}
}

// now is the clock's time without the reading Go adds of a clock that stops
// while the computer sleeps, by which a day would last until it had been
// awake for one.
func (s *Service) now() time.Time { return s.opts.Now().UTC().Truncate(time.Second) }

func (s *Service) available() bool { return s.opts.URL != "" }

// Load reads the settings and opens the databases in place. What shouldn't
// be there is deleted: all of them while the lookup is off.
func (s *Service) Load(ctx context.Context) error {
	s.work.Lock()
	defer s.work.Unlock()
	on, err := s.opts.Settings.Get(ctx, settings.KeyPlacesEnabled, "")
	if err != nil {
		return err
	}
	var a account
	if a.id, err = s.opts.Settings.Get(ctx, settings.KeyPlacesMaxMindAccount, ""); err != nil {
		return err
	}
	if a.key, err = s.opts.Settings.Get(ctx, settings.KeyPlacesMaxMindKey, ""); err != nil {
		return err
	}
	v, err := s.opts.Settings.Get(ctx, settings.KeyPlacesDatabases, "")
	if err != nil {
		return err
	}
	var k kept
	if v != "" && json.Unmarshal([]byte(v), &k) != nil {
		k = kept{} // as if nothing were in place: it is fetched again
	}
	s.mu.Lock()
	s.on, s.account, s.kept = on == "1" && s.available(), a, k
	s.mu.Unlock()
	err = s.settle(ctx)
	s.mu.Lock()
	s.asked = s.on && (s.using == nil || s.dueLocked())
	s.mu.Unlock()
	return err
}

// Close closes the databases, after which no address is known. It waits for
// a check or a change under way, which would go on to use what it closed, so
// end Run's context first.
func (s *Service) Close() {
	s.work.Lock()
	defer s.work.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.using = nil
	for name, f := range s.open {
		_ = f.src.Close()
		delete(s.open, name)
	}
}

// sourceLocked is where the databases are fetched from. mu is held.
func (s *Service) sourceLocked() string {
	if s.key != "" {
		return SourceMaxMind
	}
	return SourceDBIP
}

// stateLocked is whether addresses can be looked up now, and the one place
// that says so. mu is held.
func (s *Service) stateLocked() State {
	switch {
	case !s.on:
		return Off
	case s.using != nil:
		return Ready
	case s.Error != "" && !s.asked:
		return Failed
	}
	return Fetching
}

// Status is how the lookup stands.
func (s *Service) Status() Status {
	if s == nil {
		return Status{Source: SourceDBIP, State: Off}
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	st := Status{Enabled: s.on, Available: s.available(), Source: s.sourceLocked(), State: s.stateLocked(),
		CheckedAt: s.CheckedAt, Error: s.Error, AccountID: s.id, KeySet: s.key != ""}
	if s.using != nil {
		st.DatabaseDate = s.using.town.built
	}
	for _, f := range s.Files {
		st.SizeBytes += f.Size
	}
	return st
}

// Lookup is what a lookup would come to now but for the address: whether
// there is one, and the database that would answer.
func (s *Service) Lookup() Found {
	if s == nil {
		return Found{State: Off}
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.lookupLocked()
}

// lookupLocked is Lookup with mu held.
func (s *Service) lookupLocked() Found {
	found := Found{State: s.stateLocked()}
	if found.State == Ready {
		found.Source = s.using.town.Source
	}
	return found
}

// Find looks an address up in the databases on disk. It makes no request.
func (s *Service) Find(a netip.Addr) Found {
	if s == nil {
		return Found{State: Off}
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	found := s.lookupLocked()
	if found.State == Ready {
		if p := s.findLocked(a); p != (Place{}) {
			found.Place = &p
		}
	}
	return found
}

// Near is where an address is in a word or two, for a list, or "" when it
// isn't known. An address asked for lately isn't read from the disk again.
func (s *Service) Near(a netip.Addr) string {
	if s == nil {
		return ""
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.stateLocked() != Ready {
		return ""
	}
	near, ok := s.near.Get(a)
	if !ok {
		near = s.findLocked(a).Near()
		s.near.Set(a, near)
	}
	return near
}

// findLocked reads what the databases in use have of an address. mu is held
// to read, and using isn't nil.
func (s *Service) findLocked(a netip.Addr) (p Place) {
	for _, f := range []*openFile{s.using.town, s.using.provider} {
		if f == nil {
			continue
		}
		more := p
		if _, err := f.place(a, &more); err != nil {
			// Once for a file: a list would say it for every row.
			f.unread.Do(func() {
				s.opts.Log.Warn("could not read a database of where addresses are", "database", f.Kind, "err", err)
			})
			continue
		}
		p = more
	}
	return p
}

// SetEnabled turns the lookup on, which fetches the databases, or off, which
// deletes them.
func (s *Service) SetEnabled(ctx context.Context, on bool) error {
	if on && (s == nil || !s.available()) {
		return ErrUnavailable
	}
	if s == nil {
		return nil
	}
	stored := ""
	if on {
		stored = "1"
	}
	return s.change(ctx, map[string]string{settings.KeyPlacesEnabled: stored}, func() bool {
		same := s.on == on
		s.on = on
		return !same
	})
}

// SetMaxMind keeps a MaxMind sign-in once MaxMind has taken it, and has the
// databases fetched from there. An empty one forgets the sign-in, deletes
// MaxMind's databases and goes back to DB-IP's.
func (s *Service) SetMaxMind(ctx context.Context, accountID, licenseKey string) error {
	a := account{id: strings.TrimSpace(accountID), key: strings.TrimSpace(licenseKey)}
	if a != (account{}) {
		if s == nil || !s.available() {
			return ErrUnavailable
		}
		if a.key == "" || a.id == "" || strings.Trim(a.id, "0123456789") != "" {
			return ErrSignIn
		}
		if _, err := s.maxMindModified(ctx, a, kindTown); err != nil {
			return err
		}
	}
	if s == nil {
		return nil
	}
	return s.change(ctx, map[string]string{settings.KeyPlacesMaxMindAccount: a.id, settings.KeyPlacesMaxMindKey: a.key}, func() bool {
		same := s.account == a
		s.account = a
		return !same
	})
}

// change stores a change of the settings and makes it so: apply sets it, with
// mu held, and says whether anything changed. The check under way is ended,
// since it was the old settings' own, the files that have no place any more
// are gone when change returns, and another check is asked for.
func (s *Service) change(ctx context.Context, stored map[string]string, apply func() bool) error {
	s.changes.Lock()
	defer s.changes.Unlock()
	if err := s.opts.Settings.SetMany(ctx, stored); err != nil {
		return err
	}
	s.mu.Lock()
	changed := apply()
	s.changing = changed
	if changed && s.stop != nil {
		s.stop()
	}
	s.mu.Unlock()
	if !changed {
		return nil
	}
	// It is stored: whoever asked hanging up doesn't leave it half done.
	ctx = context.WithoutCancel(ctx)
	s.work.Lock()
	defer s.work.Unlock()
	s.mu.Lock()
	s.CheckedAt, s.Error, s.asked, s.changing = time.Time{}, "", s.on, false
	s.mu.Unlock()
	s.wakeUp()
	return s.settle(ctx)
}

// FetchNow has the job ask for a newer database now.
func (s *Service) FetchNow() error {
	if s == nil || !s.available() {
		return ErrUnavailable
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.on {
		return ErrOff
	}
	s.asked = true
	s.wakeUp()
	return nil
}

func (s *Service) wakeUp() {
	select {
	case s.wake <- struct{}{}:
	default: // it is already to wake
	}
}
