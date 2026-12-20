package auth

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/netguard"
	"watchmymedia/server/internal/passkey"
)

// MaxPasskeys is how many passkeys one account can hold.
const MaxPasskeys = 10

// maxPasskeyName is the longest a passkey's name may be, in characters.
const maxPasskeyName = 64

// clipRunes trims s and cuts it to at most n characters.
func clipRunes(s string, n int) string {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return strings.TrimSpace(string([]rune(s)[:n]))
}

const (
	// maxCeremonies is how many passkey ceremonies wait for a reply at
	// once in each pool: sign-ins, which anyone may start, and those of
	// people signed in (adding a passkey, confirming it's you), one of each
	// kind per sign-in. A full pool drops its oldest rather than refusing,
	// so filling it delays others' passkeys by a retry at most.
	maxCeremonies = 2000
	maxSiteCache  = 64 // sites whose "has passkeys" answer is kept
)

var (
	ErrPasskeysOff  = errors.New("passkeys are turned off on this server")
	ErrPasskeyLimit = fmt.Errorf("an account can hold %d passkeys; remove one to add another", MaxPasskeys)
	ErrNoPasskey    = errors.New("passkey not found")
	// ErrUnknownPasskey is ErrInvalidCredentials for a reply naming a
	// passkey this server has none of at the site: the one refusal after
	// which the browser may tell the password manager to forget it. Any
	// other reply that doesn't sign in (a bad signature, another account's
	// handle, another origin) is a known passkey refused, which must not
	// be forgotten.
	ErrUnknownPasskey = fmt.Errorf("%w: no passkey with that credential at this site", ErrInvalidCredentials)
	ErrPasskeyTaken   = errors.New("this passkey is already on an account here")
	// ErrCeremonyGone is a reply to options that ran out, were answered
	// already or were for something else.
	ErrCeremonyGone = errors.New("that took too long; try again")
	// ErrConfirmFirst is adding a passkey without having confirmed who you
	// are on this sign-in in the last ten minutes.
	ErrConfirmFirst = errors.New("confirm it's you first")
	// ErrBrowserOnly is a device's token managing passkeys: a new way in
	// is added, renamed and removed only from a browser signed in with the
	// whole account (browserOnly).
	ErrBrowserOnly = errors.New("passkeys are added and removed in a browser")
)

// startPolicy bounds how many passkey ceremonies one address may start:
// 60 in ten minutes (the limiter locks once the free ones are used up).
// Every visit to the sign-in page starts one, for the name field's
// autofill, so a household behind one address needs room.
var startPolicy = policy{free: 59, window: 10 * time.Minute}

type ceremonyKind int

const (
	ceremonySignIn ceremonyKind = iota + 1
	ceremonyAdd
	ceremonyConfirm
	// A restore key's enrolment and sign-in (restorekeys.go) wait in the
	// same pools: their challenge is in restore, and their site is none.
	ceremonyRestoreEnrol
	ceremonyRestoreSignIn
)

// ceremony is a set of options waiting for the browser's reply. Each works
// once, for what it was given for, at the site it was given at, and for a
// signed-in person's own sign-in.
type ceremony struct {
	kind     ceremonyKind
	site     passkey.Site
	userID   int64
	signInID string
	data     passkey.Ceremony
	restore  []byte
	expires  time.Time
	seq      uint64 // order of putting, as the clock can't tell on Windows
}

type passkeys struct {
	off    bool
	rp     passkey.RP
	starts clientLimit
	mu     sync.Mutex
	// pending holds every ceremony by its id; bySignIn names the one each
	// sign-in has waiting of each kind.
	pending  map[string]ceremony
	bySignIn map[signInCeremony]string
	seq      uint64
	sites    map[string]bool
	// sitesGen counts forgetSites, so a lookup that overlapped one keeps
	// its answer to itself (SiteHasPasskeys).
	sitesGen uint64
	// looked, for tests, runs between a lookup's query and its keeping.
	looked func()
}

// signInCeremony is one sign-in's ceremony of one kind.
type signInCeremony struct {
	signInID string
	kind     ceremonyKind
}

func newPasskeys() passkeys {
	return passkeys{starts: newClientLimit(startPolicy), pending: map[string]ceremony{}, bySignIn: map[signInCeremony]string{}, sites: map[string]bool{}}
}

