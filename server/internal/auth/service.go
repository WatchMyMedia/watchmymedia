package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"watchmymedia/server/internal/ai"
	"watchmymedia/server/internal/challenge"
	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/netguard"
)

const (
	CookieName = "watchmymedia_session"
	// QueryParam lets media URLs carry a media token (never a session
	// token) for players that cannot set headers (TV apps, casting).
	QueryParam = "access_token"
)

// Session kinds. A browser holds its token in an HttpOnly cookie; a device
// (a native app) holds it itself and sends it as a bearer token.
const (
	KindBrowser = "browser"
	KindDevice  = "device"
	// DefaultDeviceTTL is how long a device stays signed in without being
	// used. Re-pairing a TV is a chore, and a device token never lands in a
	// browser, so it is much longer than a browser session.
	DefaultDeviceTTL = 365 * 24 * time.Hour
)

var (
	ErrInvalidCredentials = errors.New("invalid name or password")
	ErrUnauthenticated    = errors.New("not signed in")
	ErrSetupDone          = errors.New("setup already completed")
	ErrNoSession          = errors.New("session not found")
	// ErrApprovalNeedsAdmin refuses a sign-in for an approval
	// (Client.ForApproval) to an account that isn't an admin's: only an
	// admin approves a machine asking to join.
	ErrApprovalNeedsAdmin = errors.New("only an admin approves a machine asking to join")
)

// ApprovalFor is the longest a sign-in for an approval lasts: as long as a
// machine's request to join does.
const ApprovalFor = 10 * time.Minute

// InvalidError is a problem with what was typed (a name or password that
// breaks the rules, or a name in use), safe to show as it is.
type InvalidError struct{ Reason string }

func (e *InvalidError) Error() string { return e.Reason }

// Credentials are what a person types to sign in, plus the token of the
// bot check when sign-ins need one.
type Credentials struct {
	Name     string
	Password string
	// Challenge is the sign-in check's token from the sign-in page.
	Challenge string
}

// Challenge is a bot check that password sign-ins and setup must pass
// before the password is tried. *challenge.Gate is the real one.
type Challenge interface {
	// Required reports whether sign-ins need a token now.
	Required() bool
	// Verify checks a token from the client at ip. A bad or missing token
	// is an error wrapping challenge.ErrRejected (and challenge.ErrNotSent
	// when the provider wasn't asked); any other error means it could not
	// be checked.
	Verify(ctx context.Context, token, ip string) error
	// Scarce reports whether the check on now has a free monthly limit,
	// which tokens it rejects use up too, and this month's checks have used
	// most of it: from then on rejected checks have a ceiling for the whole
	// server.
	Scarce() bool
}

// Client describes what a new session belongs to.
type Client struct {
	Kind      string // KindBrowser (default) or KindDevice
	DeviceKey string // the client's own stable ID, for devices
	Name      string // shown in the signed-in devices list
	Product   string
	Platform  string
	Version   string
	Model     string // the device's model, such as Pixel 9
	UserAgent string
	// ForApproval, when set, is the ID of the machine's request to join
	// that this browser signs in to approve. The sign-in lasts until Until
	// at the latest (the request's end) and ApprovalFor at most, its
	// expiry never slides, only an admin's account makes one, and
	// EndApproval ends it when the request ends.
	ForApproval string
	Until       time.Time
}

// Grant is a newly created session.
type Grant struct {
	Token     string
	SessionID string
	Kind      string
	ExpiresAt time.Time
	// ForApproval is the request a sign-in for an approval ends with, ""
	// for any other: its cookie lasts until the browser closes.
	ForApproval string
}

// Session is a sign-in as the signed-in devices list shows it. The token
// and its hash are never part of it.
type Session struct {
	ID         string    `json:"id"`
	UserID     int64     `json:"userId"`
	UserName   string    `json:"userName"`
	Kind       string    `json:"kind" enum:"browser,device"`
	Name       string    `json:"name"`
	Product    string    `json:"product,omitempty"`
	Platform   string    `json:"platform,omitempty"`
	Version    string    `json:"version,omitempty"`
	Model      string    `json:"model,omitempty" example:"Pixel 9" doc:"The device's model, as the app reported it at sign-in."`
	DeviceID   string    `json:"deviceId,omitempty" doc:"The device's own ID, for device sessions."`
	UserAgent  string    `json:"userAgent,omitempty"`
	LastIP     string    `json:"lastIp,omitempty"`
	CreatedAt  time.Time `json:"createdAt"`
	LastSeenAt time.Time `json:"lastSeenAt" doc:"Updated at most once an hour."`
	ExpiresAt  time.Time `json:"expiresAt"`
	Current    bool      `json:"current" doc:"The session this request was made with."`
	// RestoreKey is from API level 46.
	RestoreKey bool `json:"restoreKey,omitempty" required:"false" doc:"This device holds a restore key here: a new phone it moves to can sign in again without the password (enrolRestoreKey). removeRestoreKey removes it, keeping the sign-in. Absent when it holds none, and on servers below API level 46."`
}

