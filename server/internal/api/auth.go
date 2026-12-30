package api

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"watchmymedia/server/internal/access"
	"watchmymedia/server/internal/activity"
	"watchmymedia/server/internal/auth"
	"watchmymedia/server/internal/challenge"
	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/livetv/guide/art"
	"watchmymedia/server/internal/logline"
	"watchmymedia/server/internal/netguard"
	"watchmymedia/server/internal/playback"
	"watchmymedia/server/internal/turnstile"
	"watchmymedia/server/internal/workers"
)

type AuthStatus struct {
	SetupRequired  bool       `json:"setupRequired" doc:"True until the first admin account is created."`
	User           *auth.User `json:"user,omitempty" doc:"The signed-in user, if any."`
	ForApproval    string     `json:"forApproval,omitempty" required:"false" doc:"The ID of the machine's request this sign-in was made only to approve (login's forApproval): it ends with the request. Absent for any other sign-in, while signed out, and on servers below API level 48. Once it ends, a route that needs a sign-in answers 401 approval-ended with how the request ended (ApprovalEnded)."`
	AdminAllowed   bool       `json:"adminAllowed" doc:"Whether this signed-in admin may administer here; for others, whether first-run setup works on this network."`
	AdminLimit     string     `json:"adminLimit,omitempty" required:"false" enum:"network,https"`
	OnAdminNetwork *bool      `json:"onAdminNetwork,omitempty" required:"false"`
	// AdminConfirmedUntil lets the web say how long risky actions away from
	// home go ahead without asking for the password again.
	AdminConfirmedUntil *time.Time `json:"adminConfirmedUntil,omitempty" required:"false" doc:"For a signed-in admin who entered their password again (confirmPassword) on this sign-in: when that confirmation runs out. Absent when there is none."`
	// TurnstileSiteKey is set while sign-in needs Cloudflare Turnstile, and
	// never for another check, so nothing renders Cloudflare's widget with
	// Google's key.
	TurnstileSiteKey string `json:"turnstileSiteKey,omitempty" doc:"Set while password sign-in and setup need a Cloudflare Turnstile token: render the widget with this site key and send its token as turnstileToken (or challengeToken). Absent while another check is on; see challenge."`
	// Challenge is the check sign-in needs now, whichever it is.
	Challenge    *ChallengeStatus `json:"challenge,omitempty" required:"false" doc:"Set while password sign-in and setup need a check: render the provider's widget with siteKey and send its token as challengeToken. Absent while sign-in protection is off, and on older servers."`
	Passkeys     bool             `json:"passkeys,omitempty" required:"false" doc:"Someone has a passkey for the address this request came to, so the sign-in page offers passkeys. Absent on older servers and while passkeys are off."`
	PasskeysHere int              `json:"passkeysHere,omitempty" required:"false" doc:"For a signed-in person: how many of their passkeys work at this address. Absent when none."`
	PasskeysOn   bool             `json:"passkeysOn,omitempty" required:"false" doc:"Passkeys are on on this server (config's auth.passkeys.disabled is not set), so Settings offers them. Absent on older servers and while they are off."`
	RestoreKeys  bool             `json:"restoreKeys,omitempty" required:"false" doc:"The Android app may enroll its restore key here and sign in with it on a new phone (an admin's switch, on by default). Absent while it is off, and on servers below API level 46."`
	// ConfirmedUntil is AdminConfirmedUntil for anyone signed in, so the
	// web can skip the step that asks again before adding a passkey.
	ConfirmedUntil *time.Time `json:"confirmedUntil,omitempty" required:"false" doc:"For anyone signed in who confirmed it's them on this sign-in (confirmPassword or confirmPasskey): when that runs out."`
	ConfirmedWith  string     `json:"confirmedWith,omitempty" required:"false" enum:"password,passkey" doc:"How confirmedUntil's confirmation was made. A passkey's lets changePassword go without the current password."`
}

// ChallengeStatus is the sign-in check a browser shows.
type ChallengeStatus struct {
	Provider string `json:"provider" doc:"turnstile (Cloudflare Turnstile) or recaptcha (Google reCAPTCHA's \"I'm not a robot\" checkbox). A plain string: a client that doesn't know the value can't show the check."`
	SiteKey  string `json:"siteKey" doc:"The site key to render the provider's widget with."`
}

type AuthStatusOutput struct{ Body AuthStatus }

type CredentialsInput struct {
	UserAgent string `header:"User-Agent" required:"false"`
	Body      struct {
		Name string `json:"name" minLength:"1" maxLength:"64"`
		// Older passwords may be shorter than new ones must be.
		Password       string `json:"password" minLength:"4" maxLength:"256"`
		TurnstileToken string `json:"turnstileToken,omitempty" maxLength:"2048" doc:"The sign-in check's token, required while /auth/status reports a challenge (or a turnstileSiteKey); challengeToken is the same, and takes longer tokens. Single use: get a new one for every attempt."`
		ChallengeToken string `json:"challengeToken,omitempty" required:"false" maxLength:"4096" doc:"The token of the check /auth/status reports in challenge (Cloudflare Turnstile or Google reCAPTCHA), required while it reports one. Single use: get a new one for every attempt."`
		// Client is sent by native apps. It signs in as a device: the session
		// token comes back in the body (for the Authorization: Bearer header)
		// instead of a cookie, and the session lasts much longer.
		Client *playback.Client `json:"client,omitempty" doc:"Native apps: sign in as this device and receive a bearer token instead of a cookie."`
		// ForApproval is in a sign-in's body for passkeys too.
		ForApproval string `json:"forApproval,omitempty" required:"false" pattern:"^[0-9a-f]{16}$" doc:"Sign in only to approve this machine's request to join (its id, as an approval link names it): the sign-in is a browser's, with an admin's authority, and ends when the request does (approved by anyone, turned away, its grant canceled, withdrawn or run out), ten minutes at most, however it is used. Its cookie has no Max-Age, so it ends with the browser too. 404 or 409 (approval-ended) when the request isn't waiting, and 403 (approval-needs-admin) for an account that isn't an admin's; either way nobody is signed in."`
	}
}