// SetPasskeysOff turns passkeys off (config's auth.passkeys.disabled):
// signing in, adding one and confirming with one are refused, and the
// server says it has none. Listing, renaming and removing them still
// work, and nothing is deleted: they work again when turned back on.
func (s *Service) SetPasskeysOff(off bool) { s.pk.off = off }

// PasskeysOn reports whether passkeys are on.
func (s *Service) PasskeysOn() bool { return !s.pk.off }

// PasskeyUse is what a passkey sign-in or confirmation used, for the log.
type PasskeyUse struct {
	Name            string
	CounterWentBack bool
}

// Passkey is one of a person's passkeys as their Settings list it.
type Passkey struct {
	ID string `json:"id" doc:"Names the passkey in renamePasskey and removePasskey."`
	// CredentialID is public: browsers send it with every sign-in. The page
	// passes it to signalUnknownCredential when the passkey is removed, so
	// the password manager can drop its copy.
	CredentialID string     `json:"credentialId" doc:"The passkey's credential ID, base64url, as the browser knows it."`
	Name         string     `json:"name"`
	Site         string     `json:"site" doc:"The host name it was made at. It works there only."`
	Here         bool       `json:"here" doc:"It works at the address this request came to."`
	Synced       bool       `json:"synced" doc:"A password manager keeps it and can copy it to the person's other devices; false for one kept on a single device, such as a security key."`
	CreatedAt    time.Time  `json:"createdAt"`
	LastUsedAt   *time.Time `json:"lastUsedAt,omitempty" required:"false"`
}

// PasskeyFrom is p as it is listed for a request to host.
func PasskeyFrom(p db.Passkey, host string) Passkey {
	out := Passkey{
		ID: p.PublicID, CredentialID: base64.RawURLEncoding.EncodeToString(p.CredentialID), Name: p.Name, Site: p.RpID,
		Here: p.RpID == passkey.HostName(host), Synced: p.BackupEligible == 1, CreatedAt: db.ParseTime(p.CreatedAt),
	}
	if p.LastUsedAt != nil {
		t := db.ParseTime(*p.LastUsedAt)
		out.LastUsedAt = &t
	}
	return out
}

// SiteHasPasskeys reports whether anyone has a passkey for the site a
// request's Host names. It is asked on every server probe and auth status,
// so the answer is kept until a passkey is added or removed.
func (s *Service) SiteHasPasskeys(ctx context.Context, host string) bool {
	id := passkey.HostName(host)
	if s.pk.off || id == "" {
		return false
	}
	s.pk.mu.Lock()
	has, ok := s.pk.sites[id]
	gen, looked := s.pk.sitesGen, s.pk.looked
	s.pk.mu.Unlock()
	if ok {
		return has
	}
	has, err := s.q.SiteHasPasskeys(ctx, id)
	if err != nil {
		return false // not kept, so the next request asks again
	}
	if looked != nil {
		looked()
	}
	s.pk.mu.Lock()
	defer s.pk.mu.Unlock()
	// A passkey added or removed since the query began may not be in its
	// answer: keeping it would say "none" until the next change, and the
	// sign-in page wouldn't offer the first passkey made at a site.
	if s.pk.sitesGen != gen {
		return has
	}
	// Host is whatever the client sent, so the names kept are bounded.
	if len(s.pk.sites) >= maxSiteCache {
		clear(s.pk.sites)
	}
	s.pk.sites[id] = has
	return has
}

func (s *Service) forgetSites() {
	s.pk.mu.Lock()
	defer s.pk.mu.Unlock()
	clear(s.pk.sites)
	s.pk.sitesGen++
}

// PasskeysHere counts a person's passkeys made for the site host names.
func (s *Service) PasskeysHere(ctx context.Context, userID int64, host string) (int64, error) {
	id := passkey.HostName(host)
	if s.pk.off || id == "" {
		return 0, nil
	}
	return s.q.CountUserPasskeysForSite(ctx, db.CountUserPasskeysForSiteParams{UserID: userID, RpID: id})
}

// Passkeys lists all of a person's passkeys, at every site.
func (s *Service) Passkeys(ctx context.Context, userID int64) ([]db.Passkey, error) {
	return s.q.ListUserPasskeys(ctx, userID)
}