type User struct {
	// SignInID is a non-secret identity shared by session and media-token auth.
	// It is internal and never changes the public User contract.
	SignInID string `json:"-"`
	// Kind is the sign-in's kind, KindBrowser or KindDevice. Not sent.
	Kind string `json:"-"`
	// ForApproval is the ID of the machine's request the sign-in was
	// made to approve (Client.ForApproval), "" for any other. Not sent.
	ForApproval string `json:"-"`
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	IsAdmin     bool   `json:"isAdmin"`
	// MaxQuality is filled in where apps read it (getMe, the auth status),
	// so the quality menu stops where the server would cap a play anyway.
	MaxQuality string `json:"maxQuality,omitempty" required:"false" doc:"The highest quality this person can play (SD, 720p, 1080p or 4K), when an admin has limited it: offer nothing above it. Absent: any."`
	// AI is filled in where apps read it (getMe, the auth status) while AI
	// features are on for the server.
	AI *ai.Status `json:"ai,omitempty" required:"false" doc:"Which AI features this person has, as getAI answers, while an admin has AI features on for the server. Sent by getMe and getAuthStatus only, for the signed-in person. Absent while they are off, which is the default, and on servers below API level 44: show no AI entry points then."`
	// FeaturesSeen is filled in for admins where apps read the account
	// (getMe, the auth status).
	FeaturesSeen *FeaturesSeen `json:"featuresSeen,omitempty" required:"false" doc:"What of the server's features this admin has seen, for marking what is new: the versions the server ran when they last opened Setup & features, when they last put away Home's note of new features, and when they last put away Home's steps of setup left to do. Sent by getMe and getAuthStatus, for an admin. Absent for members and on servers before API level 53."`
}

// FeaturesSeen is what of the server's features an admin has seen, as
// versions of the server (as getServer gives its version). An account made
// since the server kept them starts with the page and the strip at the
// version that made it, and the setup strip at "", since setup's steps are
// still to do; one made before has "" in all three, which means never.
type FeaturesSeen struct {
	Page       string `json:"page" doc:"The server's version when this admin last opened Setup & features; empty for never."`
	Strip      string `json:"strip" doc:"The server's version when this admin last put away Home's note of new features; empty for never."`
	SetupStrip string `json:"setupStrip" required:"false" doc:"The server's version when this admin last put away Home's steps of setup left to do; empty for never, as for every new account."`
}

type Service struct {
	q         *db.Queries
	ttl       time.Duration
	deviceTTL time.Duration
	secure    bool
	// limit counts failures per name and client address, and wrong
	// pairing codes per approver; addrLimit per client (limitKeys) and
	// nameLimit per name; checkLimit a client's rejected sign-in checks,
	// and rejected the server's once a metered provider's checks are
	// scarce (see limiter.go).
	limit      *limiter
	addrLimit  clientLimit
	nameLimit  *limiter
	checkLimit clientLimit
	rejected   *limiter
	pair       *pairings
	challenge  Challenge
	// setupMu makes checking for and creating the first account one step.
	setupMu sync.Mutex
	// grantMu orders session/grant issuance against revocation and deletion.
	grantMu   sync.Mutex
	confirmed map[string]confirmation
	pk        passkeys
	// restoreOff is the admin's switch for restore keys (restorekeys.go),
	// and keyLimit counts failed sign-ins per restore key.
	restoreOff atomic.Bool
	keyLimit   *limiter
	passwords  passwordAdmission
	challenges challengeAdmission
	// mediaKey signs media tokens (see mediatoken.go).
	mediaKey  []byte
	logKeyUse logKeyUse
	// version is the server's, which a new account has seen the features
	// of (SetVersion).
	version string
}

// New creates the service. ttl is the sliding session lifetime; secure
// marks cookies Secure (set when served over HTTPS).
func New(q *db.Queries, ttl time.Duration, secure bool) *Service {
	if ttl <= 0 {
		ttl = 30 * 24 * time.Hour
	}
	s := &Service{q: q, ttl: ttl, deviceTTL: DefaultDeviceTTL, secure: secure, pair: newPairings(),
		limit: newLimiter(pairPolicy), addrLimit: newClientLimit(addrPolicy), nameLimit: newLimiter(namePolicy),
		checkLimit: newClientLimit(checkPolicy), rejected: newLimiter(rejectedPolicy), pk: newPasskeys(),
		keyLimit: newLimiter(restoreKeyPolicy)}
	_ = s.SetMediaKey(NewMediaKey())
	return s
}

