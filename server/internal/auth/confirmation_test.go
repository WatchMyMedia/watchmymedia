package auth

import (
	"errors"
	"fmt"
	"testing"
	"testing/synctest"
	"time"

	"watchmymedia/server/internal/db"
)

func TestConfirmationLifetimeAndSessionIsolation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, _ := setup(t)
		ctx := t.Context()
		u, err := s.CreateUser(ctx, "Robin", "fictional-password", true)
		if err != nil {
			t.Fatal(err)
		}
		a, err := s.CreateSession(ctx, u.ID, Client{})
		if err != nil {
			t.Fatal(err)
		}
		b, err := s.CreateSession(ctx, u.ID, Client{})
		if err != nil {
			t.Fatal(err)
		}
		u, err = s.Authenticate(ctx, a.Token)
		if err != nil {
			t.Fatal(err)
		}
		other, err := s.Authenticate(ctx, b.Token)
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := s.ConfirmedUntil(u); ok {
			t.Fatal("confirmed before the password was entered")
		}
		confirmedAt := time.Now()
		if err := s.ConfirmPassword(ctx, u, "fictional-password"); err != nil {
			t.Fatal(err)
		}
		if !s.Confirmed(u) || s.Confirmed(other) {
			t.Fatal("confirmation leaked across sessions")
		}
		if until, ok := s.ConfirmedUntil(u); !ok || !until.Equal(confirmedAt.Add(ConfirmationTTL)) {
			t.Fatalf("confirmed until %v, %v; want %v", until, ok, confirmedAt.Add(ConfirmationTTL))
		}
		if _, ok := s.ConfirmedUntil(other); ok {
			t.Fatal("other sign-in has a confirmation time")
		}
		time.Sleep(ConfirmationTTL - time.Second)
		if !s.Confirmed(u) {
			t.Fatal("confirmation expired early")
		}
		time.Sleep(time.Second)
		if s.Confirmed(u) || len(s.confirmed) != 0 {
			t.Fatal("expired confirmation survived")
		}
		if _, ok := s.ConfirmedUntil(u); ok {
			t.Fatal("expired confirmation has a time")
		}
	})
}

func TestConfirmationRevocation(t *testing.T) {
	t.Parallel()
	for _, action := range []string{"logout", "revoke", "password", "delete"} {
		t.Run(action, func(t *testing.T) {
			s, _ := setup(t)
			ctx := t.Context()
			u, err := s.CreateUser(ctx, "Robin", "fictional-password", true)
			if err != nil {
				t.Fatal(err)
			}
			g, err := s.CreateSession(ctx, u.ID, Client{})
			if err != nil {
				t.Fatal(err)
			}
			u, err = s.Authenticate(ctx, g.Token)
			if err != nil {
				t.Fatal(err)
			}
			if err := s.ConfirmPassword(ctx, u, "wrong"); !errors.Is(err, ErrInvalidCredentials) {
				t.Fatal(err)
			}
			if s.Confirmed(u) {
				t.Fatal("wrong password confirmed")
			}
			if err := s.ConfirmPassword(ctx, u, "fictional-password"); err != nil {
				t.Fatal(err)
			}
			// A monotonic deadline pauses during macOS sleep. This security
			// window must expire by wall time, as durable sign-ins do.
			expiry := s.confirmed[u.SignInID].expires
			if expiry != expiry.Round(0) {
				t.Fatal("confirmation can be extended by server sleep")
			}
			switch action {
			case "logout":
				err = s.Logout(ctx, g.Token)
			case "revoke":
				err = s.Revoke(ctx, g.SessionID)
			case "password":
				err = s.ChangePassword(ctx, u.ID, "new-fictional-password", g.Token, false)
			case "delete":
				err = s.DeleteUser(ctx, u.ID)
			}
			if err != nil {
				t.Fatal(err)
			}
			if s.Confirmed(u) {
				t.Fatal("confirmation survived " + action)
			}
			if action != "password" {
				if err := s.ConfirmPassword(ctx, u, "fictional-password"); err == nil {
					t.Fatal("revoked session confirmed")
				}
			}
		})
	}
}

// Auth status reads a sign-in's confirmation once, when it runs out and
// whether a passkey made it, and counts the passkeys here without reading
// them (the review of 2026-11-29).
func TestConfirmationAndPasskeysHere(t *testing.T) {
	s, q := setup(t)
	ctx := t.Context()
	u, err := s.CreateUser(ctx, "owner", "owner-password", false)
	if err != nil {
		t.Fatal(err)
	}
	me := User{ID: u.ID, Name: u.Name, SignInID: "aaaaaaaaaaaaaaaa", Kind: KindBrowser}
	if _, ok := s.Confirmation(me); ok {
		t.Fatal("confirmed before confirming")
	}
	s.grantMu.Lock()
	s.recordConfirmation(me, true)
	s.grantMu.Unlock()
	if c, ok := s.Confirmation(me); !ok || !c.ByPasskey || time.Until(c.Until) <= 0 || !s.ConfirmedByPasskey(me) {
		t.Errorf("after a passkey's confirmation: %+v %v", c, ok)
	}
	for i, site := range []string{"media.example.com", "media.example.com", "old.example.net"} {
		if err := q.CreatePasskey(ctx, db.CreatePasskeyParams{PublicID: fmt.Sprintf("%016x", i), UserID: u.ID, CredentialID: []byte{byte(i)}, PublicKey: []byte{1}, RpID: site, Origin: "https://" + site, Name: "k"}); err != nil {
			t.Fatal(err)
		}
	}
	for host, want := range map[string]int64{"media.example.com": 2, "Media.Example.com:443": 2, "old.example.net": 1, "other.example.com": 0, "192.168.1.20": 0} {
		if n, err := s.PasskeysHere(ctx, u.ID, host); err != nil || n != want {
			t.Errorf("%s: %d, %v; want %d", host, n, err, want)
		}
	}
}