// site is the site of a ceremony from the browser's Origin. A localhost
// site is the server's own machine only: browsers let any page at
// http://localhost use passkeys for it, so a request from elsewhere naming
// it is not one a browser on this machine made.
func (s *Service) site(ctx context.Context, origin string) (passkey.Site, error) {
	if s.pk.off {
		return passkey.Site{}, ErrPasskeysOff
	}
	site, err := passkey.SiteFromOrigin(origin)
	if err != nil {
		return passkey.Site{}, err
	}
	if info, _ := netguard.From(ctx); site.Localhost() && !info.Loopback() {
		return passkey.Site{}, passkey.ErrSite
	}
	return site, nil
}

// startAllowed counts a ceremony against the client (limitKeys), and
// refuses it while the client has started too many or failed too many
// sign-ins.
func (s *Service) startAllowed(ctx context.Context) error {
	k := limitKeys(ctx)
	if d := s.addrLimit.wait(k); d > 0 {
		return &ThrottledError{RetryAfter: d}
	}
	if d := s.pk.starts.wait(k); d > 0 {
		return &ThrottledError{RetryAfter: d, What: "passkey attempts from this address"}
	}
	s.pk.starts.fail(k)
	return nil
}

// failed counts a reply that didn't sign in against the client, as a wrong
// password does.
func (s *Service) failed(ctx context.Context) {
	s.addrLimit.fail(limitKeys(ctx))
}

// putCeremony keeps c until its reply comes or it runs out, and returns
// its id. A sign-in's ceremony replaces that sign-in's older one of the same
// kind. Sign-ins anyone may start fill one pool and those of people
// signed in another, so strangers starting sign-ins can't stop the owner
// confirming or adding a passkey; a full pool drops its oldest. Before,
// 2,000 starts from anywhere refused every passkey ceremony on the server
// for their five minutes (the review of 2026-11-29).
func (s *Service) putCeremony(c ceremony) (string, error) {
	id, err := newToken()
	if err != nil {
		return "", err
	}
	now := time.Now()
	s.pk.mu.Lock()
	defer s.pk.mu.Unlock()
	for k, x := range s.pk.pending {
		if !now.Before(x.expires) {
			s.dropCeremonyLocked(k, x)
		}
	}
	signedIn := c.signInID != ""
	key := signInCeremony{c.signInID, c.kind}
	if old, ok := s.pk.bySignIn[key]; signedIn && ok {
		s.dropCeremonyLocked(old, s.pk.pending[old])
	}
	inPool := len(s.pk.bySignIn)
	if !signedIn {
		inPool = len(s.pk.pending) - inPool
	}
	if inPool >= maxCeremonies {
		s.dropOldestLocked(signedIn)
	}
	s.pk.seq++
	c.expires, c.seq = now.Add(passkey.Timeout), s.pk.seq
	s.pk.pending[id] = c
	if signedIn {
		s.pk.bySignIn[key] = id
	}
	return id, nil
}

// dropOldestLocked forgets the oldest ceremony in one pool. Called with
// pk.mu held.
func (s *Service) dropOldestLocked(signedIn bool) {
	var oldest string
	for k, x := range s.pk.pending {
		if (x.signInID != "") != signedIn {
			continue
		}
		if oldest == "" || x.seq < s.pk.pending[oldest].seq {
			oldest = k
		}
	}
	if oldest != "" {
		s.dropCeremonyLocked(oldest, s.pk.pending[oldest])
	}
}

// dropCeremonyLocked forgets the ceremony id, c. Called with pk.mu held.
func (s *Service) dropCeremonyLocked(id string, c ceremony) {
	delete(s.pk.pending, id)
	if key := (signInCeremony{c.signInID, c.kind}); c.signInID != "" && s.pk.bySignIn[key] == id {
		delete(s.pk.bySignIn, key)
	}
}

// takeCeremony returns the ceremony id names and forgets it, whatever the
// reply turns out to be: options are answered once.
func (s *Service) takeCeremony(id string, kind ceremonyKind, site passkey.Site, u *User) (ceremony, error) {
	s.pk.mu.Lock()
	c, ok := s.pk.pending[id]
	s.dropCeremonyLocked(id, c)
	s.pk.mu.Unlock()
	if !ok || !time.Now().Before(c.expires) || c.kind != kind || c.site != site {
		return ceremony{}, ErrCeremonyGone
	}
	if u != nil && (c.userID != u.ID || c.signInID != u.SignInID) {
		return ceremony{}, ErrCeremonyGone
	}
	return c, nil
}