// SetVersion is the server's version, as getServer gives it: an account
// made from now on has seen the features this version has. Set it before
// the service makes accounts.
func (s *Service) SetVersion(v string) { s.version = v }

// Version is what SetVersion set.
func (s *Service) Version() string { return s.version }

// SetChallenge puts a bot check in front of password sign-ins and setup.
func (s *Service) SetChallenge(c Challenge) { s.challenge = c }

// SetDeviceTTL sets the sliding lifetime of device sessions.
func (s *Service) SetDeviceTTL(d time.Duration) {
	if d > 0 {
		s.deviceTTL = d
	}
}

func (s *Service) ttlFor(kind string) time.Duration {
	if kind == KindDevice {
		return s.deviceTTL
	}
	return s.ttl
}

// SetupRequired is true until the first (admin) account exists.
func (s *Service) SetupRequired(ctx context.Context) (bool, error) {
	n, err := s.q.CountUsers(ctx)
	return n == 0, err
}

func (s *Service) CreateUser(ctx context.Context, name, password string, admin bool) (User, error) {
	name = strings.TrimSpace(name)
	if len(name) < 1 || len(name) > 64 {
		return User{}, &InvalidError{"name must be 1-64 characters"}
	}
	release, err := s.admitPassword(ctx, "")
	if err != nil {
		return User{}, err
	}
	defer release()
	hash, err := HashPassword(password)
	if err != nil {
		return User{}, err
	}
	row, err := s.q.CreateUser(ctx, db.CreateUserParams{Name: name, PasswordHash: hash, IsAdmin: db.BoolInt(admin),
		FeaturesSeenPage: s.version, FeaturesSeenStrip: s.version})
	if err != nil {
		if db.IsUniqueViolation(err) {
			return User{}, &InvalidError{fmt.Sprintf("a user named %q already exists", name)}
		}
		return User{}, err
	}
	return userFromDB(row), nil
}

// ChangePassword sets a new password and signs out every other session of
// the user. keepToken is the session the change was made from, which stays
// signed in; empty signs out everything. removePasskeys removes the
// person's passkeys in the same change, for an admin's reset of an account
// someone else may have got into.
func (s *Service) ChangePassword(ctx context.Context, userID int64, password, keepToken string, removePasskeys bool) error {
	_, err := s.changePassword(ctx, userID, password, keepToken, removePasskeys)
	return err
}

// ResetPassword is an admin's ChangePassword of another account: every
// session is signed out, and with removePasskeys its passkeys go too. It
// returns how many passkeys were removed, for the log.
func (s *Service) ResetPassword(ctx context.Context, userID int64, password string, removePasskeys bool) (int64, error) {
	return s.changePassword(ctx, userID, password, "", removePasskeys)
}

func (s *Service) changePassword(ctx context.Context, userID int64, password, keepToken string, removePasskeys bool) (removed int64, err error) {
	release, err := s.admitPassword(ctx, "")
	if err != nil {
		return 0, err
	}
	defer release()
	hash, err := HashPassword(password)
	if err != nil {
		return 0, err
	}
	s.grantMu.Lock()
	defer s.grantMu.Unlock()
	err = s.q.Transaction(ctx, func(q *db.Queries) error {
		removed = 0
		if err := q.UpdateUserPassword(ctx, db.UpdateUserPasswordParams{PasswordHash: hash, ID: userID}); err != nil {
			return err
		}
		if removePasskeys {
			n, err := q.DeleteUserPasskeys(ctx, userID)
			if err != nil {
				return err
			}
			removed = n
		}
		if keepToken == "" {
			return q.DeleteUserSessions(ctx, userID)
		}
		return q.DeleteUserSessionsExcept(ctx, db.DeleteUserSessionsExceptParams{UserID: userID, TokenHash: hashToken(keepToken)})
	})
	if err == nil {
		s.pair.forgetUser(userID)
		s.forgetConfirmations(userID)
		if removePasskeys {
			s.forgetSites()
			s.forgetPasskeyUse(userID)
		}
	}
	return removed, err
}

