package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"watchmymedia/server/internal/auth"
	"watchmymedia/server/internal/playback"
	"watchmymedia/server/internal/restorekey"
	"watchmymedia/server/internal/settings"
)

// Restore keys: the Android app keeps a key in the phone's backups and
// enrols it here with its device sign-in, so that a new phone the person
// moves to signs in again without the password. internal/auth/restorekeys.go
// has the rules; these are the routes.

const (
	restoreKeySignInOptionsPath = Prefix + "/auth/restore-key/options"
	restoreKeySignInPath        = Prefix + "/auth/restore-key/login"
)

// RestoreKeyOptions is what the app hands Credential Manager.
type RestoreKeyOptions struct {
	Ceremony  string         `json:"ceremony" doc:"Send back with the key's reply. It works once, for five minutes."`
	PublicKey map[string]any `json:"publicKey" doc:"WebAuthn's request options as JSON (challenge, rpId, timeout, userVerification, allowCredentials), as GetRestoreCredentialOption takes them. rpId is this server's ID, a label rather than an address: sign for it as given."`
}

type RestoreKeyOptionsOutput struct{ Body RestoreKeyOptions }

type EnrolRestoreKeyInput struct {
	Body struct {
		Ceremony           string         `json:"ceremony" maxLength:"128"`
		PublicKey          string         `json:"publicKey" minLength:"1" maxLength:"1024" doc:"The key's public key, as the reply to making it gave it (response.publicKey): SubjectPublicKeyInfo, base64url. Keep it with the key, to enrol it with the next server."`
		PublicKeyAlgorithm int            `json:"publicKeyAlgorithm" doc:"Its COSE algorithm (response.publicKeyAlgorithm): -7 (ES256), -8 (EdDSA) or -257 (RS256)."`
		Credential         map[string]any `json:"credential" doc:"The key's reply to startRestoreKeyEnrolment's options, as Credential Manager gives it: an assertion in WebAuthn's JSON form. It proves the app holds the key."`
	}
}

type RestoreKeySignInInput struct {
	UserAgent string `header:"User-Agent" required:"false"`
	Body      struct {
		Ceremony   string          `json:"ceremony" maxLength:"128"`
		Credential map[string]any  `json:"credential" doc:"The key's reply to startRestoreKeySignIn's options, as Credential Manager gives it."`
		Client     playback.Client `json:"client" doc:"The new phone, as login's client: it signs in as this device."`
	}
}

// restoreKeyError gives each way a restore key operation fails its status
// and problem type (problems.go). A sign-in that doesn't work gets the same
// words whatever the reason, as a wrong password does; its type says only
// whether this server knows the key at all.
func restoreKeyError(ctx context.Context, deps Deps, err error) error {
	switch {
	case errors.Is(err, auth.ErrRestoreKeysOff):
		return problem(http.StatusNotFound, restoreKeysOffType, err.Error())
	case errors.Is(err, auth.ErrDeviceOnly):
		return problem(http.StatusForbidden, restoreKeyDeviceOnlyType, err.Error())
	case errors.Is(err, auth.ErrCeremonyGone):
		return problem(http.StatusConflict, restoreKeyCeremonyGoneType, err.Error())
	case errors.Is(err, auth.ErrRestoreKeyTaken):
		return problem(http.StatusConflict, restoreKeyTakenType, err.Error())
	case errors.Is(err, auth.ErrRestoreKeyReply):
		deps.Log.DebugContext(ctx, "restore key refused", "err", err)
		return problem(http.StatusUnprocessableEntity, restoreKeyInvalidType, auth.ErrRestoreKeyReply.Error())
	case errors.Is(err, auth.ErrUnknownRestoreKey):
		deps.Log.DebugContext(ctx, "restore key refused", "err", err)
		return problem(http.StatusUnauthorized, restoreKeyUnknownType, restorekey.ErrRejected.Error())
	case errors.Is(err, auth.ErrInvalidCredentials):
		deps.Log.DebugContext(ctx, "restore key refused", "err", err)
		return problem(http.StatusUnauthorized, restoreKeyRefusedType, restorekey.ErrRejected.Error())
	case errors.Is(err, auth.ErrUnauthenticated):
		return huma.Error401Unauthorized("sign in required")
	}
	return throttled(err)
}