type SetupInput struct {
	UserAgent string `header:"User-Agent" required:"false"`
	Body      struct {
		Name           string           `json:"name" minLength:"1" maxLength:"64"`
		Password       string           `json:"password" minLength:"8" maxLength:"256"`
		TurnstileToken string           `json:"turnstileToken,omitempty" maxLength:"2048" doc:"The sign-in check's token, required while /auth/status reports a challenge (or a turnstileSiteKey); challengeToken is the same, and takes longer tokens."`
		ChallengeToken string           `json:"challengeToken,omitempty" required:"false" maxLength:"4096" doc:"The token of the check /auth/status reports in challenge, required while it reports one."`
		Client         *playback.Client `json:"client,omitempty" doc:"Native apps: sign in as this device and receive a bearer token instead of a cookie."`
	}
}

// SignIn is the signed-in user plus, for devices, the session token.
type SignIn struct {
	auth.User
	SessionID string     `json:"sessionId" doc:"Names this sign-in in the signed-in devices list."`
	Token     string     `json:"token,omitempty" doc:"Device sign-ins only: send as Authorization: Bearer on every request. Browsers get an HttpOnly cookie instead."`
	ExpiresAt *time.Time `json:"expiresAt,omitempty" doc:"Device sign-ins only: when the token lapses if unused; every use slides it forward."`
}

type UserOutput struct {
	SetCookie string `header:"Set-Cookie"`
	Body      SignIn
}

type LogoutOutput struct {
	SetCookie string `header:"Set-Cookie"`
}

type SessionsInput struct {
	All bool `query:"all" required:"false" doc:"Admins: everyone's sessions instead of your own."`
}

type SessionList struct {
	Items []auth.Session `json:"items" nullable:"false"`
}

type SessionListOutput struct{ Body SessionList }

type SessionIDPathInput struct {
	ID string `path:"id" pattern:"^[0-9a-f]{16}$"`
}

type ConfirmPasswordInput struct {
	Body struct {
		Password string `json:"password" maxLength:"256"`
	}
}

type ChangePasswordInput struct {
	Body struct {
		Current string `json:"current,omitempty" required:"false" maxLength:"256" doc:"Your current password. Leave it out within ten minutes of confirming it's you with a passkey (confirmPasskey)."`
		New     string `json:"new" minLength:"8" maxLength:"256"`
	}
}

type ResetUserPasswordInput struct {
	ID   int64 `path:"id"`
	Body struct {
		Password       string `json:"password" minLength:"8" maxLength:"256" doc:"The new password; the account's existing password is not needed."`
		RemovePasskeys bool   `json:"removePasskeys,omitempty" required:"false" doc:"Also remove the account's passkeys, for an account someone else may have got into. Absent keeps them."`
	}
}

type UserList struct {
	Items []Account `json:"items" nullable:"false"`
}

// Account is a user as the admin's user list shows it.
type Account struct {
	auth.User
	RecordHistory bool  `json:"recordHistory" doc:"Plays are kept in history; off, they show only in Now playing."`
	SeerrUserID   int64 `json:"seerrUserId,omitempty" required:"false" doc:"The Seerr user this person requests as; absent when not linked."`
	Passkeys      int64 `json:"passkeys,omitempty" required:"false" doc:"How many passkeys this person has, at every address. Absent when none."`
	// Limits is what the person can watch, in a line; absent without limits.
	Limits *LimitSummary `json:"limits,omitempty" required:"false" doc:"What the person can watch, when an admin has limited it (getUserLimits has the whole of it). Absent: no limits."`
}

type AccountOutput struct{ Body Account }

type UpdateUserInput struct {
	ID   int64 `path:"id"`
	Body struct {
		RecordHistory *bool  `json:"recordHistory,omitempty"`
		SeerrUserID   *int64 `json:"seerrUserId,omitempty" required:"false" minimum:"0" doc:"Link this person to a Seerr user (from listSeerrUsers) to request through Seerr; 0 unlinks."`
	}
}

func accountFromDB(r db.User) Account {
	a := Account{ID: r.ID, Name: r.Name, IsAdmin: r.IsAdmin == 1, RecordHistory: r.RecordHistory == 1}
	if r.SeerrUserID != nil {
		a.SeerrUserID = *r.SeerrUserID
	}
	return a
}

type UserListOutput struct{ Body UserList }

type CreateUserInput struct {
	Body struct {
		Name     string `json:"name" minLength:"1" maxLength:"64"`
		Password string `json:"password" minLength:"8" maxLength:"256"`
		IsAdmin  bool   `json:"isAdmin" required:"false"`
		// Limits exist from the account's first moment, so a new person
		// never sees more than they should, even briefly.
		Limits *UserLimits `json:"limits,omitempty" required:"false" doc:"What the new person can watch (not for an admin). Absent: no limits."`
	}
}

type CreateUserOutput struct {
	Status int
	Body   auth.User
}

