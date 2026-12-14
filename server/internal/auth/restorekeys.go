package auth

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/passkey"
	"watchmymedia/server/internal/restorekey"
)

// Restore keys sign a person in again on a new Android phone, from the key
// the app kept in the old phone's backups (internal/restorekey says what
// they are). The app enrols the key with its device sign-in; the new phone
// signs this server's challenge with it and gets a device sign-in of its
// own. They are not passkeys: they are never listed, counted or used as
// one, and work only through these routes.
//
// A key belongs to every device sign-in that has held it, the one that
// enrolled it and each one it made, since any of those phones may still
// have it: signing any of them out deletes the key (the trigger in
// 00065_restore_keys.sql), so it never outlives a sign-in that could use
// it. That is also why enrolling needs no password again, as adding a
// passkey does: the key ends with the sign-in that enrolled it.

// restoreKeyPolicy bounds failed sign-ins with one key, as a pairing's
// approver is bounded: 5 free, then waits from 30 s up to 15 minutes.
var restoreKeyPolicy = policy{free: 5, base: 30 * time.Second, max: 15 * time.Minute}

var (
	// ErrRestoreKeysOff is the admin's switch turned off.
	ErrRestoreKeysOff = errors.New("signing in again on a new phone is turned off on this server")
	// ErrDeviceOnly is a browser's sign-in enrolling a key: only the app,
	// signed in as a device, holds one.
	ErrDeviceOnly = errors.New("restore keys are enrolled by the app, signed in as a device")
	// ErrUnknownRestoreKey is a sign-in with a key no one here enrolled.
	ErrUnknownRestoreKey = fmt.Errorf("%w: no restore key with that credential here", ErrInvalidCredentials)
	// ErrRestoreKeyTaken is a key enrolled here for someone else.
	ErrRestoreKeyTaken = errors.New("this restore key is enrolled for another account here")
	// ErrRestoreKeyReply is an enrolment whose key or reply doesn't check
	// out. The reason is wrapped, for the log.
	ErrRestoreKeyReply = errors.New("the restore key's reply didn't check out")
)

// SetRestoreKeysOff turns restore keys off (the admin's switch in
// Settings, on by default): enrolling and signing in with one are
// refused, and apps are told not to offer them. Keys enrolled stay, and
// work again when it is turned back on.
func (s *Service) SetRestoreKeysOff(off bool) { s.restoreOff.Store(off) }

// RestoreKeysOn reports whether restore keys are on.
func (s *Service) RestoreKeysOn() bool { return !s.restoreOff.Load() }

// restoreOptions are WebAuthn's request options as JSON, as the app hands
// them to Credential Manager. rpID is a label, not an address: the key
// signs for whatever it is asked to, and the server checks the label it
// named. Nothing names a key, so every client gets the same shape.
func restoreOptions(challenge []byte, rpID string) (json.RawMessage, error) {
	return json.Marshal(map[string]any{
		"challenge": base64.RawURLEncoding.EncodeToString(challenge), "rpId": rpID,
		"timeout": passkey.Timeout.Milliseconds(), "userVerification": "discouraged", "allowCredentials": []any{},
	})
}

// startRestore gives the options for an enrolment (u set) or a sign-in.
func (s *Service) startRestore(ctx context.Context, kind ceremonyKind, u *User, rpID string) (string, json.RawMessage, error) {
	if !s.RestoreKeysOn() {
		return "", nil, ErrRestoreKeysOff
	}
	if rpID == "" {
		return "", nil, errors.New("restore keys need the server's ID")
	}
	if err := s.startAllowed(ctx); err != nil {
		return "", nil, err
	}
	challenge := make([]byte, 32)
	if _, err := rand.Read(challenge); err != nil {
		return "", nil, err
	}
	opts, err := restoreOptions(challenge, rpID)
	if err != nil {
		return "", nil, err
	}
	c := ceremony{kind: kind, site: passkey.Site{ID: rpID}, restore: challenge}
	if u != nil {
		c.userID, c.signInID = u.ID, u.SignInID
	}
	id, err := s.putCeremony(c)
	return id, opts, err
}

// StartRestoreKeyEnrol gives a device's sign-in the options for proving it
// holds the key it enrols: the app signs them with the key and sends the
// reply with the key's public key. rpID is the server's ID.
func (s *Service) StartRestoreKeyEnrol(ctx context.Context, u User, rpID string) (string, json.RawMessage, error) {
	if !s.RestoreKeysOn() {
		return "", nil, ErrRestoreKeysOff
	}
	if u.Kind != KindDevice {
		return "", nil, ErrDeviceOnly
	}
	return s.startRestore(ctx, ceremonyRestoreEnrol, &u, rpID)
}

