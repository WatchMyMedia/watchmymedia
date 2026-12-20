package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"watchmymedia/server/internal/activity"
	"watchmymedia/server/internal/auth"
	"watchmymedia/server/internal/netguard"
	"watchmymedia/server/internal/passkey"
)

const (
	passkeySignInOptionsPath = Prefix + "/auth/passkey/options"
	passkeySignInPath        = Prefix + "/auth/passkey/login"
)

// PasskeyOptions is what a browser needs to run a passkey ceremony.
type PasskeyOptions struct {
	Ceremony  string         `json:"ceremony" doc:"Send back with the browser's reply. It works once, for five minutes."`
	PublicKey map[string]any `json:"publicKey" doc:"WebAuthn's options, as PublicKeyCredential.parseCreationOptionsFromJSON or parseRequestOptionsFromJSON take them."`
}

type PasskeyOptionsOutput struct{ Body PasskeyOptions }

// PasskeyReply is the browser's answer to a ceremony's options.
type PasskeyReply struct {
	Ceremony   string         `json:"ceremony" maxLength:"128"`
	Credential map[string]any `json:"credential" doc:"The browser's PublicKeyCredential, as its toJSON() gives it."`
}

type PasskeyReplyInput struct {
	Body PasskeyReply
}

type PasskeySignInInput struct {
	UserAgent string `header:"User-Agent" required:"false"`
	Body      PasskeySignIn
}

// PasskeySignIn is a passkey's reply to sign in with, and the request a
// sign-in for an approval is for.
type PasskeySignIn struct {
	PasskeyReply
	ForApproval string `json:"forApproval,omitempty" required:"false" pattern:"^[0-9a-f]{16}$" doc:"Sign in only to approve this machine's request to join, as login's forApproval does."`
}

type AddPasskeyInput struct {
	UserAgent string `header:"User-Agent" required:"false"`
	Body      struct {
		PasskeyReply
		Name string `json:"name,omitempty" required:"false" maxLength:"64" doc:"Absent names it after the browser and system it was made on, as signed-in devices are named."`
	}
}

type PasskeyList struct {
	Items []auth.Passkey `json:"items" nullable:"false"`
	Max   int            `json:"max" doc:"How many passkeys an account can hold."`
}

type PasskeyListOutput struct{ Body PasskeyList }

type PasskeyOutput struct {
	Status int
	Body   auth.Passkey
}

type PasskeyIDInput struct {
	ID string `path:"id" pattern:"^[0-9a-f]{16}$"`
}

type RenamePasskeyInput struct {
	ID   string `path:"id" pattern:"^[0-9a-f]{16}$"`
	Body struct {
		Name string `json:"name" minLength:"1" maxLength:"64"`
	}
}

// passkeyError gives each way a passkey operation fails its status and
// problem type (problems.go). A reply that doesn't sign in gets the same
// words whatever the reason, as a wrong password does, and the reason is
// logged at debug; its type says only whether the passkey is unknown here,
// which a browser needs to know before telling the password manager to
// forget it.
func passkeyError(ctx context.Context, deps Deps, err error) error {
	switch {
	case errors.Is(err, auth.ErrPasskeysOff):
		return problem(http.StatusNotFound, passkeysOffType, err.Error())
	case errors.Is(err, auth.ErrNoPasskey):
		return huma.Error404NotFound(err.Error())
	case errors.Is(err, passkey.ErrSite):
		return problem(http.StatusUnprocessableEntity, passkeyAddressType, err.Error())
	case errors.Is(err, passkey.ErrNotVerified):
		return problem(http.StatusUnprocessableEntity, passkeyNotVerifiedType, err.Error())
	case errors.Is(err, auth.ErrConfirmFirst):
		return problem(http.StatusForbidden, confirmPasswordType, err.Error())
	case errors.Is(err, auth.ErrBrowserOnly):
		return problem(http.StatusForbidden, passkeyBrowserOnlyType, err.Error())
	case errors.Is(err, auth.ErrApprovalNeedsAdmin):
		return problem(http.StatusForbidden, approvalNeedsAdminType, err.Error())
	case errors.Is(err, auth.ErrCeremonyGone):
		return problem(http.StatusConflict, passkeyCeremonyGoneType, err.Error())
	case errors.Is(err, auth.ErrPasskeyLimit):
		return problem(http.StatusConflict, passkeyLimitType, err.Error())
	case errors.Is(err, auth.ErrPasskeyTaken):
		return problem(http.StatusConflict, passkeyTakenType, err.Error())
	case errors.Is(err, auth.ErrUnknownPasskey):
		deps.Log.DebugContext(ctx, "passkey refused", "err", err)
		return problem(http.StatusUnauthorized, passkeyUnknownType, passkey.ErrRejected.Error())
	case errors.Is(err, auth.ErrInvalidCredentials), errors.Is(err, passkey.ErrRejected):
		deps.Log.DebugContext(ctx, "passkey refused", "err", err)
		return problem(http.StatusUnauthorized, passkeyRefusedType, passkey.ErrRejected.Error())
	case errors.Is(err, auth.ErrUnauthenticated):
		return huma.Error401Unauthorized("sign in required")
	}
	return inputError(err)
}