// MediaToken is defined in auth, so a playback decision can carry one too.
type MediaToken = auth.MediaToken

type MediaTokenOutput struct{ Body MediaToken }

type UserIDInput struct {
	ID int64 `path:"id"`
}

// currentUser returns the user the middleware authenticated.
func currentUser(ctx context.Context) (auth.User, error) {
	u, ok := auth.UserFrom(ctx)
	if !ok {
		return auth.User{}, huma.Error401Unauthorized("sign in required")
	}
	return u, nil
}

func requireAdmin(ctx context.Context) (auth.User, error) {
	u, err := currentUser(ctx)
	if err != nil {
		return u, err
	}
	if !u.IsAdmin {
		return u, huma.Error403Forbidden("admin only")
	}
	return u, adminNetwork(ctx)
}

// adminNetwork refuses a request from where admin settings are off.
func adminNetwork(ctx context.Context) error {
	if netguard.AdminAllowed(ctx) {
		return nil
	}
	if i, _ := netguard.From(ctx); !i.RemoteAdmin {
		return errAdminNetwork
	}
	return errAdminHTTPS
}

var (
	errAdminNetwork = huma.Error403Forbidden("admin settings are off away from your home network or tailnet; an admin there can turn them on in Settings › Security")
	errAdminHTTPS   = huma.Error403Forbidden("admin settings away from your home network or tailnet need HTTPS")
)

// effectiveAdmin reports whether u acts as an admin on this request: an
// admin account with access on this request, as requireAdmin checks.
func effectiveAdmin(ctx context.Context, u auth.User) bool {
	return u.IsAdmin && netguard.AdminAllowed(ctx)
}

// adminOnly is the operation metadata key adminOp sets, so tests can find
// every admin operation (TestAdminOperationsRefuseMembers).
const adminOnly = "wmm.adminOnly"

// adminOp limits an operation to admins with access on this request
// (requireAdmin), checked before its input is read.
func adminOp(api huma.API, op huma.Operation) huma.Operation {
	return guardedOp(api, op, adminOnThisRequest)
}

// adminOnThisRequest refuses a request that isn't an admin's own.
func adminOnThisRequest(ctx context.Context) error {
	if access.SeenAs(ctx) != 0 {
		return huma.Error403Forbidden("admin settings are off while seeing the server as someone else")
	}
	_, err := requireAdmin(ctx)
	return err
}

// guardedOp limits an operation to the requests allow lets through, which
// are an admin's, checked before its input is read.
func guardedOp(api huma.API, op huma.Operation, allow func(context.Context) error) huma.Operation {
	op.Metadata = maps.Clone(op.Metadata)
	if op.Metadata == nil {
		op.Metadata = map[string]any{}
	}
	op.Metadata[adminOnly] = true
	op.Middlewares = append(op.Middlewares, func(ctx huma.Context, next func(huma.Context)) {
		if err := allow(ctx.Context()); err != nil {
			status := http.StatusForbidden
			if se, ok := errors.AsType[huma.StatusError](err); ok {
				status = se.GetStatus()
			}
			_ = huma.WriteErr(api, ctx, status, err.Error())
			return
		}
		next(ctx)
	})
	return op
}

// throttled turns a login throttle into a 429 with Retry-After and passes
// other errors through.
func throttled(err error) error {
	var te *auth.ThrottledError
	if !errors.As(err, &te) {
		return err
	}
	secs := strconv.Itoa(int(math.Ceil(te.RetryAfter.Seconds())))
	return huma.ErrorWithHeaders(huma.Error429TooManyRequests(te.Error()), http.Header{"Retry-After": {secs}})
}

// signInError turns what can go wrong signing in into a status. Its
// messages are the same for unknown names and wrong passwords.
func signInError(ctx context.Context, deps Deps, err error) error {
	var ie *auth.InvalidError
	switch {
	case errors.Is(err, auth.ErrInvalidCredentials):
		return huma.Error401Unauthorized("invalid name or password")
	case errors.Is(err, challenge.ErrRejected):
		// The provider's codes say why (an expired or reused token, a
		// widget for another site), which is how a wrong site key shows.
		ip, network := clientForLog(ctx)
		deps.Log.InfoContext(ctx, "sign-in check did not pass", "err", logline.Own(err.Error()), "ip", ip, "network", network)
		return problem(http.StatusForbidden, signInCheckFailedType, challenge.Public(err))
	case errors.Is(err, challenge.ErrOverQuota):
		// Fails closed, like an outage: a check that waves everyone through
		// once its free checks are used up would be no check under attack.
		deps.Log.WarnContext(ctx, "sign-in check over its free monthly limit: password sign-in is refused until a check passes; link billing with the provider, or switch the check", "err", logline.Own(err.Error()))
		return otherService("the sign-in check", problem(http.StatusServiceUnavailable, signInCheckOverQuotaType, challenge.Public(err)))
	case errors.Is(err, challenge.ErrUnavailable):
		// Fails closed: without the provider's answer the check cannot pass.
		deps.Log.WarnContext(ctx, "sign-in check failed", "err", logline.Own(err.Error()))
		return otherService("the sign-in check", problem(http.StatusServiceUnavailable, signInCheckUnavailableType, challenge.Public(err)))
	case errors.As(err, &ie):
		return huma.Error422UnprocessableEntity(ie.Reason)
	case errors.Is(err, auth.ErrApprovalNeedsAdmin):
		return problem(http.StatusForbidden, approvalNeedsAdminType, err.Error())
	}
	return throttled(err)
}