// EnrolRestoreKey checks the app's reply to StartRestoreKeyEnrol with the
// public key it sent (SubjectPublicKeyInfo, DER, and its COSE algorithm)
// and keeps the key for u, tied to the sign-in whose stored key is
// sessionHash. Enrolling again adds the sign-in to a key already here; a
// sign-in that enrols a new key gives up the one it had.
func (s *Service) EnrolRestoreKey(ctx context.Context, u User, sessionHash, rpID, id string, spki []byte, alg int, reply []byte) error {
	if !s.RestoreKeysOn() {
		return ErrRestoreKeysOff
	}
	if u.Kind != KindDevice {
		return ErrDeviceOnly
	}
	cer, err := s.takeCeremony(id, ceremonyRestoreEnrol, passkey.Site{ID: rpID}, &u)
	if err != nil {
		return err
	}
	key, err := restorekey.ParseKey(spki, alg)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrRestoreKeyReply, err)
	}
	a, err := restorekey.ParseAssertion(reply)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrRestoreKeyReply, err)
	}
	signed, err := a.Verify(key, restorekey.Expect{Challenge: cer.restore, RPID: rpID})
	if err != nil {
		return fmt.Errorf("%w: %w", ErrRestoreKeyReply, err)
	}
	// Signing out, revoking and deleting the account happen under grantMu:
	// the sign-in is checked again under it, so a key is never tied to a
	// sign-in that has ended.
	s.grantMu.Lock()
	defer s.grantMu.Unlock()
	if _, err := s.ValidateSignIn(ctx, u.SignInID); err != nil {
		return err
	}
	return s.q.Transaction(ctx, func(q *db.Queries) error {
		var keyID int64
		row, err := q.GetRestoreKeyByCredential(ctx, a.CredentialID)
		switch {
		case err == nil && row.UserID != u.ID:
			return ErrRestoreKeyTaken
		case err == nil && (!bytes.Equal(row.PublicKey, spki) || row.Origin != signed.Origin || row.RpID != rpID):
			return fmt.Errorf("%w: enrolled here before with another public key, origin or label", ErrRestoreKeyReply)
		case err == nil:
			keyID = row.ID
		case !errors.Is(err, sql.ErrNoRows):
			return err
		}
		if err := q.DeleteOtherRestoreKeysOfSession(ctx, db.DeleteOtherRestoreKeysOfSessionParams{SessionHash: sessionHash, CredentialID: a.CredentialID}); err != nil {
			return err
		}
		if keyID == 0 {
			keyID, err = q.CreateRestoreKey(ctx, db.CreateRestoreKeyParams{
				UserID: u.ID, CredentialID: a.CredentialID, PublicKey: spki, Algorithm: int64(alg),
				Origin: signed.Origin, RpID: rpID, SignCount: int64(signed.SignCount),
			})
			if err != nil {
				return err
			}
		}
		return q.LinkRestoreKeySession(ctx, db.LinkRestoreKeySessionParams{KeyID: keyID, SessionHash: sessionHash})
	})
}

// StartRestoreKeySignIn gives a new phone the options for signing in with
// its restore key. They name no key and no person.
func (s *Service) StartRestoreKeySignIn(ctx context.Context, rpID string) (string, json.RawMessage, error) {
	return s.startRestore(ctx, ceremonyRestoreSignIn, nil, rpID)
}