// account is the person as the library needs them, with their passkeys at
// site's host name, or, with sameOrigin, only those made at site's own
// origin (scheme, host and port), the ones that may answer for it. Their
// handle is made the first time they need one.
func (s *Service) account(ctx context.Context, userID int64, site passkey.Site, sameOrigin bool) (passkey.Account, error) {
	row, err := s.q.GetUser(ctx, userID)
	if err != nil {
		return passkey.Account{}, err
	}
	handle, err := s.q.GetPasskeyHandle(ctx, userID)
	if errors.Is(err, sql.ErrNoRows) {
		h := make([]byte, 32)
		if _, err := rand.Read(h); err != nil {
			return passkey.Account{}, err
		}
		// Of two at once, the first one kept is read back.
		if err := s.q.CreatePasskeyHandle(ctx, db.CreatePasskeyHandleParams{UserID: userID, Handle: h}); err != nil {
			return passkey.Account{}, err
		}
		handle, err = s.q.GetPasskeyHandle(ctx, userID)
	}
	if err != nil {
		return passkey.Account{}, err
	}
	keys, err := s.q.ListUserPasskeysForSite(ctx, db.ListUserPasskeysForSiteParams{UserID: userID, RpID: site.ID})
	if err != nil {
		return passkey.Account{}, err
	}
	if sameOrigin {
		keys = slices.DeleteFunc(keys, func(p db.Passkey) bool { return p.Origin != site.Origin })
	}
	return passkey.Account{Handle: handle, Name: row.Name, Passkeys: keys}, nil
}

// StartPasskeySignIn gives a browser the options for signing in with a
// passkey made at the site it is on. They are the same for every visitor.
func (s *Service) StartPasskeySignIn(ctx context.Context, origin string) (string, json.RawMessage, error) {
	site, err := s.site(ctx, origin)
	if err != nil {
		return "", nil, err
	}
	if err := s.startAllowed(ctx); err != nil {
		return "", nil, err
	}
	opts, data, err := s.pk.rp.BeginSignIn(site)
	if err != nil {
		return "", nil, err
	}
	id, err := s.putCeremony(ceremony{kind: ceremonySignIn, site: site, data: data})
	return id, opts, err
}

// FinishPasskeySignIn checks the browser's reply and signs it in, as a
// password sign-in does. A reply that doesn't sign in is
// ErrInvalidCredentials, whatever the reason, and counts against the
// client's address.
func (s *Service) FinishPasskeySignIn(ctx context.Context, origin, id string, reply []byte, c Client) (User, Grant, PasskeyUse, error) {
	site, err := s.site(ctx, origin)
	if err != nil {
		return User{}, Grant{}, PasskeyUse{}, err
	}
	cer, err := s.takeCeremony(id, ceremonySignIn, site, nil)
	if err != nil {
		return User{}, Grant{}, PasskeyUse{}, err
	}
	if d := s.addrLimit.wait(limitKeys(ctx)); d > 0 {
		return User{}, Grant{}, PasskeyUse{}, &ThrottledError{RetryAfter: d}
	}
	var key db.Passkey
	// dbErr is a database error looking the passkey up, which is the
	// server's, not the reply's: it is returned as it is (a 500), not
	// counted against the client, as validateSessionHash does for sessions.
	var dbErr error
	lookupFailed := func(err error) error {
		if !errors.Is(err, sql.ErrNoRows) {
			dbErr = err
		}
		return ErrInvalidCredentials
	}
	unknown := false // no passkey with the reply's credential at this site
	_, used, err := s.pk.rp.FinishSignIn(site, cer.data, reply, func(credID, handle []byte) (passkey.Account, error) {
		p, err := s.q.GetPasskeyByCredential(ctx, credID)
		if errors.Is(err, sql.ErrNoRows) || err == nil && p.RpID != site.ID {
			unknown = true
			return passkey.Account{}, ErrUnknownPasskey
		}
		if err != nil {
			return passkey.Account{}, lookupFailed(err)
		}
		// A passkey belongs to the host name, so the browser offers it on
		// every port there; it answers only for the address it was made at,
		// port included. One made at https://media.example.com signed in,
		// confirmed and changed the password from a page at :8443 (the
		// review of 2026-11-29).
		if p.Origin != site.Origin {
			return passkey.Account{}, ErrInvalidCredentials
		}
		u, err := s.q.GetUser(ctx, p.UserID)
		if err != nil {
			return passkey.Account{}, lookupFailed(err)
		}
		h, err := s.q.GetPasskeyHandle(ctx, p.UserID)
		if err != nil {
			return passkey.Account{}, lookupFailed(err)
		}
		if !bytes.Equal(h, handle) {
			return passkey.Account{}, ErrInvalidCredentials
		}
		key = p
		return passkey.Account{Handle: h, Name: u.Name, Passkeys: []db.Passkey{p}}, nil
	})
	if dbErr != nil {
		return User{}, Grant{}, PasskeyUse{}, dbErr
	}
	if err != nil {
		s.failed(ctx)
		if unknown {
			return User{}, Grant{}, PasskeyUse{}, fmt.Errorf("%w: %w", ErrUnknownPasskey, err)
		}
		return User{}, Grant{}, PasskeyUse{}, fmt.Errorf("%w: %w", ErrInvalidCredentials, err)
	}
	// Removing the passkey, a password reset that removes it, or deleting
	// the account happen under grantMu. Whichever came first wins.
	s.grantMu.Lock()
	defer s.grantMu.Unlock()
	row, err := s.q.GetUser(ctx, key.UserID)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, Grant{}, PasskeyUse{}, ErrInvalidCredentials
	}
	if err != nil {
		return User{}, Grant{}, PasskeyUse{}, err
	}
	if c.ForApproval != "" && row.IsAdmin != 1 {
		return User{}, Grant{}, PasskeyUse{}, ErrApprovalNeedsAdmin
	}
	if err := s.usePasskey(ctx, key, used); err != nil {
		return User{}, Grant{}, PasskeyUse{}, err
	}
	c.Kind = KindBrowser
	g, err := s.CreateSession(ctx, row.ID, c)
	if err != nil {
		return User{}, Grant{}, PasskeyUse{}, err
	}
	return userFromDB(row), g, PasskeyUse{Name: key.Name, CounterWentBack: used.CounterWentBack}, nil
}