// restoreLabel is the relying-party ID restore keys sign for here: the
// server's ID, which stays the same at every address it is reached by.
func restoreLabel(ctx context.Context, deps Deps) (string, error) {
	if deps.Settings == nil {
		return "", huma.Error503ServiceUnavailable("settings are not available")
	}
	return deps.Settings.ServerID(ctx)
}

func restoreOptions(id string, opts json.RawMessage) (*RestoreKeyOptionsOutput, error) {
	out := &RestoreKeyOptionsOutput{Body: RestoreKeyOptions{Ceremony: id}}
	return out, json.Unmarshal(opts, &out.Body.PublicKey)
}

// saveRestoreKeys keeps the admin's switch and puts it in force.
func saveRestoreKeys(ctx context.Context, deps Deps, on bool) error {
	if deps.Settings == nil || deps.Auth == nil {
		return huma.Error503ServiceUnavailable("settings are not available")
	}
	v := "0"
	if on {
		v = "1"
	}
	if err := deps.Settings.Set(ctx, settings.KeyRestoreKeys, v); err != nil {
		return err
	}
	if deps.Auth.RestoreKeysOn() != on {
		deps.Auth.SetRestoreKeysOff(!on)
		u, _ := auth.UserFrom(ctx)
		ip, network := clientForLog(ctx)
		msg := "restore keys turned off"
		if on {
			msg = "restore keys turned on"
		}
		deps.Log.InfoContext(ctx, msg, "user", u.Name, "user_id", u.ID, "operation", "updateSettings", "ip", ip, "network", network)
	}
	return nil
}