// CheckPassword verifies a name and password without signing in. After
// repeated failures (see limiter.go) it returns a *ThrottledError without
// checking the password. Unknown names are throttled the same way, so the
// limit does not reveal which names exist.
func (s *Service) CheckPassword(ctx context.Context, name, password string) (User, error) {
	key, _, _ := throttleKeys(ctx, name)
	release, err := s.admitPassword(ctx, key)
	if err != nil {
		return User{}, err
	}
	defer release()
	if err := s.throttled(ctx, name); err != nil {
		return User{}, err
	}
	row, err := s.checkPassword(ctx, name, password)
	if err != nil {
		return User{}, err
	}
	return userFromDB(row), nil
}

// checkPassword returns the account whose password was checked, as read
// before checking it.
func (s *Service) checkPassword(ctx context.Context, name, password string) (db.User, error) {
	pair, client, nm := throttleKeys(ctx, name)
	row, err := s.q.GetUserByName(ctx, strings.TrimSpace(name))
	if err == nil && VerifyPassword(row.PasswordHash, password) {
		if pair != "" {
			s.limit.succeed(pair)
		}
		return row, nil
	}
	if err != nil {
		// Burn the same time as a real check so names cannot be enumerated.
		VerifyPassword(dummyHash(), password)
	}
	if pair != "" {
		s.limit.fail(pair)
	}
	s.addrLimit.fail(client)
	s.nameLimit.fail(nm)
	return db.User{}, ErrInvalidCredentials
}

// throttleKeys are the keys a sign-in counts under: the name with the
// client's own key, the client (limitKeys), and the name. pair is "" when
// the client has no key of its own; then the name's limit and its proxy's
// shared one count.
func throttleKeys(ctx context.Context, name string) (pair string, client clientKeys, nm string) {
	nm = limitKey(name)
	client = limitKeys(ctx)
	if client.own != "" {
		pair = nm + "|" + client.own
	}
	return pair, client, nm
}

// clientKeys are what a request's client counts under in limits per
// address (limitKeys).
type clientKeys struct {
	// own is the client's own key: its address (IPv6 by its /64), or,
	// behind a relaying proxy, the client its headers name, scoped to that
	// proxy ("203.0.113.9 via 127.0.0.1"). "" when the headers name none.
	own string
	// shared, behind a relaying proxy, is what every client of that proxy
	// counts under together ("via 127.0.0.1"), with viaShare times one
	// address's allowance (clientLimit). "" for a client that came
	// directly.
	shared string
}

// viaShare is how many clients' allowance the clients of one relaying proxy
// share between them, in every limit per address.
const viaShare = 5

// limitKeys are the keys the client counts under in limits per address.
//
// A client that came directly counts by its address. So does a peer on the
// internet that sends forwarding headers (netguard's Info.Relay is invalid
// for it): nobody vouches for them, and a client naming a new address in
// each request escaped every limit per address that way, 300 junk tokens
// of 300 reaching the check's provider (the review of 2026-11-29).
//
// Behind a proxy that relays this server's clients without being trusted
// to name them (Info.Relay), netguard's IP is the proxy's own address, the
// same for everyone the proxy serves, so failures counted there alone would
// let one visitor lock every other one out. The client the proxy's headers
// name (Info.Forwarded) counts too, scoped to that proxy, and under its own
// allowance. The headers are not verified, so a visitor can put a new
// address in each request, or none, and spread its failures over many keys:
// shared counts all of them together with a larger allowance. A forged
// header cannot count against someone else: the scope keeps it apart from
// that address coming directly, and through a proxy that appends its
// client, as proxies do, the last entry is the visitor's own.
func limitKeys(ctx context.Context) clientKeys {
	info, _ := netguard.From(ctx)
	relay := info.Relay()
	if !relay.IsValid() {
		if a := addrKey(info.IP); a != "" {
			return clientKeys{own: a}
		}
		// No address at all, as for a request the middleware never saw:
		// such clients share one allowance.
		return clientKeys{shared: "unknown"}
	}
	k := clientKeys{shared: "via " + relay.String()}
	if f := addrKey(info.Forwarded); f != "" {
		k.own = f + " " + k.shared
	}
	return k
}

// throttled returns a *ThrottledError while any limit on this name or
// client is in force.
//
// The name's hourly lock is for guessing spread over many addresses, which
// no one address can reach, so it doesn't refuse a client at home
// (netguard's Info.Home: the admin networks, unless they take every
// address): 51 wrong passwords from anywhere locked the owner out at home
// too for the hour (the review of 2026-11-29). Its failures still count,
// and its limits per address and per name and address still apply.
func (s *Service) throttled(ctx context.Context, name string) error {
	pair, client, nm := throttleKeys(ctx, name)
	var d time.Duration
	if info, _ := netguard.From(ctx); !info.Home {
		d = s.nameLimit.wait(nm)
	}
	if pair != "" {
		d = max(d, s.limit.wait(pair))
	}
	d = max(d, s.addrLimit.wait(client))
	if d > 0 {
		return &ThrottledError{RetryAfter: d}
	}
	return nil
}

