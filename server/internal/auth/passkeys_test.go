package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/db/dbtest"
	"watchmymedia/server/internal/passkey"
	"watchmymedia/server/internal/passkey/passkeytest"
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

// 2,000 sign-in starts from as many /64s, or from one peer naming a new
// client each time, refused every passkey ceremony on the server for five
// minutes, the household's sign-ins and confirmations included (the review
// of 2026-11-29). One peer is now stopped by its own limit; many addresses
// fill only the sign-in pool, which drops its oldest.
func TestPasskeyCeremoniesCannotBeFilled(t *testing.T) {
	s, q := setup(t)
	const origin = "https://media.example.com"
	ctx := t.Context()

	var te *ThrottledError
	for i := range startPolicy.free + 1 {
		if _, _, err := s.StartPasskeySignIn(peer("203.0.113.9", fmt.Sprintf("198.51.%d.%d", i/250, i%250+1)), origin); err != nil {
			t.Fatalf("start %d -> %v", i+1, err)
		}
	}
	if _, _, err := s.StartPasskeySignIn(peer("203.0.113.9", "198.51.200.1"), origin); !errors.As(err, &te) {
		t.Fatalf("one peer naming a new client each time, past its limit -> %v", err)
	}

	first := ""
	for i := range maxCeremonies {
		id, _, err := s.StartPasskeySignIn(from(fmt.Sprintf("2001:db8:%x::1", i)), origin)
		if err != nil {
			t.Fatalf("start from /64 %d -> %v", i, err)
		}
		if first == "" {
			first = id
		}
	}
	if _, _, err := s.StartPasskeySignIn(from("192.168.1.20"), origin); err != nil {
		t.Errorf("the household's start with the pool full -> %v", err)
	}
	site, _ := s.site(ctx, origin)
	if _, err := s.takeCeremony(first, ceremonySignIn, site, nil); !errors.Is(err, ErrCeremonyGone) {
		t.Errorf("the oldest start was kept: %v", err)
	}

	// Someone signed in confirms with their own budget, one ceremony of a
	// kind per sign-in, the newer replacing the older.
	u, err := q.CreateUser(ctx, db.CreateUserParams{Name: "owner", PasswordHash: "x"})
	if err != nil {
		t.Fatal(err)
	}
	if err := q.CreatePasskey(ctx, db.CreatePasskeyParams{PublicID: "0123456789abcdef", UserID: u.ID, CredentialID: []byte("credential"), PublicKey: []byte{1}, RpID: "media.example.com", Origin: origin, Name: "Phone"}); err != nil {
		t.Fatal(err)
	}
	owner := User{ID: u.ID, Name: u.Name, SignInID: "aaaaaaaaaaaaaaaa", Kind: KindBrowser}
	older, _, err := s.StartPasskeyConfirm(from("192.168.1.20"), owner, origin)
	if err != nil {
		t.Fatalf("confirm with the sign-in pool full -> %v", err)
	}
	newer, _, err := s.StartPasskeyConfirm(from("192.168.1.20"), owner, origin)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.takeCeremony(older, ceremonyConfirm, site, &owner); !errors.Is(err, ErrCeremonyGone) {
		t.Errorf("the older confirmation was kept: %v", err)
	}
	if _, err := s.takeCeremony(newer, ceremonyConfirm, site, &owner); err != nil {
		t.Errorf("the newer confirmation -> %v", err)
	}
	s.pk.mu.Lock()
	defer s.pk.mu.Unlock()
	if n := len(s.pk.pending); n != maxCeremonies || len(s.pk.bySignIn) != 0 {
		t.Errorf("%d ceremonies kept, %d by sign-in", n, len(s.pk.bySignIn))
	}
}

// A "has passkeys" lookup that overlapped the first passkey's addition
// kept its "none" after the addition cleared the cache, so the sign-in
// page didn't offer passkeys at that site until the next change (the
// review of 2026-11-29).
func TestPasskeySiteAnswerAfterAnOverlappingAdd(t *testing.T) {
	s, q := setup(t)
	ctx := t.Context()
	u, err := q.CreateUser(ctx, db.CreateUserParams{Name: "owner", PasswordHash: "x"})
	if err != nil {
		t.Fatal(err)
	}
	const host = "media.example.com"
	// The lookup has its answer (none) when the passkey is added, as
	// FinishPasskeyAdd adds one: the row, then forgetSites.
	s.pk.looked = func() {
		s.pk.looked = nil
		if err := q.CreatePasskey(ctx, db.CreatePasskeyParams{PublicID: "0123456789abcdef", UserID: u.ID, CredentialID: []byte("credential"), PublicKey: []byte{1}, RpID: host, Origin: "https://" + host, Name: "Phone"}); err != nil {
			t.Error(err)
		}
		s.forgetSites()
	}
	if s.SiteHasPasskeys(ctx, host) {
		t.Fatal("the lookup saw the passkey added after its query")
	}
	if !s.SiteHasPasskeys(ctx, host) {
		t.Error("the overlapping lookup's \"none\" was kept")
	}
}

// A database error looking a passkey up is the server's: it was answered
// as an unknown passkey, telling the browser to forget a good one, and
// counted against the client (the review of 2026-11-29).
func TestPasskeySignInDatabaseError(t *testing.T) {
	conn, q := dbtest.Open(t)
	s := New(q, time.Hour, false)
	ctx := from("192.168.1.20")
	const origin = "https://media.example.com"
	a := &passkeytest.Authenticator{Origin: origin, RPID: "media.example.com"}
	if _, err := a.Create(map[string]any{"rp": map[string]any{"id": "media.example.com"}, "user": map[string]any{"id": "AAAA"}, "challenge": "AAAA"}); err != nil {
		t.Fatal(err)
	}
	id, opts, err := s.StartPasskeySignIn(ctx, origin)
	if err != nil {
		t.Fatal(err)
	}
	var options map[string]any
	if err := json.Unmarshal(opts, &options); err != nil {
		t.Fatal(err)
	}
	reply, err := a.Get(options)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(reply)
	_ = conn.Close()
	_, _, _, err = s.FinishPasskeySignIn(ctx, origin, id, b, Client{})
	if err == nil || errors.Is(err, ErrInvalidCredentials) {
		t.Errorf("a database error -> %v", err)
	}
	if a := s.addrLimit.own.byID["192.168.1.20"]; a != nil {
		t.Errorf("counted against the client: %+v", a)
	}
}

func TestClipRunes(t *testing.T) {
	for in, want := range map[string]int{" 鍵鍵 ": 2, strings.Repeat("鍵", 64): 64, strings.Repeat("鍵", 70): 64, strings.Repeat("é", 100): 64} {
		if got := clipRunes(in, maxPasskeyName); utf8.RuneCountInString(got) != want {
			t.Errorf("%.10q -> %d characters, want %d", in, utf8.RuneCountInString(got), want)
		}
	}
}
