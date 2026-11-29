package challenge

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// check is a provider that passes the token "ok".
type check struct{ name string }

func (c check) Name() string           { return c.name }
func (c check) Words() Words           { return Words{Product: c.name, Company: "Example"} }
func (c check) ValidKey(string) bool   { return true }
func (c check) Recognizes(string) bool { return false }
func (c check) Sources() Sources       { return Sources{} }
func (c check) Meter() *Meter          { return nil }
func (c check) CheckSecret(context.Context, string) error {
	return nil
}

func (c check) VerifyWith(_ context.Context, secret, token, _ string) error {
	if token == "ok" && secret != "" {
		return nil
	}
	return NewFailure(ErrRejected, c.name+" says no")
}

// store is Settings in memory.
type store struct {
	mu     sync.Mutex
	values map[string]string
	sets   int
	fail   error
}

func (s *store) Get(_ context.Context, key, def string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if v, ok := s.values[key]; ok {
		return v, nil
	}
	return def, nil
}

func (s *store) Set(ctx context.Context, key, value string) error {
	return s.SetMany(ctx, map[string]string{key: value})
}

func (s *store) SetMany(_ context.Context, values map[string]string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail != nil {
		return s.fail
	}
	s.sets++
	if s.values == nil {
		s.values = map[string]string{}
	}
	for k, v := range values {
		if v == "" {
			delete(s.values, k)
		} else {
			s.values[k] = v
		}
	}
	return nil
}

func (s *store) writes() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sets
}

func (s *store) snapshot() map[string]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return maps.Clone(s.values)
}

var (
	first  = check{"turnstile"}
	second = check{"recaptcha"}
)

func TestGateOffUntilBothKeys(t *testing.T) {
	t.Parallel()
	g := NewGate(first, second)
	if g.Required() {
		t.Fatal("on without keys")
	}
	if p, site := g.On(); p != nil || site != "" {
		t.Errorf("on = %v %q", p, site)
	}
	if err := g.Verify(t.Context(), "", ""); err != nil {
		t.Errorf("verify while off -> %v", err)
	}
	g.Set(second, "site", "")
	if g.Required() {
		t.Error("on without a secret")
	}
	g.Set(second, "site", "secret")
	if p, site := g.On(); p != second || site != "site" || !g.Required() {
		t.Errorf("on = %v %q", p, site)
	}
	if err := g.Verify(t.Context(), "ok", ""); err != nil {
		t.Errorf("verify -> %v", err)
	}
	if err := g.Verify(t.Context(), "nope", ""); !errors.Is(err, ErrRejected) || Public(err) != "recaptcha says no" {
		t.Errorf("verify a bad token -> %v", err)
	}
	g.Disabled = true
	if p, _ := g.On(); g.Required() || p != nil {
		t.Error("on while disabled")
	}
	// The keys stay as set, for Settings to show.
	if p, site, secret := g.Keys(); p != second || site != "site" || secret != "secret" {
		t.Errorf("keys while disabled = %v %q %q", p, site, secret)
	}
	var none *Gate
	if none.Required() || none.Verify(t.Context(), "", "") != nil || none.Providers() != nil || none.Provider("turnstile") != nil {
		t.Error("a nil gate is on")
	}
	if g.Provider("recaptcha") != second || g.Provider("other") != nil {
		t.Error("Provider by name")
	}
}

// Saving one check's keys forgets the other's in the same write, so at most
// one pair is ever saved; a refused write leaves the check that was on.
func TestGateSaveSwitches(t *testing.T) {
	t.Parallel()
	s := &store{}
	g := NewGate(first, second)
	if err := g.Save(t.Context(), s, first, "ts-site", "ts-secret"); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"auth.turnstile.site_key": "ts-site", "auth.turnstile.secret_key": "ts-secret"}
	if got := s.snapshot(); !maps.Equal(got, want) {
		t.Errorf("saved %v", got)
	}
	if err := g.Save(t.Context(), s, second, "rc-site", "rc-secret"); err != nil {
		t.Fatal(err)
	}
	want = map[string]string{"auth.recaptcha.site_key": "rc-site", "auth.recaptcha.secret_key": "rc-secret"}
	if got := s.snapshot(); !maps.Equal(got, want) || s.sets != 2 {
		t.Errorf("after switching: %v in %d writes", got, s.sets)
	}
	if p, _ := g.On(); p != second {
		t.Errorf("on = %v", p)
	}
	s.fail = errors.New("disk full")
	if err := g.Save(t.Context(), s, first, "ts-site", "ts-secret"); err == nil {
		t.Fatal("saved through a failed write")
	}
	if p, _ := g.On(); p != second {
		t.Errorf("a failed switch left %v on", p)
	}
	s.fail = nil
	if err := g.Save(t.Context(), s, nil, "", ""); err != nil {
		t.Fatal(err)
	}
	if got := s.snapshot(); len(got) != 0 || g.Required() {
		t.Errorf("turning off left %v, on %v", got, g.Required())
	}
}