// challengeToken is the check's token from either field: challengeToken,
// else turnstileToken, which released clients send for either check.
func challengeToken(token, turnstileToken string) string {
	if token != "" {
		return token
	}
	return turnstileToken
}

// inputError shows an *auth.InvalidError as a 422 and passes other errors
// through (unexpected ones become a bare 500).
func inputError(err error) error {
	if ie, ok := errors.AsType[*auth.InvalidError](err); ok {
		return huma.Error422UnprocessableEntity(ie.Reason)
	}
	return throttled(err)
}

// cookieHeader renders the Set-Cookie value huma puts on the response.
func cookieHeader(ctx context.Context, deps Deps, token string, clear bool) string {
	rec := httptestRecorder{}
	if clear {
		deps.Auth.ClearCookie(ctx, &rec)
	} else {
		deps.Auth.SetCookie(ctx, &rec, token)
	}
	return rec.header.Get("Set-Cookie")
}

type httptestRecorder struct{ header http.Header }

func (r *httptestRecorder) Header() http.Header {
	if r.header == nil {
		r.header = http.Header{}
	}
	return r.header
}
func (r *httptestRecorder) Write([]byte) (int, error) { return 0, nil }
func (r *httptestRecorder) WriteHeader(int)           {}

func registerAuth(h huma.API, deps Deps) {
	huma.Register(h, huma.Operation{
		OperationID: "getAuthStatus",
		Method:      http.MethodGet,
		Path:        Prefix + "/auth/status",
		Summary:     "Whether setup is needed and who is signed in",
		Tags:        []string{"auth"},
	}, func(ctx context.Context, _ *struct{}) (*AuthStatusOutput, error) {
		out := &AuthStatusOutput{}
		out.Body.AdminAllowed = netguard.Trusted(ctx)
		if deps.Auth == nil {
			return out, nil
		}
		need, err := deps.Auth.SetupRequired(ctx)
		if err != nil {
			return nil, err
		}
		out.Body.SetupRequired = need
		if u, ok := auth.UserFrom(ctx); ok {
			out.Body.ForApproval = u.ForApproval
			u.MaxQuality = access.From(ctx).MaxQuality()
			u.AI = aiStatusFor(ctx, deps, u)
			u.FeaturesSeen = featuresSeenFor(ctx, deps, u)
			out.Body.User = &u
			confirmed, ok := deps.Auth.Confirmation(u)
			if ok {
				out.Body.ConfirmedUntil, out.Body.ConfirmedWith = &confirmed.Until, "password"
				if confirmed.ByPasskey {
					out.Body.ConfirmedWith = "passkey"
				}
			}
			here, err := deps.Auth.PasskeysHere(ctx, u.ID, host(ctx, deps))
			if err != nil {
				return nil, err
			}
			out.Body.PasskeysHere = int(here)
			if u.IsAdmin {
				trusted := netguard.Trusted(ctx)
				out.Body.OnAdminNetwork = &trusted
				if ok {
					until := confirmed.Until
					out.Body.AdminConfirmedUntil = &until
				}
				out.Body.AdminAllowed = netguard.AdminAllowed(ctx)
				if !out.Body.AdminAllowed {
					out.Body.AdminLimit = "https"
					if !deps.Net.RemoteAdmin() {
						out.Body.AdminLimit = "network"
					}
				}
			}
		}
		if p, site := deps.Challenge.On(); p != nil {
			out.Body.Challenge = &ChallengeStatus{Provider: p.Name(), SiteKey: site}
			if p.Name() == turnstile.Name {
				out.Body.TurnstileSiteKey = site
			}
		}
		out.Body.Passkeys = deps.Auth.SiteHasPasskeys(ctx, passkeyHost(ctx, deps))
		out.Body.PasskeysOn = deps.Auth.PasskeysOn()
		out.Body.RestoreKeys = deps.Auth.RestoreKeysOn()
		return out, nil
	})

	huma.Register(h, huma.Operation{
		OperationID:   "setup",
		Method:        http.MethodPost,
		Path:          Prefix + "/setup",
		Summary:       "Create the first admin account and sign in",
		Description:   "Only while no account exists, and only from an admin network. Needs challengeToken while sign-in protection is on (/auth/status has a challenge).",
		Tags:          []string{"auth"},
		DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, in *SetupInput) (*UserOutput, error) {
		if deps.Auth == nil {
			return nil, huma.Error503ServiceUnavailable("auth not configured")
		}
		need, err := deps.Auth.SetupRequired(ctx)
		if err != nil {
			return nil, err
		}
		if !need {
			return nil, huma.Error409Conflict("setup already completed")
		}
		// Whoever finishes setup becomes the admin, so a freshly exposed
		// server must not let the internet claim it.
		if !netguard.Trusted(ctx) {
			return nil, huma.Error403Forbidden("finish setup from your home network or tailnet")
		}
		cr := auth.Credentials{Name: in.Body.Name, Password: in.Body.Password, Challenge: challengeToken(in.Body.ChallengeToken, in.Body.TurnstileToken)}
		user, grant, err := deps.Auth.Setup(ctx, cr, sessionClient(in.Body.Client, in.UserAgent))
		if errors.Is(err, auth.ErrSetupDone) {
			return nil, huma.Error409Conflict("setup already completed")
		}
		if err != nil {
			return nil, signInError(ctx, deps, err)
		}
		return signInOutput(ctx, deps, user, grant), nil
	})

	huma.Register(h, huma.Operation{
		OperationID: "login",
		Method:      http.MethodPost,
		Path:        loginPath,
		Summary:     "Sign in",
		Description: "401 for a wrong name or password alike; 429 with Retry-After after repeated failures for a name or from an address. " +
			"While sign-in protection is on (/auth/status has a challenge: Cloudflare Turnstile or Google reCAPTCHA) every password sign-in needs challengeToken (or turnstileToken): 403 when it does not pass, 503 when the check's provider cannot be reached or, for reCAPTCHA, Google's free checks for the month are used up. " +
			"Native apps cannot show the widget, so they sign in by pairing then (/auth/pair, opening linkPath in a browser on a phone). " +
			"forApproval signs a browser in only to approve a machine asking to join, until the request ends.",
		Tags: []string{"auth"},
	}, func(ctx context.Context, in *CredentialsInput) (*UserOutput, error) {
		if deps.Auth == nil {
			return nil, huma.Error503ServiceUnavailable("auth not configured")
		}
		cr := auth.Credentials{Name: in.Body.Name, Password: in.Body.Password, Challenge: challengeToken(in.Body.ChallengeToken, in.Body.TurnstileToken)}
		client, err := forApproval(deps, in.Body.ForApproval, sessionClient(in.Body.Client, in.UserAgent))
		if err != nil {
			return nil, err
		}
		user, grant, err := deps.Auth.Login(ctx, cr, client)
		if err != nil {
			return nil, signInError(ctx, deps, err)
		}
		if err := endWithRequest(ctx, deps, grant); err != nil {
			return nil, err
		}
		return signInOutput(ctx, deps, user, grant), nil
	})

	huma.Register(h, huma.Operation{
		OperationID: "confirmPassword", Method: http.MethodPost, Path: Prefix + "/auth/confirm",
		Summary: "Confirm your password for sensitive admin actions for ten minutes", Tags: []string{"auth"}, DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *ConfirmPasswordInput) (*struct{}, error) {
		u, err := currentUser(ctx)
		if err != nil {
			return nil, err
		}
		if deps.Auth == nil {
			return nil, huma.Error503ServiceUnavailable("auth not configured")
		}
		err = deps.Auth.ConfirmPassword(ctx, u, in.Body.Password)
		if !netguard.Trusted(ctx) {
			msg := "password confirmed away from home"
			if err != nil {
				msg = "password confirmation failed away from home"
				if _, ok := errors.AsType[*auth.ThrottledError](err); ok {
					msg = "password confirmation throttled away from home"
				}
			}
			setAdminAudit(ctx, u, "confirmPassword", nil, msg, slog.LevelInfo)
		}
		if errors.Is(err, auth.ErrInvalidCredentials) {
			return nil, huma.Error401Unauthorized("password is wrong")
		}
		if errors.Is(err, auth.ErrUnauthenticated) {
			return nil, huma.Error401Unauthorized("sign in required")
		}
		return nil, throttled(err)
	})

	huma.Register(h, huma.Operation{
		OperationID:   "logout",
		Method:        http.MethodPost,
		Path:          Prefix + "/auth/logout",
		Summary:       "Sign out",
		Description:   "Ends the session the request was made with, whether it came as the cookie or as a bearer token.",
		Tags:          []string{"auth"},
		DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, _ *struct{}) (*LogoutOutput, error) {
		if token, ok := auth.SessionTokenFrom(ctx); ok && deps.Auth != nil {
			_ = deps.Auth.Logout(ctx, token)
			if u, ok := auth.UserFrom(ctx); ok {
				publishSessionsChanged(deps, u.ID)
			}
		}
		return &LogoutOutput{SetCookie: cookieHeader(ctx, deps, "", true)}, nil
	})

	huma.Register(h, huma.Operation{
		OperationID: "listSessions",
		Method:      http.MethodGet,
		Path:        Prefix + "/auth/sessions",
		Summary:     "Signed-in browsers and devices",
		Description: "Your sessions, newest activity first; admins may ask for everyone's with all=true.",
		Tags:        []string{"auth"},
	}, func(ctx context.Context, in *SessionsInput) (*SessionListOutput, error) {
		u, err := currentUser(ctx)
		if err != nil {
			return nil, err
		}
		userID := u.ID
		if in.All {
			if _, err := requireAdmin(ctx); err != nil {
				return nil, err
			}
			userID = 0
		}
		current, _ := auth.SessionTokenFrom(ctx)
		items, err := deps.Auth.Sessions(ctx, userID, current)
		if err != nil {
			return nil, err
		}
		return &SessionListOutput{Body: SessionList{Items: items}}, nil
	})

	huma.Register(h, huma.Operation{
		OperationID:   "revokeSession",
		Method:        http.MethodDelete,
		Path:          Prefix + "/auth/sessions/{id}",
		Summary:       "Sign out a browser or device",
		Description:   "Your own sessions, or anyone's for admins. Media tokens made from the session stop working too.",
		Tags:          []string{"auth"},
		DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *SessionIDPathInput) (*struct{}, error) {
		u, err := currentUser(ctx)
		if err != nil {
			return nil, err
		}
		owner, err := deps.Auth.SessionOwner(ctx, in.ID)
		if errors.Is(err, auth.ErrNoSession) {
			return nil, huma.Error404NotFound("session not found")
		}
		if err != nil {
			return nil, err
		}
		if owner != u.ID {
			if !u.IsAdmin {
				return nil, huma.Error404NotFound("session not found")
			}
			if _, err := requireAdmin(ctx); err != nil {
				return nil, err
			}
		}
		if err := deps.Auth.Revoke(ctx, in.ID); err != nil {
			return nil, err
		}
		publishSessionsChanged(deps, owner)
		return nil, nil
	})

	huma.Register(h, huma.Operation{
		OperationID: "createMediaToken",
		Method:      http.MethodPost,
		Path:        Prefix + "/auth/media-token",
		Summary:     "Get a short-lived token for media URLs",
		Description: "For players that cannot send a cookie or Authorization header. The token works only on media routes, expires after a few hours, and stops working when this session signs out. Session tokens are never accepted in URLs. HLS playlists fetched with a token pass it on to their segments.",
		Tags:        []string{"auth"},
	}, func(ctx context.Context, _ *struct{}) (*MediaTokenOutput, error) {
		if _, err := currentUser(ctx); err != nil {
			return nil, err
		}
		session, ok := auth.SessionTokenFrom(ctx)
		if !ok {
			return nil, huma.Error401Unauthorized("sign in with a session to get a media token")
		}
		mt, err := deps.Auth.MediaTokenFor(ctx, session)
		if err != nil {
			return nil, huma.Error401Unauthorized("sign in required")
		}
		return &MediaTokenOutput{Body: mt}, nil
	})

	huma.Register(h, huma.Operation{
		OperationID: "getMe",
		Method:      http.MethodGet,
		Path:        Prefix + "/auth/me",
		Summary:     "The signed-in user",
		Tags:        []string{"auth"},
	}, func(ctx context.Context, _ *struct{}) (*struct{ Body auth.User }, error) {
		u, err := currentUser(ctx)
		if err != nil {
			return nil, err
		}
		u.MaxQuality = access.From(ctx).MaxQuality()
		u.AI = aiStatusFor(ctx, deps, u)
		u.FeaturesSeen = featuresSeenFor(ctx, deps, u)
		return &struct{ Body auth.User }{Body: u}, nil
	})

	huma.Register(h, huma.Operation{
		OperationID:   "changePassword",
		Method:        http.MethodPut,
		Path:          Prefix + "/auth/password",
		Summary:       "Change your own password (signs out other devices)",
		Tags:          []string{"auth"},
		DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *ChangePasswordInput) (*struct{}, error) {
		u, err := currentUser(ctx)
		if err != nil {
			return nil, err
		}
		// A passkey that asked for a fingerprint, face or PIN on this sign-in
		// in the last ten minutes stands in for a forgotten password.
		byPasskey := in.Body.Current == "" && deps.Auth.ConfirmedByPasskey(u)
		if !byPasskey {
			if _, err := deps.Auth.CheckPassword(ctx, u.Name, in.Body.Current); err != nil {
				if errors.Is(err, auth.ErrInvalidCredentials) {
					return nil, huma.Error401Unauthorized("current password is wrong")
				}
				return nil, throttled(err)
			}
		}
		current, _ := auth.SessionTokenFrom(ctx)
		if err := deps.Auth.ChangePassword(ctx, u.ID, in.Body.New, current, false); err != nil {
			return nil, inputError(err)
		}
		if byPasskey {
			logBy(ctx, deps.Log, slog.LevelInfo, "password changed with a passkey in place of the current one", u)
		}
		publishSessionsChanged(deps, u.ID)
		return nil, nil
	})

	huma.Register(h, adminOp(h, huma.Operation{
		OperationID: "listUsers",
		Method:      http.MethodGet,
		Path:        Prefix + "/users",
		Summary:     "List accounts (admin)",
		Tags:        []string{"users"},
	}), func(ctx context.Context, _ *struct{}) (*UserListOutput, error) {
		rows, err := deps.Queries.ListUsers(ctx)
		if err != nil {
			return nil, err
		}
		counts, err := deps.Queries.CountPasskeysByUser(ctx)
		if err != nil {
			return nil, err
		}
		keys := make(map[int64]int64, len(counts))
		for _, c := range counts {
			keys[c.UserID] = c.Passkeys
		}
		summaries, err := limitSummaries(ctx, deps)
		if err != nil {
			return nil, err
		}
		out := &UserListOutput{Body: UserList{Items: make([]Account, 0, len(rows))}}
		for _, r := range rows {
			a := accountFromDB(r)
			a.Passkeys = keys[r.ID]
			a.Limits = summaries[r.ID]
			out.Body.Items = append(out.Body.Items, a)
		}
		return out, nil
	})

	huma.Register(h, adminOp(h, huma.Operation{
		OperationID: "updateUser",
		Method:      http.MethodPatch,
		Path:        Prefix + "/users/{id}",
		Summary:     "Change an account (admin)",
		Description: "recordHistory off keeps the user's plays out of history from now on; they still show in Now playing. seerrUserId is checked against Seerr's users.",
		Tags:        []string{"users"},
	}), func(ctx context.Context, in *UpdateUserInput) (*AccountOutput, error) {
		if _, err := deps.Queries.GetUser(ctx, in.ID); err != nil {
			return nil, notFound(err, "user not found")
		}
		if in.Body.RecordHistory != nil {
			v := int64(0)
			if *in.Body.RecordHistory {
				v = 1
			}
			if err := deps.Queries.SetUserRecordHistory(ctx, db.SetUserRecordHistoryParams{RecordHistory: v, ID: in.ID}); err != nil {
				return nil, err
			}
		}
		if in.Body.SeerrUserID != nil {
			if deps.Integrations == nil {
				return nil, huma.Error503ServiceUnavailable("integrations are off")
			}
			if err := deps.Integrations.LinkSeerrUser(ctx, in.ID, *in.Body.SeerrUserID); err != nil {
				return nil, integrationError(err)
			}
		}
		u, err := deps.Queries.GetUser(ctx, in.ID)
		if err != nil {
			return nil, err
		}
		return &AccountOutput{Body: accountFromDB(u)}, nil
	})

	huma.Register(h, adminOp(h, huma.Operation{
		OperationID:   "resetUserPassword",
		Method:        http.MethodPut,
		Path:          Prefix + "/users/{id}/password",
		Summary:       "Reset another account's password (admin)",
		Description:   "Signs out all of the account's browsers and devices and cancels pending device approvals. Use changePassword for your own account. Away from trusted networks requires HTTPS and password confirmation.",
		Tags:          []string{"users"},
		DefaultStatus: http.StatusNoContent,
	}), func(ctx context.Context, in *ResetUserPasswordInput) (*struct{}, error) {
		if err := requireConfirmed(ctx, deps, "resetUserPassword", in.ID); err != nil {
			return nil, err
		}
		me, err := currentUser(ctx)
		if err != nil {
			return nil, err
		}
		if me.ID == in.ID {
			return nil, huma.Error409Conflict("change your own password under Account & devices")
		}
		target, err := deps.Queries.GetUser(ctx, in.ID)
		if err != nil {
			return nil, notFound(err, "user not found")
		}
		// The person's own AI key goes first: whoever sets a password for
		// an account must not gain its key with it.
		if err := forgetAIKey(ctx, deps, in.ID); err != nil {
			return nil, err
		}
		removed, err := deps.Auth.ResetPassword(ctx, in.ID, in.Body.Password, in.Body.RemovePasskeys)
		if err != nil {
			return nil, inputError(err)
		}
		// Logged wherever the admin is, as removing someone's passkeys is:
		// the away-from-home audit line covers only the reset itself.
		if in.Body.RemovePasskeys {
			logBy(ctx, deps.Log, slog.LevelInfo, "passkeys removed by an admin's password reset", me, "target", target.Name, "target_id", target.ID, "removed", removed)
		}
		publishSessionsChanged(deps, in.ID)
		return nil, nil
	})

	huma.Register(h, adminOp(h, huma.Operation{
		OperationID:   "createUser",
		Method:        http.MethodPost,
		Path:          Prefix + "/users",
		Summary:       "Create an account (admin)",
		Tags:          []string{"users"},
		DefaultStatus: http.StatusCreated,
	}), func(ctx context.Context, in *CreateUserInput) (*CreateUserOutput, error) {
		if in.Body.IsAdmin {
			if err := requireConfirmed(ctx, deps, "createUser", nil); err != nil {
				return nil, err
			}
			if in.Body.Limits != nil {
				return nil, huma.Error422UnprocessableEntity("admins can't be limited: an admin manages everything")
			}
		}
		var limits *access.Limits
		if in.Body.Limits != nil {
			var err error
			if limits, err = readLimits(ctx, deps, *in.Body.Limits); err != nil {
				return nil, err
			}
			if err := foldersExist(ctx, deps, limits); err != nil {
				return nil, err
			}
		}
		u, err := deps.Auth.CreateUser(ctx, in.Body.Name, in.Body.Password, in.Body.IsAdmin)
		if err != nil {
			return nil, inputError(err)
		}
		if limits != nil {
			me, err := currentUser(ctx)
			if err != nil {
				return nil, err
			}
			if _, err := deps.Access.Save(ctx, u.ID, me.ID, limits, 0); err != nil {
				// The account must not exist without the limits it was
				// made with.
				_ = deps.Auth.DeleteUser(ctx, u.ID)
				return nil, limitsSaveError(err)
			}
		}
		setAdminAuditTarget(ctx, u.ID)
		return &CreateUserOutput{Status: http.StatusCreated, Body: u}, nil
	})

	huma.Register(h, adminOp(h, huma.Operation{
		OperationID:   "deleteUser",
		Method:        http.MethodDelete,
		Path:          Prefix + "/users/{id}",
		Summary:       "Delete an account and its watch history (admin)",
		Tags:          []string{"users"},
		DefaultStatus: http.StatusNoContent,
	}), func(ctx context.Context, in *UserIDInput) (*struct{}, error) {
		if err := requireConfirmed(ctx, deps, "deleteUser", in.ID); err != nil {
			return nil, err
		}
		me, err := currentUser(ctx)
		if err != nil {
			return nil, err
		}
		if me.ID == in.ID {
			return nil, huma.Error409Conflict("you cannot delete your own account")
		}
		if deps.Access != nil {
			defer deps.Access.Forget(in.ID)
		}
		if _, err := deps.Queries.GetUser(ctx, in.ID); err != nil {
			return nil, notFound(err, "user not found")
		}
		if err := forgetAIKey(ctx, deps, in.ID); err != nil {
			return nil, err
		}
		if err := deps.Auth.DeleteUser(ctx, in.ID); err != nil {
			return nil, err
		}
		publishSessionsChanged(deps, in.ID)
		if deps.Activity != nil {
			deps.Activity.ForgetUser(in.ID)
		}
		return nil, nil
	})
}