func registerRestoreKeys(h huma.API, deps Deps) {
	huma.Register(h, passkeyOp(h, deps, huma.Operation{
		OperationID: "startRestoreKeyEnrolment", Method: http.MethodPost, Path: Prefix + "/auth/restore-keys/options",
		Summary:     "Options for enrolling the app's restore key",
		Description: "For the Android app's device sign-in (403 restore-key-device-only from a browser): sign them with the restore key and send the reply to enrolRestoreKey. 404 restore-keys-off while an admin has them off. API level 46.",
		Tags:        []string{"auth"},
	}), func(ctx context.Context, _ *struct{}) (*RestoreKeyOptionsOutput, error) {
		u, err := currentUser(ctx)
		if err != nil {
			return nil, err
		}
		label, err := restoreLabel(ctx, deps)
		if err != nil {
			return nil, err
		}
		id, opts, err := deps.Auth.StartRestoreKeyEnrol(ctx, u, label)
		if err != nil {
			return nil, restoreKeyError(ctx, deps, err)
		}
		return restoreOptions(id, opts)
	})

	huma.Register(h, passkeyOp(h, deps, huma.Operation{
		OperationID: "enrolRestoreKey", Method: http.MethodPost, Path: Prefix + "/auth/restore-keys",
		Summary: "Enrol the app's restore key",
		Description: "Keeps the restore key for the signed-in person, tied to this device sign-in: a new phone that gets the key from this phone's backup can then sign in with it (restoreKeySignIn). " +
			"Signing this device out, revoking it, a password reset or deleting the account deletes the key, as does removeRestoreKey. Enrolling the same key again is harmless; enrolling a new one from this sign-in replaces the one it had. " +
			"422 restore-key-invalid when the key or its reply doesn't check out, 409 restore-key-taken when another account here has the key, 409 restore-key-ceremony-gone when the options ran out or were used. API level 46.",
		Tags: []string{"auth"}, DefaultStatus: http.StatusNoContent,
	}), func(ctx context.Context, in *EnrolRestoreKeyInput) (*struct{}, error) {
		u, err := currentUser(ctx)
		if err != nil {
			return nil, err
		}
		sessionKey, ok := auth.SessionKeyFrom(ctx)
		if !ok {
			return nil, problem(http.StatusForbidden, restoreKeyDeviceOnlyType, auth.ErrDeviceOnly.Error())
		}
		label, err := restoreLabel(ctx, deps)
		if err != nil {
			return nil, err
		}
		spki, err := restorekey.Decode(in.Body.PublicKey)
		if err != nil {
			return nil, problem(http.StatusUnprocessableEntity, restoreKeyInvalidType, "publicKey is not base64url")
		}
		reply, err := json.Marshal(in.Body.Credential)
		if err != nil {
			return nil, huma.Error422UnprocessableEntity("credential is not valid JSON")
		}
		if err := deps.Auth.EnrolRestoreKey(ctx, u, sessionKey, label, in.Body.Ceremony, spki, in.Body.PublicKeyAlgorithm, reply); err != nil {
			return nil, restoreKeyError(ctx, deps, err)
		}
		logPasskey(ctx, deps, slog.LevelInfo, "restore key enrolled", u)
		publishSessionsChanged(deps, u.ID)
		return nil, nil
	})

	huma.Register(h, passkeyOp(h, deps, huma.Operation{
		OperationID: "startRestoreKeySignIn", Method: http.MethodPost, Path: restoreKeySignInOptionsPath,
		Summary:     "Options for signing in with a restore key",
		Description: "No sign-in needed: for a new phone whose app came back from a backup with its restore key. The same for every caller: they name no key and no person. 404 restore-keys-off while an admin has them off (getServer and getAuthStatus leave restoreKeys out then). API level 46.",
		Tags:        []string{"auth"},
	}), func(ctx context.Context, _ *struct{}) (*RestoreKeyOptionsOutput, error) {
		label, err := restoreLabel(ctx, deps)
		if err != nil {
			return nil, err
		}
		id, opts, err := deps.Auth.StartRestoreKeySignIn(ctx, label)
		if err != nil {
			return nil, restoreKeyError(ctx, deps, err)
		}
		return restoreOptions(id, opts)
	})

	huma.Register(h, passkeyOp(h, deps, huma.Operation{
		OperationID: "restoreKeySignIn", Method: http.MethodPost, Path: restoreKeySignInPath,
		Summary: "Sign in with a restore key",
		Description: "Signs the new phone in as a device, as login does with client: the token is in the reply. The key must be one enrolled here, from the same app (its origin), for this server, and its reply must answer the options just given; the person isn't asked anything. " +
			"401 restore-key-unknown when no one here enrolled the key (sign in another way, and enrol it again), 401 restore-key-refused for a reply that doesn't check out, 409 restore-key-ceremony-gone when the options ran out or were used, 429 with Retry-After after repeated failures from an address or with a key. " +
			"Sign-in protection's check is for passwords only. API level 46.",
		Tags: []string{"auth"},
	}), func(ctx context.Context, in *RestoreKeySignInInput) (*UserOutput, error) {
		label, err := restoreLabel(ctx, deps)
		if err != nil {
			return nil, err
		}
		reply, err := json.Marshal(in.Body.Credential)
		if err != nil {
			return nil, huma.Error422UnprocessableEntity("credential is not valid JSON")
		}
		client := in.Body.Client
		u, g, err := deps.Auth.FinishRestoreKeySignIn(ctx, label, in.Body.Ceremony, reply, sessionClient(&client, in.UserAgent))
		if err != nil {
			if errors.Is(err, auth.ErrInvalidCredentials) {
				ip, network := clientForLog(ctx)
				deps.Log.InfoContext(ctx, "restore key sign-in failed", "ip", ip, "network", network)
			}
			return nil, restoreKeyError(ctx, deps, err)
		}
		logPasskey(ctx, deps, slog.LevelInfo, "restore key sign-in", u, "device", client.Name)
		publishSessionsChanged(deps, u.ID)
		return signInOutput(ctx, deps, u, g), nil
	})

	huma.Register(h, passkeyOp(h, deps, huma.Operation{
		OperationID: "removeRestoreKey", Method: http.MethodDelete, Path: Prefix + "/auth/sessions/{id}/restore-key",
		Summary:     "Remove a device's restore key",
		Description: "Your own devices, or anyone's for admins, from the list of devices (listSessions' restoreKey). The device stays signed in; no new phone can sign in with its key until the app enrols one again. 204 whether or not it held one. API level 46.",
		Tags:        []string{"auth"}, DefaultStatus: http.StatusNoContent,
	}), func(ctx context.Context, in *SessionIDPathInput) (*struct{}, error) {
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
		removed, err := deps.Auth.RemoveRestoreKey(ctx, in.ID)
		if err != nil {
			return nil, err
		}
		if removed {
			logPasskey(ctx, deps, slog.LevelInfo, "restore key removed", u, "owner_id", owner)
			publishSessionsChanged(deps, owner)
		}
		return nil, nil
	})
}