// usePasskey records a sign-in or confirmation with key, and fails when
// key was removed since it was looked up.
func (s *Service) usePasskey(ctx context.Context, key db.Passkey, used passkey.Used) error {
	if _, err := s.q.GetPasskeyByCredential(ctx, key.CredentialID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrInvalidCredentials
		}
		return err
	}
	return s.q.TouchPasskey(ctx, db.TouchPasskeyParams{SignCount: used.SignCount, BackupState: db.BoolInt(used.BackupState), ID: key.ID})
}

// StartPasskeyAdd gives the options for adding a passkey to u's account at
// the site the browser is on. Only a browser's sign-in that confirmed who
// it is in the last ten minutes may: a passkey outlives the session.
func (s *Service) StartPasskeyAdd(ctx context.Context, u User, origin string) (string, json.RawMessage, error) {
	site, err := s.site(ctx, origin)
	if err != nil {
		return "", nil, err
	}
	if err := browserOnly(u); err != nil {
		return "", nil, err
	}
	if !s.Confirmed(u) {
		return "", nil, ErrConfirmFirst
	}
	if n, err := s.q.CountUserPasskeys(ctx, u.ID); err != nil {
		return "", nil, err
	} else if n >= MaxPasskeys {
		return "", nil, ErrPasskeyLimit
	}
	if err := s.startAllowed(ctx); err != nil {
		return "", nil, err
	}
	acc, err := s.account(ctx, u.ID, site, false)
	if err != nil {
		return "", nil, err
	}
	opts, data, err := s.pk.rp.BeginAdd(site, acc)
	if err != nil {
		return "", nil, err
	}
	id, err := s.putCeremony(ceremony{kind: ceremonyAdd, site: site, userID: u.ID, signInID: u.SignInID, data: data})
	return id, opts, err
}

// browserOnly refuses a device's sign-in managing passkeys: a TV's or
// phone's token, which lasts a year and never asked for a fingerprint,
// shouldn't add, rename or remove a way into the account. It was checked
// for adding and removing in different places, and not for renaming (the
// review of 2026-11-29); it is the one check for all three.
func browserOnly(u User) error {
	if u.Kind != KindBrowser {
		return ErrBrowserOnly
	}
	return nil
}