// passChallenge runs the bot check, when one is required. A failed check
// counts against the client's address, and against its own allowance of
// 20 a day, so a bot that cannot pass it soon stops reaching the check's
// provider at all. Once a provider with a free monthly limit has used most
// of this month's (Challenge.Scarce), the checks it rejects also count for
// the whole server: past the hour's ceiling only clients at home are let
// through to it, so junk from many addresses costs waiting rather than
// the rest of the month's checks. Before that point the ceiling doesn't
// apply: from the month's first rejection, ten junk tokens an hour from a
// handful of addresses would have refused every password sign-in away
// from home, a lockout far easier to cause than the one it guards against.
func (s *Service) passChallenge(ctx context.Context, token string) error {
	if s.challenge == nil || !s.challenge.Required() {
		return nil
	}
	k := limitKeys(ctx)
	if d := s.checkLimit.wait(k); d > 0 {
		return &ThrottledError{RetryAfter: d, What: "failed sign-in checks from this address"}
	}
	scarce := s.challenge.Scarce()
	if info, _ := netguard.From(ctx); scarce && !info.Home {
		if d := s.rejected.wait(rejectedKey); d > 0 {
			return &ThrottledError{RetryAfter: d, What: "failed sign-in checks on this server"}
		}
	}
	release, err := s.admitChallenge()
	if err != nil {
		return err
	}
	defer release()
	// Behind an untrusted proxy clientIP is "", so the provider is not told
	// the proxy's address as the visitor's.
	err = s.challenge.Verify(ctx, token, clientIP(ctx))
	if errors.Is(err, challenge.ErrRejected) {
		s.addrLimit.fail(k)
		s.checkLimit.fail(k)
		if scarce && !errors.Is(err, challenge.ErrNotSent) {
			s.rejected.fail(rejectedKey)
		}
	}
	return err
}

// rejectedKey is the one key the server's ceiling counts under.
const rejectedKey = "server"

// Login checks the credentials and creates a session for the client. The
// throttle is checked first, then the bot check, then the password.
func (s *Service) Login(ctx context.Context, cr Credentials, c Client) (User, Grant, error) {
	if err := s.throttled(ctx, cr.Name); err != nil {
		return User{}, Grant{}, err
	}
	// The bot check runs before a password slot is taken: it waits on
	// its provider (up to 8 s, twice), and sign-ins holding both slots through it
	// with junk tokens would turn away every password check on the server.
	if err := s.passChallenge(ctx, cr.Challenge); err != nil {
		return User{}, Grant{}, err
	}
	key, _, _ := throttleKeys(ctx, cr.Name)
	release, err := s.admitPassword(ctx, key)
	if err != nil {
		return User{}, Grant{}, err
	}
	defer release()
	if err := s.throttled(ctx, cr.Name); err != nil {
		return User{}, Grant{}, err
	}
	// The password is checked outside grantMu: Argon2 takes a while, and
	// sign-outs, revocations and TVs claiming their pairing wait on grantMu.
	checked, err := s.checkPassword(ctx, cr.Name, cr.Password)
	if err != nil {
		return User{}, Grant{}, err
	}
	// A password change or the account's deletion signs every session out
	// under grantMu. If one came first, the password just checked no longer
	// signs in; if it comes after, it signs this session out with the rest.
	s.grantMu.Lock()
	defer s.grantMu.Unlock()
	row, err := s.q.GetUser(ctx, checked.ID)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && row.PasswordHash != checked.PasswordHash) {
		return User{}, Grant{}, ErrInvalidCredentials
	}
	if err != nil {
		return User{}, Grant{}, err
	}
	if c.ForApproval != "" && row.IsAdmin != 1 {
		return User{}, Grant{}, ErrApprovalNeedsAdmin
	}
	g, err := s.CreateSession(ctx, row.ID, c)
	if err != nil {
		return User{}, Grant{}, err
	}
	return userFromDB(row), g, nil
}