// A database edited by hand can hold two pairs: the first provider wins.
func TestGateLoad(t *testing.T) {
	t.Parallel()
	s := &store{values: map[string]string{
		"auth.turnstile.site_key": "ts-site", "auth.turnstile.secret_key": "ts-secret",
		"auth.recaptcha.site_key": "rc-site", "auth.recaptcha.secret_key": "rc-secret",
	}}
	g := NewGate(first, second)
	ignored, err := g.Load(t.Context(), s)
	if err != nil {
		t.Fatal(err)
	}
	if p, site := g.On(); p != first || site != "ts-site" || len(ignored) != 1 || ignored[0] != second {
		t.Errorf("on %v %q, ignored %v", p, site, ignored)
	}
	// A half pair counts as none.
	s = &store{values: map[string]string{"auth.turnstile.site_key": "ts-site", "auth.recaptcha.site_key": "rc-site", "auth.recaptcha.secret_key": "rc-secret"}}
	ignored, err = g.Load(t.Context(), s)
	if p, _ := g.On(); err != nil || p != second || len(ignored) != 0 {
		t.Errorf("on %v, ignored %v, %v", p, ignored, err)
	}
	if ignored, err := g.Load(t.Context(), &store{}); err != nil || len(ignored) != 0 || g.Required() {
		t.Errorf("nothing saved: on %v, %v", g.Required(), err)
	}
}

func TestPublic(t *testing.T) {
	t.Parallel()
	own := NewFailure(ErrOverQuota, "the company's words")
	wrapped := fmt.Errorf("%w (Over free quota)", own)
	if Public(wrapped) != "the company's words" || !errors.Is(wrapped, ErrUnavailable) || !errors.Is(wrapped, ErrOverQuota) || errors.Is(wrapped, ErrRejected) {
		t.Errorf("Public = %q", Public(wrapped))
	}
	if Public(fmt.Errorf("%w: detail", ErrRejected)) != ErrRejected.Error() {
		t.Error("a bare kind")
	}
}

// Only what is shaped like a token is sent: each call costs a check, and
// junk sent as a token spent Google's free month (the review of
// 2026-11-29).
func TestSendable(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		token, want string
		ok          bool
	}{
		{"", "", false}, {"   ", "", false}, {"ab", "", false},
		{" abc ", "abc", true}, {"abcdef", "abcdef", true}, {"abcdefg", "", false},
		{"0.a_b-", "0.a_b-", true}, {"a b c", "", false}, {`"><x>`, "", false}, {"ab+/=", "", false}, {"ab\u00e9", "", false},
	} {
		if got, ok := Sendable(c.token, 3, 6); ok != c.ok || ok && got != c.want {
			t.Errorf("%q -> %q %v", c.token, got, ok)
		}
	}
	// Cloudflare's and Google's test keys' tokens are sent.
	for _, token := range []string{"XXXX.DUMMY.TOKEN.XXXX", "03AFcWeA6Ff2D2bE1Q-g_mF8oK5yZ0Qm3xV4aR7c9JkL2pN"} {
		if _, ok := Sendable(token, 20, 4096); !ok {
			t.Errorf("%q refused", token)
		}
	}
}

// The month's count starts again each calendar month, and is written by
// Flush (and Run), never by the check that counted it.
func TestMeter(t *testing.T) {
	t.Parallel()
	s := &store{}
	clock := time.Date(2026, 11, 30, 23, 58, 0, 0, time.UTC)
	m := NewMeter(10000, "auth.recaptcha.checks", s)
	m.now = func() time.Time { return clock }
	for range 3 {
		m.Add()
	}
	if m.Count() != 3 || s.sets != 0 {
		t.Errorf("count %d, %d writes while counting", m.Count(), s.sets)
	}
	if err := m.Flush(t.Context()); err != nil || s.sets != 1 || s.snapshot()["auth.recaptcha.checks"] != "2026-11 3" {
		t.Errorf("flush: %v, %d writes, saved %q", err, s.sets, s.snapshot()["auth.recaptcha.checks"])
	}
	if err := m.Flush(t.Context()); err != nil || s.sets != 1 {
		t.Errorf("a flush with nothing new wrote: %d writes", s.sets)
	}
	m.Add()
	// A write that fails is tried again by the next flush.
	s.fail = errors.New("database is locked")
	if err := m.Flush(t.Context()); err == nil {
		t.Error("a failed write reported success")
	}
	s.fail = nil
	if err := m.Flush(t.Context()); err != nil || s.snapshot()["auth.recaptcha.checks"] != "2026-11 4" || s.sets != 2 {
		t.Errorf("after a failed write: saved %q in %d writes, %v", s.snapshot()["auth.recaptcha.checks"], s.sets, err)
	}
	// A restart reads it back.
	again := NewMeter(10000, "auth.recaptcha.checks", s)
	again.now = m.now
	if err := again.Load(t.Context()); err != nil || again.Count() != 4 {
		t.Errorf("loaded %d, %v", again.Count(), err)
	}
	// December starts from nothing, read or counted.
	clock = clock.Add(3 * time.Minute)
	if m.Count() != 0 {
		t.Errorf("December's count = %d", m.Count())
	}
	if err := again.Load(t.Context()); err != nil || again.Count() != 0 {
		t.Errorf("November's count read in December: %d, %v", again.Count(), err)
	}
	m.Add()
	if err := m.Flush(t.Context()); err != nil || m.Count() != 1 || s.snapshot()["auth.recaptcha.checks"] != "2026-12 1" {
		t.Errorf("December: %d, saved %q, %v", m.Count(), s.snapshot()["auth.recaptcha.checks"], err)
	}
	if err := NewMeter(1, "k", &store{values: map[string]string{"k": "garbage"}}).Load(t.Context()); err == nil {
		t.Error("read a garbled count")
	}
	m.SetOverQuota(true)
	if !m.OverQuota() {
		t.Error("over quota not kept")
	}
	var none *Meter
	none.Add()
	none.SetOverQuota(true)
	none.Run(t.Context())
	if none.Count() != 0 || none.OverQuota() || none.Load(t.Context()) != nil || none.Flush(t.Context()) != nil {
		t.Error("a nil meter counts")
	}
}