// sessionClient describes the browser or device signing in. Without a
// client it is a browser session named from its user agent.
func sessionClient(c *playback.Client, userAgent string) auth.Client {
	if c == nil {
		d := activity.DeviceFrom("", "", "", "", "", userAgent)
		return auth.Client{Kind: auth.KindBrowser, Name: d.Name, Product: d.Product, Platform: d.Platform, UserAgent: userAgent}
	}
	d := activity.DeviceFrom(c.DeviceID, c.Name, c.Product, c.Platform, c.Version, userAgent)
	return auth.Client{Kind: auth.KindDevice, DeviceKey: d.Key, Name: d.Name, Product: d.Product, Platform: d.Platform, Version: d.Version,
		Model: strings.TrimSpace(c.Model), UserAgent: userAgent}
}

// signInOutput hands a browser its cookie and a device its token.
func signInOutput(ctx context.Context, deps Deps, u auth.User, g auth.Grant) *UserOutput {
	out := &UserOutput{Body: SignIn{User: u, SessionID: g.SessionID}}
	if g.Kind == auth.KindDevice {
		exp := g.ExpiresAt.UTC().Truncate(time.Second)
		out.Body.Token, out.Body.ExpiresAt = g.Token, &exp
		return out
	}
	if g.ForApproval != "" {
		rec := httptestRecorder{}
		deps.Auth.SetCookieUntilClosed(ctx, &rec, g.Token)
		out.SetCookie = rec.header.Get("Set-Cookie")
		return out
	}
	out.SetCookie = cookieHeader(ctx, deps, g.Token, false)
	return out
}