// origin is the address the browser was on, which passkeys belong to.
func origin(ctx context.Context) string {
	if r := requestFrom(ctx); r != nil {
		return r.Header.Get("Origin")
	}
	return ""
}

// host is the address the request came to, by name: behind a proxy that
// rewrites Host, the one it forwarded (netguard.Guard.Host).
func host(ctx context.Context, deps Deps) string {
	if r := requestFrom(ctx); r != nil {
		return deps.Net.Host(r)
	}
	return ""
}

// passkeyHost is the Host a request may be told "someone has a passkey
// here" about, without signing in: only one where a browser could use a
// passkey on this request, over HTTPS or at localhost from this machine.
// Over plain HTTP a browser offers none, and the Host is whatever the
// caller sent, so answering told anyone who could reach the server's port
// whether a passkey exists for any name they cared to try (the review of
// 2026-11-29). Through a proxy the name has to be one the proxy serves.
func passkeyHost(ctx context.Context, deps Deps) string {
	i, _ := netguard.From(ctx)
	h := host(ctx, deps)
	if i.HTTPS || i.Loopback() && (passkey.Site{ID: passkey.HostName(h)}).Localhost() {
		return h
	}
	return ""
}

func options(id string, opts json.RawMessage) (*PasskeyOptionsOutput, error) {
	out := &PasskeyOptionsOutput{Body: PasskeyOptions{Ceremony: id}}
	return out, json.Unmarshal(opts, &out.Body.PublicKey)
}

// logPasskey writes one line about a passkey: who, what and where, never
// its key, a challenge or a credential.
func logPasskey(ctx context.Context, deps Deps, level slog.Level, msg string, u auth.User, args ...any) {
	ip, network := clientForLog(ctx)
	deps.Log.Log(ctx, level, msg, append([]any{"user", u.Name, "user_id", u.ID, "ip", ip, "network", network}, args...)...)
}

// clientForLog is the client's address and network class, or none for a
// client behind a proxy the server doesn't trust (netguard.ClientIP).
func clientForLog(ctx context.Context) (ip, network string) {
	i, _ := netguard.From(ctx)
	return netguard.ClientIP(ctx), netguard.Classify(i.Client())
}

// passkeyOp refuses the operation with a 503 when the server has no
// sign-in service (only the API document is made without one), so its
// handler can rely on deps.Auth.
func passkeyOp(api huma.API, deps Deps, op huma.Operation) huma.Operation {
	op.Middlewares = append(op.Middlewares, func(ctx huma.Context, next func(huma.Context)) {
		if deps.Auth == nil {
			_ = huma.WriteErr(api, ctx, http.StatusServiceUnavailable, "auth not configured")
			return
		}
		next(ctx)
	})
	return op
}