// Run writes the count once a minute while it changes, off the requests
// that count it.
func TestMeterRun(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		s := &store{}
		m := NewMeter(10000, "auth.recaptcha.checks", s)
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() { defer close(done); m.Run(ctx) }()
		m.Add()
		m.Add()
		synctest.Wait()
		if s.writes() != 0 {
			t.Fatalf("%d writes before the minute", s.writes())
		}
		time.Sleep(meterWriteEvery)
		synctest.Wait()
		if s.writes() != 1 || !strings.HasSuffix(s.snapshot()["auth.recaptcha.checks"], " 2") {
			t.Errorf("after a minute: %d writes, saved %q", s.writes(), s.snapshot()["auth.recaptcha.checks"])
		}
		time.Sleep(meterWriteEvery)
		synctest.Wait()
		if s.writes() != 1 {
			t.Errorf("wrote %d times with nothing new", s.writes())
		}
		cancel()
		<-done
	})
}

// siteverify is asked with the secret key in the form, and answers where it
// was asked: a redirect, to its own host or another, is no answer.
func TestSiteverifyFollowsNoRedirect(t *testing.T) {
	t.Parallel()
	var followed atomic.Bool
	elsewhere := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		followed.Store(true)
		_, _ = w.Write([]byte(`{"success":true}`))
	}))
	t.Cleanup(elsewhere.Close)
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, elsewhere.URL, http.StatusTemporaryRedirect)
	}))
	t.Cleanup(redirect.Close)
	v := NewVerifier(redirect.URL)
	v.Errors = Errors{Rejected: ErrRejected, Unavailable: ErrUnavailable, BadSecret: ErrBadSecret}
	v.MinToken, v.MaxToken = 1, 100
	if err := v.VerifyWith(t.Context(), "secret", "a-token-from-the-widget", ""); !errors.Is(err, ErrUnavailable) {
		t.Errorf("a redirect -> %v", err)
	}
	if followed.Load() {
		t.Error("followed the redirect with the secret key")
	}
}

// metered is a check with a monthly count, as Google's is.
type metered struct {
	check
	m *Meter
}

func (c metered) Meter() *Meter { return c.m }

// The checks are scarce once this month's have used 80% of the free ones,
// counted by the provider's own meter, read back after a restart; a check
// without a monthly limit never is.
func TestGateScarce(t *testing.T) {
	t.Parallel()
	s := &store{}
	clock := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	m := NewMeter(10000, "auth.recaptcha.checks", s)
	m.now = func() time.Time { return clock }
	g := NewGate(first, metered{second, m})
	g.Set(g.Provider("recaptcha"), "site", "secret")
	for range 7999 {
		m.Add()
	}
	if g.Scarce() {
		t.Error("scarce at 7,999 of 10,000")
	}
	m.Add()
	if !g.Scarce() {
		t.Error("not scarce at 8,000 of 10,000")
	}
	if err := m.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	again := NewMeter(10000, "auth.recaptcha.checks", s)
	again.now = m.now
	if err := again.Load(t.Context()); err != nil || !again.Scarce() {
		t.Errorf("after a restart: %d, %v", again.Count(), err)
	}
	// A new month has plenty again.
	clock = clock.AddDate(0, 1, 0)
	if g.Scarce() {
		t.Error("scarce in a new month")
	}
	g.Set(first, "site", "secret")
	if g.Scarce() {
		t.Error("a check without a monthly limit is scarce")
	}
	g.Disabled = true
	g.Set(g.Provider("recaptcha"), "site", "secret")
	if g.Scarce() {
		t.Error("scarce while sign-in protection is off")
	}
}
