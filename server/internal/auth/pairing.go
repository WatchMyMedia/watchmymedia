package auth

import (
	"context"
	"crypto/rand"
	"errors"
	"math/big"
	"strings"
	"sync"
	"time"

	"watchmymedia/server/internal/netguard"
)

// Pairing signs a TV in without typing a password with a remote. The TV
// starts a pairing and shows its short code (and a QR code of the link page);
// someone signed in on a phone or computer opens the link page, checks the
// device's name and approves it; the TV, polling with the secret only it
// knows, then receives a device session of that person.
//
// Pairings live in memory: they last minutes, and a restart only means the
// TV shows a new code.
const (
	PairingTTL = 10 * time.Minute
	// PairingPoll is how often the TV should ask whether it was approved.
	PairingPoll = 2 * time.Second
	// The code avoids 0/O and 1/I, which look alike on a TV across the room.
	pairCodeAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	pairCodeLen      = 6
	// Starts allowed per client address within PairingTTL, and pairings
	// pending at once across the server, of which the last
	// pairingsKeptForHome are for devices at home (netguard's Info.Home):
	// strangers filling the table can't stop the household's own TV.
	pairStartsPerIP     = 10
	maxPairings         = 500
	pairingsKeptForHome = 100
)

var (
	ErrPairingNotFound = errors.New("pairing code not found or expired")
	ErrPairingUsed     = errors.New("pairing code already approved")
	ErrPairingBusy     = errors.New("too many devices are pairing right now")
	// ErrEndFromDevice is a device's token asking to be signed out once the
	// device it approves is signed in: only a browser's sign-in, on a page
	// an app opened, ends itself that way.
	ErrEndFromDevice = errors.New("only a browser's sign-in can sign itself out when the device is signed in")
)

// Pairing is a device waiting to be approved.
type Pairing struct {
	Code      string
	Client    Client
	IP        string
	ExpiresAt time.Time
	Approved  bool
}

// PairingStatus is what the polling device learns.
type PairingStatus struct {
	Approved bool
	User     User
	Grant    Grant
	// ApproverEnded is that the approving browser's sign-in ended with the
	// claim, as its approval asked (ApprovePairingThenSignOut).
	ApproverEnded bool
}

type pairing struct {
	Pairing
	secretHash   string
	userID       int64
	approverHash string
	// endApprover ends the approving sign-in once the device's is made,
	// or when the code runs out unclaimed.
	endApprover bool
}

type pairings struct {
	mu       sync.Mutex
	byCode   map[string]*pairing
	bySecret map[string]*pairing
	starts   map[string][]time.Time // per client address
	// ending are the approving sign-ins (by token hash) of codes that ran
	// out unclaimed with endApprover, for endApprovers to sign out.
	ending []string
}

func newPairings() *pairings {
	return &pairings{byCode: map[string]*pairing{}, bySecret: map[string]*pairing{}, starts: map[string][]time.Time{}}
}

// pruneLocked drops expired pairings and old start times. An approving
// sign-in that asked to end with its pairing is kept for endApprovers.
func (p *pairings) pruneLocked(now time.Time) {
	for code, x := range p.byCode {
		if !now.Before(x.ExpiresAt) {
			delete(p.byCode, code)
			delete(p.bySecret, x.secretHash)
			if x.endApprover {
				p.ending = append(p.ending, x.approverHash)
			}
		}
	}
	for ip, ts := range p.starts {
		kept := ts[:0]
		for _, t := range ts {
			if now.Sub(t) < PairingTTL {
				kept = append(kept, t)
			}
		}
		if len(kept) == 0 {
			delete(p.starts, ip)
		} else {
			p.starts[ip] = kept
		}
	}
}