// Setup creates the first account, an admin, and signs it in. Once any
// account exists it returns ErrSetupDone; of two setups at once, one wins.
func (s *Service) Setup(ctx context.Context, cr Credentials, c Client) (User, Grant, error) {
	if err := s.passChallenge(ctx, cr.Challenge); err != nil {
		return User{}, Grant{}, err
	}
	s.setupMu.Lock()
	defer s.setupMu.Unlock()
	need, err := s.SetupRequired(ctx)
	if err != nil {
		return User{}, Grant{}, err
	}
	if !need {
		return User{}, Grant{}, ErrSetupDone
	}
	u, err := s.CreateUser(ctx, cr.Name, cr.Password, true)
	if err != nil {
		return User{}, Grant{}, err
	}
	g, err := s.CreateSession(ctx, u.ID, c)
	if err != nil {
		return User{}, Grant{}, err
	}
	return u, g, nil
}

// CreateSession signs the user in on a client without a password, for
// callers that have already established who it is (device pairing).
func (s *Service) CreateSession(ctx context.Context, userID int64, c Client) (Grant, error) {
	return s.createSession(ctx, s.q, userID, c)
}

// createSession is CreateSession through q, which may be a transaction's.
func (s *Service) createSession(ctx context.Context, q *db.Queries, userID int64, c Client) (Grant, error) {
	if c.Kind != KindDevice || c.ForApproval != "" {
		c.Kind = KindBrowser
	}
	token, err := newToken()
	if err != nil {
		return Grant{}, err
	}
	id, err := newID()
	if err != nil {
		return Grant{}, err
	}
	exp := time.Now().Add(s.ttlFor(c.Kind))
	if c.ForApproval != "" {
		exp = time.Now().Add(ApprovalFor)
		if !c.Until.IsZero() && c.Until.Before(exp) {
			exp = c.Until
		}
	}
	if err := q.CreateSession(ctx, db.CreateSessionParams{
		TokenHash: hashToken(token), PublicID: id, UserID: userID, UserAgent: clip(c.UserAgent, 200),
		ExpiresAt: db.FormatTime(exp), Kind: c.Kind, DeviceKey: clip(c.DeviceKey, 64), Name: clip(c.Name, 64),
		Product: clip(c.Product, 64), Platform: clip(c.Platform, 32), Version: clip(c.Version, 32), LastIp: clientIP(ctx),
		Model: clip(c.Model, 64), ForApproval: c.ForApproval,
	}); err != nil {
		return Grant{}, err
	}
	return Grant{Token: token, SessionID: id, Kind: c.Kind, ExpiresAt: exp, ForApproval: c.ForApproval}, nil
}

// EndApproval signs out every sign-in made to approve the machine's
// request id (Client.ForApproval), whose request ended, and says whose
// sign-ins they were.
func (s *Service) EndApproval(ctx context.Context, id string) ([]int64, error) {
	if id == "" {
		return nil, nil
	}
	s.grantMu.Lock()
	defer s.grantMu.Unlock()
	rows, err := s.q.DeleteApprovalSessions(ctx, id)
	users := make([]int64, 0, len(rows))
	for _, r := range rows {
		delete(s.confirmed, r.PublicID)
		users = append(users, r.UserID)
	}
	return users, err
}

// EndEveryApproval signs out every sign-in made for an approval. The
// server calls it as it starts: requests to join are kept in memory, so
// the ones those sign-ins were for have ended.
func (s *Service) EndEveryApproval(ctx context.Context) error {
	s.grantMu.Lock()
	defer s.grantMu.Unlock()
	rows, err := s.q.DeleteEveryApprovalSession(ctx)
	for _, r := range rows {
		delete(s.confirmed, r.PublicID)
	}
	return err
}

func (s *Service) Logout(ctx context.Context, token string) error {
	s.grantMu.Lock()
	defer s.grantMu.Unlock()
	u, err := s.ValidateSession(ctx, token)
	if err != nil {
		return err
	}
	if err := s.q.DeleteSession(ctx, hashToken(token)); err != nil {
		return err
	}
	delete(s.confirmed, u.SignInID)
	return nil
}

// DeleteUser revokes pending grants together with the durable account.
func (s *Service) DeleteUser(ctx context.Context, id int64) error {
	s.grantMu.Lock()
	defer s.grantMu.Unlock()
	if err := s.q.DeleteUser(ctx, id); err != nil {
		return err
	}
	s.pair.forgetUser(id)
	s.forgetConfirmations(id)
	s.forgetSites() // its passkeys went with it
	return nil
}

