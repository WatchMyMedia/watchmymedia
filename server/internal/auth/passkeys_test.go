package auth

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"watchmymedia/server/internal/passkey"
)

// Options are answered once, within five minutes, at the site they were
// given at.
func TestPasskeyCeremonies(t *testing.T) {
	s, _ := setup(t)
	ctx := t.Context()
	const origin = "https://media.example.com"
	site, err := s.site(ctx, origin)
	if err != nil {
		t.Fatal(err)
	}
	id, _, err := s.StartPasskeySignIn(ctx, origin)
	if err != nil {
		t.Fatal(err)
	}
	other, _ := s.site(ctx, "https://old.example.net")
	if _, err := s.takeCeremony(id, ceremonySignIn, other, nil); !errors.Is(err, ErrCeremonyGone) {
		t.Fatalf("another site took the ceremony: %v", err)
	}
	// Taken, it is gone, even though that try failed.
	if _, err := s.takeCeremony(id, ceremonySignIn, site, nil); !errors.Is(err, ErrCeremonyGone) {
		t.Fatalf("a ceremony was taken twice: %v", err)
	}

	id, _, _ = s.StartPasskeySignIn(ctx, origin)
	s.pk.mu.Lock()
	c := s.pk.pending[id]
	c.expires = time.Now().Add(-time.Second)
	s.pk.pending[id] = c
	s.pk.mu.Unlock()
	if _, err := s.takeCeremony(id, ceremonySignIn, site, nil); !errors.Is(err, ErrCeremonyGone) {
		t.Fatalf("an old ceremony was taken: %v", err)
	}
	if _, err := s.takeCeremony(id, ceremonyAdd, site, nil); !errors.Is(err, ErrCeremonyGone) {
		t.Fatal("expected gone")
	}
}

// The Host header is whatever a client sends, so the names whose answer is
// kept stay few.
func TestPasskeySiteCacheBounded(t *testing.T) {
	s, _ := setup(t)
	for i := range 3 * maxSiteCache {
		s.SiteHasPasskeys(t.Context(), fmt.Sprintf("site%d.example.com", i))
	}
	s.pk.mu.Lock()
	defer s.pk.mu.Unlock()
	if n := len(s.pk.sites); n > maxSiteCache {
		t.Fatalf("%d sites kept, want at most %d", n, maxSiteCache)
	}
}

func TestPasskeysOffRefuses(t *testing.T) {
	s, _ := setup(t)
	s.SetPasskeysOff(true)
	if _, _, err := s.StartPasskeySignIn(t.Context(), "https://media.example.com"); !errors.Is(err, ErrPasskeysOff) {
		t.Fatalf("start while off: %v", err)
	}
	if s.SiteHasPasskeys(t.Context(), "media.example.com") {
		t.Fatal("has passkeys while off")
	}
}

// A localhost site is the server's own machine: browsers let any page at
// http://localhost use passkeys for it, so only a client on this machine
// may start or answer a ceremony there.
func TestPasskeyLocalhostOnlyFromThisMachine(t *testing.T) {
	s, _ := setup(t)
	for _, c := range []struct {
		ctx  context.Context
		want error
	}{
		{from("127.0.0.1"), nil},
		{from("::1"), nil},
		{from("192.168.1.5"), passkey.ErrSite},
		{viaProxy("127.0.0.1"), passkey.ErrSite},
		{context.Background(), passkey.ErrSite},
	} {
		for _, origin := range []string{"http://localhost:27587", "https://media.localhost"} {
			if _, err := s.site(c.ctx, origin); !errors.Is(err, c.want) && (c.want != nil || err != nil) {
				t.Errorf("%s from %v -> %v, want %v", origin, c.ctx, err, c.want)
			}
		}
	}
	if _, err := s.site(from("192.168.1.5"), "https://media.example.com"); err != nil {
		t.Errorf("a site by name from the LAN -> %v", err)
	}
}