// FinishRestoreKeySignIn checks the new phone's reply against the key it
// names, the origin and label recorded when the key was enrolled, the
// challenge and the key's counter, and signs the phone in as a device. A
// reply that doesn't sign in is ErrInvalidCredentials, whatever the
// reason, and counts against the client's address and against the key.
// No bot check runs: a phone restoring itself can't show one, and the
// admin's switch is there for a server that wants none of this.
func (s *Service) FinishRestoreKeySignIn(ctx context.Context, rpID, id string, reply []byte, c Client) (User, Grant, error) {
	if !s.RestoreKeysOn() {
		return User{}, Grant{}, ErrRestoreKeysOff
	}
	cer, err := s.takeCeremony(id, ceremonyRestoreSignIn, passkey.Site{ID: rpID}, nil)
	if err != nil {
		return User{}, Grant{}, err
	}
	if d := s.addrLimit.wait(limitKeys(ctx)); d > 0 {
		return User{}, Grant{}, &ThrottledError{RetryAfter: d}
	}
	a, err := restorekey.ParseAssertion(reply)
	if err != nil {
		s.failed(ctx)
		return User{}, Grant{}, fmt.Errorf("%w: %w", ErrInvalidCredentials, err)
	}
	limit := "restore key " + hex.EncodeToString(a.CredentialID)
	if d := s.keyLimit.wait(limit); d > 0 {
		return User{}, Grant{}, &ThrottledError{RetryAfter: d, What: "failed sign-ins with this key"}
	}
	refuse := func(err error) (User, Grant, error) {
		s.failed(ctx)
		s.keyLimit.fail(limit)
		if errors.Is(err, ErrInvalidCredentials) {
			return User{}, Grant{}, err
		}
		return User{}, Grant{}, fmt.Errorf("%w: %w", ErrInvalidCredentials, err)
	}
	live := db.GetLiveRestoreKeyParams{CredentialID: a.CredentialID, Now: db.FormatTime(time.Now())}
	row, err := s.q.GetLiveRestoreKey(ctx, live)
	if errors.Is(err, sql.ErrNoRows) {
		return refuse(ErrUnknownRestoreKey)
	}
	if err != nil {
		return User{}, Grant{}, err
	}
	key, err := restorekey.ParseKey(row.PublicKey, int(row.Algorithm))
	if err != nil {
		return User{}, Grant{}, err
	}
	signed, err := a.Verify(key, restorekey.Expect{Challenge: cer.restore, RPID: row.RpID, Origin: row.Origin})
	if err != nil {
		return refuse(err)
	}
	count := int64(signed.SignCount)
	if counterRefused(row.SignCount, count) {
		return refuse(fmt.Errorf("counter %d after %d: a copied key, or a reply sent again", count, row.SignCount))
	}
	s.grantMu.Lock()
	defer s.grantMu.Unlock()
	var u db.User
	var g Grant
	err = s.q.Transaction(ctx, func(q *db.Queries) error {
		// Removed, or used with a higher counter, since it was read.
		now, err := q.GetLiveRestoreKey(ctx, live)
		if errors.Is(err, sql.ErrNoRows) || err == nil && (now.ID != row.ID || counterRefused(now.SignCount, count)) {
			return ErrInvalidCredentials
		}
		if err != nil {
			return err
		}
		if u, err = q.GetUser(ctx, row.UserID); err != nil {
			return err
		}
		c.Kind = KindDevice
		if g, err = s.createSession(ctx, q, u.ID, c); err != nil {
			return err
		}
		if err := q.TouchRestoreKey(ctx, db.TouchRestoreKeyParams{SignCount: count, ID: row.ID}); err != nil {
			return err
		}
		return q.LinkRestoreKeySession(ctx, db.LinkRestoreKeySessionParams{KeyID: row.ID, SessionHash: hashToken(g.Token)})
	})
	if errors.Is(err, ErrInvalidCredentials) || errors.Is(err, sql.ErrNoRows) {
		return refuse(ErrInvalidCredentials)
	}
	if err != nil {
		return User{}, Grant{}, err
	}
	s.keyLimit.succeed(limit)
	return userFromDB(u), g, nil
}

// counterRefused reports whether a key's counter, got, may not follow the
// one last stored. A key that keeps none (both 0, as Android's do) is
// never refused for it: its challenge, used once, is what stops a reply
// sent again.
func counterRefused(stored, got int64) bool {
	return (stored != 0 || got != 0) && got <= stored
}

// RemoveRestoreKey deletes the key the sign-in id holds, if any, from the
// person's list of devices. The sign-in stays; a phone holding the key
// can no longer sign in with it.
func (s *Service) RemoveRestoreKey(ctx context.Context, id string) (bool, error) {
	s.grantMu.Lock()
	defer s.grantMu.Unlock()
	n, err := s.q.DeleteRestoreKeyOfSession(ctx, id)
	return n > 0, err
}

// restoreKeySessions are the stored keys of the sign-ins that hold a
// restore key: the person's, or everyone's for 0.
func (s *Service) restoreKeySessions(ctx context.Context, userID int64) (map[string]bool, error) {
	var hashes []string
	var err error
	if userID == 0 {
		hashes, err = s.q.ListRestoreKeySessions(ctx)
	} else {
		hashes, err = s.q.ListUserRestoreKeySessions(ctx, userID)
	}
	out := make(map[string]bool, len(hashes))
	for _, h := range hashes {
		out[h] = true
	}
	return out, err
}