func registerPasskeys(h huma.API, deps Deps) {
	huma.Register(h, passkeyOp(h, deps, huma.Operation{
		OperationID: "startPasskeySignIn", Method: http.MethodPost, Path: passkeySignInOptionsPath,
		Summary:     "Options for signing in with a passkey",
		Description: "No sign-in needed. The same for every visitor: they name no account. Only in a browser at an https address by name, or http://localhost (422 elsewhere); 404 while passkeys are off.",
		Tags:        []string{"auth"},
	}), func(ctx context.Context, _ *struct{}) (*PasskeyOptionsOutput, error) {
		id, opts, err := deps.Auth.StartPasskeySignIn(ctx, origin(ctx))
		if err != nil {
			return nil, passkeyError(ctx, deps, err)
		}
		return options(id, opts)
	})

	huma.Register(h, passkeyOp(h, deps, huma.Operation{
		OperationID: "finishPasskeySignIn", Method: http.MethodPost, Path: passkeySignInPath,
		Summary: "Sign in with a passkey",
		Description: "Signs the browser in as login does, with a cookie. 401 for a passkey this server doesn't know at this address or a reply that doesn't check out; 409 when the options ran out or were used. The sign-in protection check is for passwords only. " +
			"forApproval signs in only to approve a machine asking to join, as login's does.",
		Tags: []string{"auth"},
	}), func(ctx context.Context, in *PasskeySignInInput) (*UserOutput, error) {
		reply, err := json.Marshal(in.Body.Credential)
		if err != nil {
			return nil, huma.Error422UnprocessableEntity("credential is not valid JSON")
		}
		client, err := forApproval(deps, in.Body.ForApproval, sessionClient(nil, in.UserAgent))
		if err != nil {
			return nil, err
		}
		u, g, use, err := deps.Auth.FinishPasskeySignIn(ctx, origin(ctx), in.Body.Ceremony, reply, client)
		if err != nil {
			if errors.Is(err, auth.ErrInvalidCredentials) {
				ip, network := clientForLog(ctx)
				deps.Log.InfoContext(ctx, "passkey sign-in failed", "ip", ip, "network", network)
			}
			return nil, passkeyError(ctx, deps, err)
		}
		logPasskey(ctx, deps, slog.LevelInfo, "passkey sign-in", u, "passkey", use.Name)
		if use.CounterWentBack {
			logPasskey(ctx, deps, slog.LevelWarn, "passkey counter went back", u, "passkey", use.Name)
		}
		if err := endWithRequest(ctx, deps, g); err != nil {
			return nil, err
		}
		return signInOutput(ctx, deps, u, g), nil
	})

	huma.Register(h, passkeyOp(h, deps, huma.Operation{
		OperationID: "listPasskeys", Method: http.MethodGet, Path: Prefix + "/auth/passkeys",
		Summary:     "Your passkeys",
		Description: "Every passkey of yours, at every address, with here set on those that work at this one.",
		Tags:        []string{"auth"},
	}), func(ctx context.Context, _ *struct{}) (*PasskeyListOutput, error) {
		u, err := currentUser(ctx)
		if err != nil {
			return nil, err
		}
		rows, err := deps.Auth.Passkeys(ctx, u.ID)
		if err != nil {
			return nil, err
		}
		out := &PasskeyListOutput{Body: PasskeyList{Items: make([]auth.Passkey, 0, len(rows)), Max: auth.MaxPasskeys}}
		here := host(ctx, deps)
		for _, p := range rows {
			out.Body.Items = append(out.Body.Items, auth.PasskeyFrom(p, here))
		}
		return out, nil
	})

	huma.Register(h, passkeyOp(h, deps, huma.Operation{
		OperationID: "startPasskey", Method: http.MethodPost, Path: Prefix + "/auth/passkeys/options",
		Summary:     "Options for adding a passkey",
		Description: "Only from a browser, after confirming who you are on this sign-in in the last ten minutes (confirmPassword or confirmPasskey), at home too: 403 with the confirm-password problem type otherwise. 409 at the most an account can hold.",
		Tags:        []string{"auth"},
	}), func(ctx context.Context, _ *struct{}) (*PasskeyOptionsOutput, error) {
		u, err := currentUser(ctx)
		if err != nil {
			return nil, err
		}
		id, opts, err := deps.Auth.StartPasskeyAdd(ctx, u, origin(ctx))
		if err != nil {
			return nil, passkeyError(ctx, deps, err)
		}
		return options(id, opts)
	})

	huma.Register(h, passkeyOp(h, deps, huma.Operation{
		OperationID: "addPasskey", Method: http.MethodPost, Path: Prefix + "/auth/passkeys",
		Summary: "Add a passkey", Tags: []string{"auth"}, DefaultStatus: http.StatusCreated,
	}), func(ctx context.Context, in *AddPasskeyInput) (*PasskeyOutput, error) {
		u, err := currentUser(ctx)
		if err != nil {
			return nil, err
		}
		reply, err := json.Marshal(in.Body.Credential)
		if err != nil {
			return nil, huma.Error422UnprocessableEntity("credential is not valid JSON")
		}
		name := in.Body.Name
		if name == "" {
			name = activity.DeviceFrom("", "", "", "", "", in.UserAgent).Name
		}
		p, err := deps.Auth.FinishPasskeyAdd(ctx, u, origin(ctx), in.Body.Ceremony, reply, name)
		if err != nil {
			return nil, passkeyError(ctx, deps, err)
		}
		logPasskey(ctx, deps, slog.LevelInfo, "passkey added", u, "passkey", p.Name, "site", p.RpID)
		return &PasskeyOutput{Status: http.StatusCreated, Body: auth.PasskeyFrom(p, host(ctx, deps))}, nil
	})

	huma.Register(h, passkeyOp(h, deps, huma.Operation{
		OperationID: "renamePasskey", Method: http.MethodPatch, Path: Prefix + "/auth/passkeys/{id}",
		Summary: "Rename one of your passkeys", Tags: []string{"auth"},
	}), func(ctx context.Context, in *RenamePasskeyInput) (*PasskeyOutput, error) {
		u, err := currentUser(ctx)
		if err != nil {
			return nil, err
		}
		p, err := deps.Auth.RenamePasskey(ctx, u, in.ID, in.Body.Name)
		if err != nil {
			return nil, passkeyError(ctx, deps, err)
		}
		logPasskey(ctx, deps, slog.LevelInfo, "passkey renamed", u, "passkey", p.Name)
		return &PasskeyOutput{Status: http.StatusOK, Body: auth.PasskeyFrom(p, host(ctx, deps))}, nil
	})

	huma.Register(h, passkeyOp(h, deps, huma.Operation{
		OperationID: "removePasskey", Method: http.MethodDelete, Path: Prefix + "/auth/passkeys/{id}",
		Summary:     "Remove one of your passkeys",
		Description: "It stops signing in at once. Your password and signed-in devices stay.",
		Tags:        []string{"auth"}, DefaultStatus: http.StatusNoContent,
	}), func(ctx context.Context, in *PasskeyIDInput) (*struct{}, error) {
		u, err := currentUser(ctx)
		if err != nil {
			return nil, err
		}
		p, err := deps.Auth.RemovePasskey(ctx, u, in.ID)
		if err != nil {
			return nil, passkeyError(ctx, deps, err)
		}
		logPasskey(ctx, deps, slog.LevelInfo, "passkey removed", u, "passkey", p.Name, "site", p.RpID)
		return nil, nil
	})

	huma.Register(h, passkeyOp(h, deps, huma.Operation{
		OperationID: "startPasskeyConfirm", Method: http.MethodPost, Path: Prefix + "/auth/confirm/passkey/options",
		Summary:     "Options for confirming it's you with a passkey",
		Description: "In place of confirmPassword. The options name your passkeys at this address and ask for a fingerprint, face or PIN. 404 when you have none here.",
		Tags:        []string{"auth"},
	}), func(ctx context.Context, _ *struct{}) (*PasskeyOptionsOutput, error) {
		u, err := currentUser(ctx)
		if err != nil {
			return nil, err
		}
		id, opts, err := deps.Auth.StartPasskeyConfirm(ctx, u, origin(ctx))
		if err != nil {
			return nil, passkeyError(ctx, deps, err)
		}
		return options(id, opts)
	})

	huma.Register(h, passkeyOp(h, deps, huma.Operation{
		OperationID: "confirmPasskey", Method: http.MethodPost, Path: Prefix + "/auth/confirm/passkey",
		Summary:     "Confirm it's you with a passkey for ten minutes",
		Description: "As confirmPassword does. It also lets changePassword go without the current password for those ten minutes. 422 when the passkey didn't ask for a fingerprint, face or PIN.",
		Tags:        []string{"auth"}, DefaultStatus: http.StatusNoContent,
	}), func(ctx context.Context, in *PasskeyReplyInput) (*struct{}, error) {
		u, err := currentUser(ctx)
		if err != nil {
			return nil, err
		}
		reply, err := json.Marshal(in.Body.Credential)
		if err != nil {
			return nil, huma.Error422UnprocessableEntity("credential is not valid JSON")
		}
		use, err := deps.Auth.FinishPasskeyConfirm(ctx, u, origin(ctx), in.Body.Ceremony, reply)
		if !netguard.Trusted(ctx) {
			msg := "passkey confirmed away from home"
			if err != nil {
				msg = "passkey confirmation failed away from home"
			}
			setAdminAudit(ctx, u, "confirmPasskey", nil, msg, slog.LevelInfo)
		}
		if err != nil {
			return nil, passkeyError(ctx, deps, err)
		}
		if use.CounterWentBack {
			logPasskey(ctx, deps, slog.LevelWarn, "passkey counter went back", u, "passkey", use.Name)
		}
		return nil, nil
	})

	huma.Register(h, passkeyOp(h, deps, adminOp(h, huma.Operation{
		OperationID: "removeUserPasskeys", Method: http.MethodDelete, Path: Prefix + "/users/{id}/passkeys",
		Summary:     "Remove someone's passkeys (admin)",
		Description: "They stop signing in at once; the person's password and signed-in devices stay. Use removePasskey for your own. Away from trusted networks requires HTTPS and password confirmation.",
		Tags:        []string{"users"}, DefaultStatus: http.StatusNoContent,
	})), func(ctx context.Context, in *UserIDInput) (*struct{}, error) {
		if err := requireConfirmed(ctx, deps, "removeUserPasskeys", in.ID); err != nil {
			return nil, err
		}
		me, err := currentUser(ctx)
		if err != nil {
			return nil, err
		}
		if me.ID == in.ID {
			return nil, huma.Error409Conflict("remove your own passkeys under Account & devices")
		}
		target, err := deps.Queries.GetUser(ctx, in.ID)
		if err != nil {
			return nil, notFound(err, "user not found")
		}
		n, err := deps.Auth.RemoveUserPasskeys(ctx, in.ID)
		if err != nil {
			return nil, err
		}
		logPasskey(ctx, deps, slog.LevelInfo, "passkeys removed by an admin", me, "target", target.Name, "target_id", target.ID, "removed", n)
		return nil, nil
	})
}