// Sessions lists live sessions: the user's, or everyone's when userID is 0.
// current is the token of the session asking, which is marked as such.
func (s *Service) Sessions(ctx context.Context, userID int64, current string) ([]Session, error) {
	now := db.FormatTime(time.Now())
	var rows []db.ListSessionsRow
	if userID == 0 {
		var err error
		if rows, err = s.q.ListSessions(ctx, now); err != nil {
			return nil, err
		}
	} else {
		ur, err := s.q.ListUserSessions(ctx, db.ListUserSessionsParams{UserID: userID, ExpiresAt: now})
		if err != nil {
			return nil, err
		}
		for _, r := range ur {
			rows = append(rows, db.ListSessionsRow(r))
		}
	}
	cur := ""
	if current != "" {
		cur = hashToken(current)
	}
	keys, err := s.restoreKeySessions(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := make([]Session, 0, len(rows))
	for _, r := range rows {
		out = append(out, Session{
			ID: r.PublicID, UserID: r.UserID, UserName: r.UserName, Kind: r.Kind, Name: r.Name, Product: r.Product,
			Platform: r.Platform, Version: r.Version, Model: r.Model, DeviceID: r.DeviceKey, UserAgent: r.UserAgent, LastIP: r.LastIp,
			CreatedAt: db.ParseTime(r.CreatedAt), LastSeenAt: db.ParseTime(r.LastSeenAt), ExpiresAt: db.ParseTime(r.ExpiresAt),
			Current: cur != "" && r.TokenHash == cur, RestoreKey: keys[r.TokenHash],
		})
	}
	return out, nil
}

// SessionOwner returns the user a session belongs to.
func (s *Service) SessionOwner(ctx context.Context, id string) (int64, error) {
	uid, err := s.q.GetSessionOwner(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNoSession
	}
	return uid, err
}

// Revoke signs a session out by its public ID. Media tokens made from it
// stop working with it.
func (s *Service) Revoke(ctx context.Context, id string) error {
	s.grantMu.Lock()
	defer s.grantMu.Unlock()
	if err := s.q.DeleteSessionByPublicID(ctx, id); err != nil {
		return err
	}
	delete(s.confirmed, id)
	return nil
}

// ValidateSession checks revocation and expiry without extending the lifetime.
// Long-lived event streams use this before sending data and on keep-alives.
func (s *Service) ValidateSession(ctx context.Context, token string) (User, error) {
	if token == "" {
		return User{}, ErrUnauthenticated
	}
	return s.validateSessionHash(ctx, hashToken(token))
}

// validateSessionHash is ValidateSession for the hash of a token. A session
// that signed out or expired is ErrUnauthenticated; a database error is
// returned as it is, so a moment's SQLITE_BUSY does not sign anyone out.
func (s *Service) validateSessionHash(ctx context.Context, hash string) (User, error) {
	return s.sessionUser(ctx, hash, ErrUnauthenticated)
}

// Authenticate resolves a token to its user and slides the expiry forward
// at most once an hour.
func (s *Service) Authenticate(ctx context.Context, token string) (User, error) {
	u, _, err := s.authenticate(ctx, token)
	return u, err
}

// authenticate is Authenticate, also reporting whether it slid the
// session's expiry forward.
func (s *Service) authenticate(ctx context.Context, token string) (User, bool, error) {
	if token == "" {
		return User{}, false, ErrUnauthenticated
	}
	now := time.Now()
	row, err := s.q.GetSession(ctx, db.GetSessionParams{TokenHash: hashToken(token), ExpiresAt: db.FormatTime(now)})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return User{}, false, ErrUnauthenticated
		}
		return User{}, false, err
	}
	ip := clientIP(ctx)
	// Slide the expiry at most once an hour, and note a new address (but not
	// on every request of a client that alternates between two).
	since := now.Sub(db.ParseTime(row.LastSeenAt))
	// A sign-in for an approval keeps its expiry (TouchSession leaves it),
	// so its cookie, which lasts until the browser closes, isn't sent again.
	slid := false
	if since > time.Hour || (ip != "" && ip != row.LastIp && since > time.Minute) {
		slid = s.q.TouchSession(ctx, db.TouchSessionParams{LastSeenAt: db.FormatTime(now), ExpiresAt: db.FormatTime(now.Add(s.ttlFor(row.Kind))), LastIp: ip, TokenHash: row.TokenHash}) == nil &&
			row.ForApproval == ""
	}
	return sessionOwner(row), slid, nil
}

// Reap deletes expired sessions.
func (s *Service) Reap(ctx context.Context) error {
	// Codes that ran out unclaimed, whose approving sign-ins asked to end
	// with them, even while no device pairs.
	s.pair.mu.Lock()
	s.pair.pruneLocked(time.Now())
	s.pair.mu.Unlock()
	s.endApprovers(ctx)
	return s.q.DeleteExpiredSessions(ctx, db.FormatTime(time.Now()))
}

