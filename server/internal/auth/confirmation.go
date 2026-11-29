package auth

import (
	"context"
	"time"
)

const ConfirmationTTL = 10 * time.Minute

type confirmation struct {
	userID  int64
	expires time.Time
	// passkey is a confirmation made with a passkey that asked for a
	// fingerprint, face or PIN, which may stand in for the current password.
	passkey bool
}

// ConfirmPassword checks the current account through the sign-in limiter,
// without the sign-in check, and confirms only this live sign-in. Revocation and password
// changes are serialized with recording the confirmation.
func (s *Service) ConfirmPassword(ctx context.Context, u User, password string) error {
	key, _, _ := throttleKeys(ctx, u.Name)
	release, err := s.admitPassword(ctx, key)
	if err != nil {
		return err
	}
	defer release()
	if err := s.throttled(ctx, u.Name); err != nil {
		return err
	}
	checked, err := s.checkPassword(ctx, u.Name, password)
	if err != nil {
		return err
	}
	s.grantMu.Lock()
	defer s.grantMu.Unlock()
	live, err := s.ValidateSignIn(ctx, u.SignInID)
	if err != nil {
		return err
	}
	row, err := s.q.GetUser(ctx, u.ID)
	if err != nil {
		return err
	}
	if live.ID != u.ID || checked.ID != u.ID || row.PasswordHash != checked.PasswordHash {
		return ErrInvalidCredentials
	}
	s.recordConfirmation(u, false)
	return nil
}

// recordConfirmation confirms this live sign-in for ConfirmationTTL. Called
// with grantMu held, after checking the sign-in is still live.
func (s *Service) recordConfirmation(u User, passkey bool) {
	s.pruneConfirmations()
	if s.confirmed == nil {
		s.confirmed = make(map[string]confirmation)
	}
	// Wall time keeps a sleeping server from extending the ten-minute window.
	s.confirmed[u.SignInID] = confirmation{u.ID, time.Now().UTC().Add(ConfirmationTTL), passkey}
}

func (s *Service) Confirmed(u User) bool {
	_, ok := s.ConfirmedUntil(u)
	return ok
}

// ConfirmedByPasskey reports whether this sign-in's live confirmation was
// made with a passkey (ConfirmPasskey), which may stand in for the current
// password when it is changed.
func (s *Service) ConfirmedByPasskey(u User) bool {
	c, ok := s.Confirmation(u)
	return ok && c.ByPasskey
}

// ConfirmedUntil is when this sign-in's live password confirmation runs
// out, and false when it has none.
func (s *Service) ConfirmedUntil(u User) (time.Time, bool) {
	c, ok := s.Confirmation(u)
	return c.Until, ok
}

// ConfirmationInfo is a sign-in's live confirmation: when it runs out, and
// whether a passkey made it.
type ConfirmationInfo struct {
	Until     time.Time
	ByPasskey bool
}

// Confirmation is this sign-in's live confirmation, and false when it has
// none, read under grantMu once: auth status asked three times.
func (s *Service) Confirmation(u User) (ConfirmationInfo, bool) {
	s.grantMu.Lock()
	defer s.grantMu.Unlock()
	s.pruneConfirmations()
	c, ok := s.confirmed[u.SignInID]
	if !ok || c.userID != u.ID {
		return ConfirmationInfo{}, false
	}
	return ConfirmationInfo{Until: c.expires, ByPasskey: c.passkey}, true
}

// Called with grantMu held. No background worker or durable secrets are needed.
func (s *Service) pruneConfirmations() {
	now := time.Now()
	for id, c := range s.confirmed {
		if !now.Before(c.expires) {
			delete(s.confirmed, id)
		}
	}
}

func (s *Service) forgetConfirmations(userID int64) {
	for id, c := range s.confirmed {
		if c.userID == userID {
			delete(s.confirmed, id)
		}
	}
}