// NormalizePairCode upper-cases a code and drops spaces and dashes, so
// "abc-234" and "ABC 234" both work.
func NormalizePairCode(code string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(code) {
		if r != ' ' && r != '-' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func newPairCode() (string, error) {
	b := make([]byte, pairCodeLen)
	n := big.NewInt(int64(len(pairCodeAlphabet)))
	for i := range b {
		k, err := rand.Int(rand.Reader, n)
		if err != nil {
			return "", err
		}
		b[i] = pairCodeAlphabet[k.Int64()]
	}
	return string(b), nil
}

type otherSiteKey struct{}

// FromOtherSite marks ctx as a pairing start made by a web page on another
// site, which a browser sends for whoever visits that page. StartPairing
// counts such starts apart from the address's own: before, a page anywhere
// could use up its visitors' ten starts, and their TV got no code for ten
// minutes (the review of 2026-11-29).
func FromOtherSite(ctx context.Context) context.Context {
	return context.WithValue(ctx, otherSiteKey{}, true)
}

func fromOtherSite(ctx context.Context) bool {
	v, _ := ctx.Value(otherSiteKey{}).(bool)
	return v
}

// StartPairing registers a device and returns its code and the secret it
// polls with. Each client address may start a few pairings per PairingTTL,
// and as many again from other sites' pages (FromOtherSite).
func (s *Service) StartPairing(ctx context.Context, c Client) (code, secret string, exp time.Time, err error) {
	defer s.endApprovers(ctx)
	c.Kind = KindDevice
	ip := clientIP(ctx)
	k := limitKeys(ctx)
	otherSite := fromOtherSite(ctx)
	if otherSite {
		for _, key := range []*string{&k.own, &k.shared} {
			if *key != "" {
				*key = "page " + *key
			}
		}
	}
	now := time.Now()
	p := s.pair
	p.mu.Lock()
	defer p.mu.Unlock()
	p.pruneLocked(now)
	// The client's own starts, and those of every client of its relaying
	// proxy together, which a client naming a new address each time or
	// none at all can't spread past.
	for _, lim := range []struct {
		key string
		max int
	}{{k.own, pairStartsPerIP}, {k.shared, pairStartsPerIP * viaShare}} {
		if ts := p.starts[lim.key]; lim.key != "" && len(ts) >= lim.max {
			return "", "", time.Time{}, &ThrottledError{RetryAfter: PairingTTL - now.Sub(ts[len(ts)-lim.max]), What: "pairing attempts from this address"}
		}
	}
	// Another site's page is no device at home, wherever its visitor is.
	room := maxPairings
	if info, _ := netguard.From(ctx); !info.Home || otherSite {
		room -= pairingsKeptForHome
	}
	if len(p.byCode) >= room {
		return "", "", time.Time{}, ErrPairingBusy
	}
	for {
		if code, err = newPairCode(); err != nil {
			return "", "", time.Time{}, err
		}
		if _, taken := p.byCode[code]; !taken {
			break
		}
	}
	if secret, err = newToken(); err != nil {
		return "", "", time.Time{}, err
	}
	exp = now.Add(PairingTTL).Truncate(time.Second)
	x := &pairing{Code: code, Client: c, IP: ip, ExpiresAt: exp, secretHash: hashToken(secret)}
	p.byCode[code] = x
	p.bySecret[x.secretHash] = x
	for _, key := range []string{k.own, k.shared} {
		if key != "" {
			p.starts[key] = append(p.starts[key], now)
		}
	}
	return code, secret, exp, nil
}

// PendingPairing describes the device behind a code, for the approval page.
// Wrong codes count against the person asking, together with those
// ApprovePairing sees, so looking codes up cannot guess them either.
func (s *Service) PendingPairing(ctx context.Context, code string) (Pairing, error) {
	defer s.endApprovers(ctx)
	token, _ := SessionTokenFrom(ctx)
	u, err := s.ValidateSession(ctx, token)
	if err != nil {
		return Pairing{}, err
	}
	key := pairGuessKey(u)
	if d := s.limit.wait(key); d > 0 {
		return Pairing{}, &ThrottledError{RetryAfter: d, What: "wrong pairing codes"}
	}
	p := s.pair
	p.mu.Lock()
	defer p.mu.Unlock()
	p.pruneLocked(time.Now())
	x, ok := p.byCode[NormalizePairCode(code)]
	if !ok {
		s.limit.fail(key)
		return Pairing{}, ErrPairingNotFound
	}
	return x.Pairing, nil
}

// pairGuessKey is what wrong pairing codes count under: the person.
func pairGuessKey(u User) string { return "pair:" + u.Name }

// ApprovePairing binds the device behind a code to a user. Wrong codes count
// against the approver like failed sign-ins, so codes cannot be guessed.
// It does not take grantMu: the session it issues is made in ClaimPairing,
// which checks under grantMu that the approver is still signed in.
func (s *Service) ApprovePairing(ctx context.Context, code string) (Pairing, error) {
	return s.approvePairing(ctx, code, false)
}

// ApprovePairingThenSignOut is ApprovePairing from a page an app opened on
// its own device to sign itself in: the approving browser's sign-in ends
// once the app's is made, or when the code runs out unclaimed, so a shared
// tablet's browser doesn't stay signed in as the person for 30 days. It
// can't end before: ClaimPairing refuses a claim whose approver signed out
// since. Only a browser's sign-in may ask (ErrEndFromDevice).
func (s *Service) ApprovePairingThenSignOut(ctx context.Context, code string) (Pairing, error) {
	return s.approvePairing(ctx, code, true)
}

func (s *Service) approvePairing(ctx context.Context, code string, endApprover bool) (Pairing, error) {
	defer s.endApprovers(ctx)
	token, _ := SessionTokenFrom(ctx)
	u, err := s.ValidateSession(ctx, token)
	if err != nil {
		return Pairing{}, err
	}
	if endApprover && u.Kind != KindBrowser {
		return Pairing{}, ErrEndFromDevice
	}
	key := pairGuessKey(u)
	if d := s.limit.wait(key); d > 0 {
		return Pairing{}, &ThrottledError{RetryAfter: d, What: "wrong pairing codes"}
	}
	p := s.pair
	p.mu.Lock()
	defer p.mu.Unlock()
	p.pruneLocked(time.Now())
	x, ok := p.byCode[NormalizePairCode(code)]
	if !ok {
		s.limit.fail(key)
		return Pairing{}, ErrPairingNotFound
	}
	if x.Approved {
		return x.Pairing, ErrPairingUsed
	}
	s.limit.succeed(key)
	x.Approved, x.userID = true, u.ID
	x.approverHash, x.endApprover = hashToken(token), endApprover
	return x.Pairing, nil
}

// ClaimPairing is the device's poll. Until approval it reports not approved;
// once approved it creates the device session, returns it once, and forgets
// the pairing.
func (s *Service) ClaimPairing(ctx context.Context, secret string) (PairingStatus, error) {
	s.grantMu.Lock()
	defer s.grantMu.Unlock()
	p := s.pair
	p.mu.Lock()
	p.pruneLocked(time.Now())
	x, ok := p.bySecret[hashToken(secret)]
	if !ok {
		p.mu.Unlock()
		return PairingStatus{}, ErrPairingNotFound
	}
	if !x.Approved {
		p.mu.Unlock()
		return PairingStatus{}, nil
	}
	approver, userID, client, endApprover := x.approverHash, x.userID, x.Client, x.endApprover
	p.mu.Unlock()

	u, err := s.validateSessionHash(ctx, approver)
	if err != nil && !errors.Is(err, ErrUnauthenticated) {
		return PairingStatus{}, err // the device asks again on its next poll
	}
	// Single use: a second poll with the same secret finds nothing. Nothing
	// else removes it meanwhile: forgetUser runs under grantMu too.
	p.mu.Lock()
	delete(p.byCode, x.Code)
	delete(p.bySecret, x.secretHash)
	p.mu.Unlock()
	if err != nil || u.ID != userID {
		return PairingStatus{}, ErrPairingNotFound // the approver signed out or was deleted since
	}
	g, err := s.CreateSession(ctx, u.ID, client)
	if err != nil {
		return PairingStatus{}, err
	}
	st := PairingStatus{Approved: true, User: u, Grant: g}
	if endApprover {
		// The device is signed in; now the page that approved it signs
		// out, as Logout does. A failure leaves it signed in, which is
		// no worse than before it asked, and doesn't fail the claim.
		if err := s.endSessionLocked(ctx, approver); err == nil {
			st.ApproverEnded = true
		}
	}
	return st, nil
}

// endSessionLocked signs out the session whose token hashes to hash, and
// forgets its confirmation, as Logout does. Called with grantMu held.
func (s *Service) endSessionLocked(ctx context.Context, hash string) error {
	u, err := s.validateSessionHash(ctx, hash)
	if errors.Is(err, ErrUnauthenticated) {
		return nil // signed out already
	}
	if err != nil {
		return err
	}
	if err := s.q.DeleteSession(ctx, hash); err != nil {
		return err
	}
	delete(s.confirmed, u.SignInID)
	return nil
}

// endApprovers signs out the approving sign-ins of codes that ran out
// unclaimed after asking to end with them (ApprovePairingThenSignOut). It
// runs after the pairing calls that prune, and from Reap. One that can't
// be signed out now is tried again next time.
func (s *Service) endApprovers(ctx context.Context) {
	p := s.pair
	p.mu.Lock()
	ending := p.ending
	p.ending = nil
	p.mu.Unlock()
	if len(ending) == 0 {
		return
	}
	s.grantMu.Lock()
	defer s.grantMu.Unlock()
	var again []string
	for _, hash := range ending {
		if err := s.endSessionLocked(context.WithoutCancel(ctx), hash); err != nil {
			again = append(again, hash)
		}
	}
	if len(again) > 0 {
		p.mu.Lock()
		p.ending = append(p.ending, again...)
		p.mu.Unlock()
	}
}

func (p *pairings) forgetUser(id int64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for code, x := range p.byCode {
		if x.userID == id {
			delete(p.byCode, code)
			delete(p.bySecret, x.secretHash)
		}
	}
}