// SetCookie writes the session cookie. It is Secure when secure cookies are
// configured or the request came over HTTPS (directly or through a trusted
// proxy), so a cookie set over HTTPS is never sent back over plain HTTP.
func (s *Service) SetCookie(ctx context.Context, w http.ResponseWriter, token string) {
	s.setCookie(ctx, w, token, int(s.ttl.Seconds()))
}

// SetCookieUntilClosed writes the session cookie with no Max-Age or
// Expires, so the browser drops it when it closes: a sign-in for an
// approval's (Grant.ForApproval), whose session ends sooner anyway.
func (s *Service) SetCookieUntilClosed(ctx context.Context, w http.ResponseWriter, token string) {
	s.setCookie(ctx, w, token, 0)
}

func (s *Service) setCookie(ctx context.Context, w http.ResponseWriter, token string, maxAge int) {
	//nolint:gosec // G124: Secure follows auth.secure_cookies or HTTPS; a server on the LAN over plain HTTP must still keep people signed in.
	http.SetCookie(w, &http.Cookie{
		Name: CookieName, Value: token, Path: "/", HttpOnly: true, Secure: s.secureFor(ctx),
		SameSite: http.SameSiteLaxMode, MaxAge: maxAge,
	})
}

func (s *Service) ClearCookie(ctx context.Context, w http.ResponseWriter) {
	//nolint:gosec // G124: Secure follows auth.secure_cookies or HTTPS; a server on the LAN over plain HTTP must still keep people signed in.
	http.SetCookie(w, &http.Cookie{Name: CookieName, Value: "", Path: "/", HttpOnly: true, Secure: s.secureFor(ctx), SameSite: http.SameSiteLaxMode, MaxAge: -1})
}

func (s *Service) secureFor(ctx context.Context) bool {
	info, _ := netguard.From(ctx)
	return s.secure || info.HTTPS
}

// TokenFrom extracts the session token from an Authorization bearer header
// or, when the request has none, the cookie. A request with a bearer header
// is authenticated by that header alone: the cookie is not read, so a bad
// or empty bearer token never falls back to a browser's session. The API
// relies on that to let bearer requests from other origins past its
// cross-origin check (sameOrigin in internal/api).
func TokenFrom(r *http.Request) string {
	if t, ok := BearerToken(r); ok {
		return t
	}
	return cookieToken(r)
}

// BearerToken is the token in the request's Authorization: Bearer header,
// and whether the request has that header (its token may be empty). Other
// schemes, such as a reverse proxy's Basic sign-in, are not this server's.
func BearerToken(r *http.Request) (string, bool) {
	t, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	return strings.TrimSpace(t), ok
}

// cookieToken is the session token in the request's cookie, if any.
func cookieToken(r *http.Request) string {
	if c, err := r.Cookie(CookieName); err == nil {
		return c.Value
	}
	return ""
}

// MediaTokenFrom returns the access_token query parameter.
func MediaTokenFrom(r *http.Request) string { return r.URL.Query().Get(QueryParam) }

func userFromDB(u db.User) User { return User{ID: u.ID, Name: u.Name, IsAdmin: u.IsAdmin == 1} }

// sessionOwner is the user a session row belongs to.
func sessionOwner(r db.GetSessionRow) User {
	return User{ID: r.UserID, Name: r.Name, IsAdmin: r.IsAdmin == 1, SignInID: r.PublicID, Kind: r.Kind, ForApproval: r.ForApproval}
}

func newToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// newID makes a session's public ID: 16 hex characters.
func newID() (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// clientIP is the request's client address, from the netguard middleware,
// as sessions (lastIp), pairings and the bot check record it. It is ""
// when the client is unknown: behind a proxy missing from trusted proxies,
// the address netguard has is the proxy's, and like history, sessions show
// no address rather than the proxy's (netguard.ClientIP).
func clientIP(ctx context.Context) string { return netguard.ClientIP(ctx) }

// clip trims s and cuts it to at most n bytes without splitting a
// character (discovery's instanceName cuts names the same way).
func clip(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// ValidateSignIn rechecks an original sign-in without retaining its secret
// token or sliding its expiry. A second sign-in cannot revive its streams.
func (s *Service) ValidateSignIn(ctx context.Context, id string) (User, error) {
	row, err := s.q.GetActiveSessionByID(ctx, db.GetActiveSessionByIDParams{PublicID: id, ExpiresAt: db.FormatTime(time.Now())})
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrUnauthenticated
	}
	if err != nil {
		return User{}, err
	}
	return User{ID: row.UserID, Name: row.Name, IsAdmin: row.IsAdmin != 0, SignInID: row.PublicID}, nil
}
