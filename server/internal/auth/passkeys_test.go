package auth

import (
	"errors"
	"fmt"
	"testing"
	"time"
)

// Options are answered once, within five minutes, at the site they were
// given at.
func TestPasskeyCeremonies(t *testing.T) {
	s, _ := setup(t)
	ctx := t.Context()
	const origin = "https://media.example.com"
	site, err := s.site(origin)
	if err != nil {
		t.Fatal(err)
	}
	id, _, err := s.StartPasskeySignIn(ctx, origin)
	if err != nil {
		t.Fatal(err)
	}
	other, _ := s.site("https://old.example.net")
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