// forApproval is the client of a sign-in made only to approve the
// machine's request id (the body's forApproval), which ends with it: no
// later than the request runs out. It is refused, before any password is
// checked, when the request isn't waiting.
func forApproval(deps Deps, id string, c auth.Client) (auth.Client, error) {
	if id == "" {
		return c, nil
	}
	if deps.Workers == nil {
		return c, problem(http.StatusNotFound, approvalEndedType, workers.ErrNoSuchRequest.Error())
	}
	until, err := deps.Workers.WaitingUntil(id)
	if err != nil {
		return c, approvalEnded(http.StatusNotFound, err)
	}
	c.ForApproval, c.Until = id, until
	return c, nil
}

// endWithRequest has the sign-in g, when it was made for an approval,
// end with its request, and keeps how the request ended for its browser's
// next request (approval-ended's outcome). A request that ended while the
// person signed in has the sign-in end at once, refused with 409.
func endWithRequest(ctx context.Context, deps Deps, g auth.Grant) error {
	if g.ForApproval == "" {
		return nil
	}
	id := g.ForApproval
	ctx = context.WithoutCancel(ctx)
	signOut := func() {
		users, err := deps.Auth.EndApproval(ctx, id)
		if err != nil {
			deps.Log.WarnContext(ctx, "couldn't end a sign-in for a worker request's approval", "request", id, "err", err)
		}
		for _, u := range slices.Compact(slices.Sorted(slices.Values(users))) {
			publishSessionsChanged(deps, u)
		}
	}
	// How the request ended is kept before the sign-in goes. Its grant
	// cancelled, the request still waits, and tells again, in order, how
	// it ends (ForApproval).
	deps.approvals.add(g.Token, id, g.ExpiresAt)
	if err := deps.Workers.ForApproval(id, func(how workers.Ended) { deps.approvals.end(g.Token, how); signOut() }); err != nil {
		deps.approvals.forget(g.Token)
		signOut()
		return approvalEnded(http.StatusConflict, err)
	}
	return nil
}