// FinishPasskeyAdd checks the browser's reply and keeps the passkey under
// name, clipped to 64 characters.
func (s *Service) FinishPasskeyAdd(ctx context.Context, u User, origin, id string, reply []byte, name string) (db.Passkey, error) {
	site, err := s.site(ctx, origin)
	if err != nil {
		return db.Passkey{}, err
	}
	if err := browserOnly(u); err != nil {
		return db.Passkey{}, err
	}
	cer, err := s.takeCeremony(id, ceremonyAdd, site, &u)
	if err != nil {
		return db.Passkey{}, err
	}
	acc, err := s.account(ctx, u.ID, site, false)
	if err != nil {
		return db.Passkey{}, err
	}
	made, err := s.pk.rp.FinishAdd(site, acc, cer.data, reply)
	if err != nil {
		return db.Passkey{}, err
	}
	publicID, err := newID()
	if err != nil {
		return db.Passkey{}, err
	}
	// Cut by characters, as renaming counts them: cut by bytes, a name in
	// Chinese or Japanese kept a third of the 64 it may have.
	name = clipRunes(name, maxPasskeyName)
	if name == "" {
		name = "Passkey"
	}
	// A password change, a reset that removes passkeys or deleting the
	// account happen under grantMu; the sign-in and its confirmation are
	// checked again under it, so a passkey never outlives either.
	s.grantMu.Lock()
	defer s.grantMu.Unlock()
	if _, err := s.ValidateSignIn(ctx, u.SignInID); err != nil {
		return db.Passkey{}, err
	}
	s.pruneConfirmations()
	if c, ok := s.confirmed[u.SignInID]; !ok || c.userID != u.ID {
		return db.Passkey{}, ErrConfirmFirst
	}
	err = s.q.Transaction(ctx, func(q *db.Queries) error {
		n, err := q.CountUserPasskeys(ctx, u.ID)
		if err != nil {
			return err
		}
		if n >= MaxPasskeys {
			return ErrPasskeyLimit
		}
		if _, err := q.GetPasskeyByCredential(ctx, made.CredentialID); err == nil {
			return ErrPasskeyTaken
		} else if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		return q.CreatePasskey(ctx, db.CreatePasskeyParams{
			PublicID: publicID, UserID: u.ID, CredentialID: made.CredentialID, PublicKey: made.PublicKey, RpID: site.ID,
			Origin: site.Origin, AttestationType: made.AttestationType, Transports: made.Transports, Aaguid: made.AAGUID,
			SignCount: made.SignCount, BackupEligible: db.BoolInt(made.BackupEligible), BackupState: db.BoolInt(made.BackupState),
			UserVerified: db.BoolInt(made.UserVerified), Name: name,
		})
	})
	if err != nil {
		return db.Passkey{}, err
	}
	s.forgetSites()
	return s.q.GetUserPasskey(ctx, db.GetUserPasskeyParams{PublicID: publicID, UserID: u.ID})
}

// StartPasskeyConfirm gives the options for confirming who u is with one of
// their passkeys at the site the browser is on, in place of the password.
func (s *Service) StartPasskeyConfirm(ctx context.Context, u User, origin string) (string, json.RawMessage, error) {
	site, err := s.site(ctx, origin)
	if err != nil {
		return "", nil, err
	}
	if err := s.startAllowed(ctx); err != nil {
		return "", nil, err
	}
	acc, err := s.account(ctx, u.ID, site, true)
	if err != nil {
		return "", nil, err
	}
	if len(acc.Passkeys) == 0 {
		return "", nil, ErrNoPasskey
	}
	opts, data, err := s.pk.rp.BeginConfirm(site, acc)
	if err != nil {
		return "", nil, err
	}
	id, err := s.putCeremony(ceremony{kind: ceremonyConfirm, site: site, userID: u.ID, signInID: u.SignInID, data: data})
	return id, opts, err
}