// approvalEnded refuses a sign-in for the approval of a request that
// isn't waiting.
func approvalEnded(status int, err error) error {
	if errors.Is(err, workers.ErrNoSuchRequest) {
		return problem(status, approvalEndedType, "the machine's request isn't waiting any more: it was approved, turned away, withdrawn or ran out")
	}
	return err
}

// loginPath is the password sign-in.
const loginPath = Prefix + "/auth/login"

// exemptPath lists API paths that work without a session.
func exemptPath(p string) bool {
	if !strings.HasPrefix(p, Prefix+"/") {
		return true // SPA assets and routes
	}
	switch p {
	case Prefix + "/health", Prefix + "/auth/status", loginPath, Prefix + "/setup", Prefix + "/playback/local", DocsPath, OpenAPIPath + ".json", OpenAPIPath + ".yaml",
		pairStartPath, pairClaimPath, Prefix + "/server", passkeySignInOptionsPath, passkeySignInPath,
		restoreKeySignInOptionsPath, restoreKeySignInPath:
		return true
	}
	// Radarr's and Sonarr's webhooks sign in with the connection's token.
	if strings.HasPrefix(p, Prefix+"/integrations/") && strings.HasSuffix(p, "/webhook") {
		return true
	}
	// The routes of machines converting for this server are answered in
	// front of this router, with tokens of their own, and only when the
	// server has a workers key: without one they are not found.
	return strings.HasPrefix(p, Prefix+"/schemas") || strings.HasPrefix(p, Prefix+"/worker/")
}

// mediaPath lists routes players fetch directly, where the token may ride
// in the query string: streams, sessions, subtitles, artwork, seek
// thumbnail sheets and the frame an answer while watching is about. Offline download routes are not among them: only their
// own offline tokens (offlineRoute) and sessions open those.
func mediaPath(p string) bool {
	if strings.HasPrefix(p, Prefix+"/offline/") {
		return false
	}
	return liveMediaPath(p) || strings.HasSuffix(p, "/stream") || strings.HasPrefix(p, Prefix+"/playback/") ||
		(strings.Contains(p, "/subtitles/") && (strings.HasSuffix(p, ".vtt") || strings.HasSuffix(p, ".ass"))) ||
		strings.HasPrefix(p, Prefix+"/images/") || strings.HasPrefix(p, art.Path) || isTrickplaySheet(p) || isSceneFrame(p)
}