// FinishPasskeyConfirm checks the browser's reply and confirms this sign-in
// for ConfirmationTTL, as ConfirmPassword does, marked as made by passkey.
// The passkey must have asked for a fingerprint, face or PIN.
func (s *Service) FinishPasskeyConfirm(ctx context.Context, u User, origin, id string, reply []byte) (PasskeyUse, error) {
	site, err := s.site(ctx, origin)
	if err != nil {
		return PasskeyUse{}, err
	}
	cer, err := s.takeCeremony(id, ceremonyConfirm, site, &u)
	if err != nil {
		return PasskeyUse{}, err
	}
	acc, err := s.account(ctx, u.ID, site, true)
	if err != nil {
		return PasskeyUse{}, err
	}
	used, err := s.pk.rp.FinishConfirm(site, acc, cer.data, reply)
	if errors.Is(err, passkey.ErrNotVerified) {
		return PasskeyUse{}, err
	}
	if err != nil {
		s.failed(ctx)
		if s.unknownAt(ctx, site, reply) {
			return PasskeyUse{}, fmt.Errorf("%w: %w", ErrUnknownPasskey, err)
		}
		return PasskeyUse{}, fmt.Errorf("%w: %w", ErrInvalidCredentials, err)
	}
	var key db.Passkey
	for _, p := range acc.Passkeys {
		if bytes.Equal(p.CredentialID, used.CredentialID) {
			key = p
		}
	}
	s.grantMu.Lock()
	defer s.grantMu.Unlock()
	if _, err := s.ValidateSignIn(ctx, u.SignInID); err != nil {
		return PasskeyUse{}, err
	}
	if err := s.usePasskey(ctx, key, used); err != nil {
		return PasskeyUse{}, err
	}
	s.recordConfirmation(u, true)
	return PasskeyUse{Name: key.Name, CounterWentBack: used.CounterWentBack}, nil
}

// unknownAt reports whether a refused reply names a passkey this server
// has none of at site. A reply it can't read, or a database error, is not
// known to be unknown.
func (s *Service) unknownAt(ctx context.Context, site passkey.Site, reply []byte) bool {
	id, ok := passkey.CredentialID(reply)
	if !ok {
		return false
	}
	p, err := s.q.GetPasskeyByCredential(ctx, id)
	return errors.Is(err, sql.ErrNoRows) || err == nil && p.RpID != site.ID
}

// RenamePasskey renames one of u's passkeys, from a browser.
func (s *Service) RenamePasskey(ctx context.Context, u User, id, name string) (db.Passkey, error) {
	if err := browserOnly(u); err != nil {
		return db.Passkey{}, err
	}
	userID := u.ID
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > maxPasskeyName {
		return db.Passkey{}, &InvalidError{Reason: fmt.Sprintf("a passkey's name is 1 to %d characters", maxPasskeyName)}
	}
	n, err := s.q.RenamePasskey(ctx, db.RenamePasskeyParams{Name: name, PublicID: id, UserID: userID})
	if err != nil {
		return db.Passkey{}, err
	}
	if n == 0 {
		return db.Passkey{}, ErrNoPasskey
	}
	return s.q.GetUserPasskey(ctx, db.GetUserPasskeyParams{PublicID: id, UserID: userID})
}

// RemovePasskey removes one of u's passkeys, from a browser. It stops
// signing in at once; the person's password and sessions are untouched.
func (s *Service) RemovePasskey(ctx context.Context, u User, id string) (db.Passkey, error) {
	if err := browserOnly(u); err != nil {
		return db.Passkey{}, err
	}
	userID := u.ID
	s.grantMu.Lock()
	defer s.grantMu.Unlock()
	p, err := s.q.GetUserPasskey(ctx, db.GetUserPasskeyParams{PublicID: id, UserID: userID})
	if errors.Is(err, sql.ErrNoRows) {
		return db.Passkey{}, ErrNoPasskey
	}
	if err != nil {
		return db.Passkey{}, err
	}
	if _, err := s.q.DeletePasskey(ctx, db.DeletePasskeyParams{PublicID: id, UserID: userID}); err != nil {
		return db.Passkey{}, err
	}
	s.forgetSites()
	s.forgetPasskeyUse(userID)
	return p, nil
}

// forgetPasskeyUse ends what a removed passkey may have started for
// userID: every sign-in's confirmation (one made with that passkey would
// otherwise still stand in for the password for ten minutes) and the
// ceremonies waiting to add or confirm. Called with grantMu held, as a
// password change forgets confirmations.
func (s *Service) forgetPasskeyUse(userID int64) {
	s.forgetConfirmations(userID)
	s.pk.mu.Lock()
	defer s.pk.mu.Unlock()
	for id, c := range s.pk.pending {
		if c.userID == userID {
			s.dropCeremonyLocked(id, c)
		}
	}
}

// RemoveUserPasskeys removes every passkey of userID's, for an admin. It
// returns how many there were.
func (s *Service) RemoveUserPasskeys(ctx context.Context, userID int64) (int64, error) {
	s.grantMu.Lock()
	defer s.grantMu.Unlock()
	n, err := s.q.DeleteUserPasskeys(ctx, userID)
	if err == nil && n > 0 {
		s.forgetSites()
		s.forgetPasskeyUse(userID)
	}
	return n, err
}
