package recaptcha

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"

	"watchmymedia/server/internal/challenge"
)

// Google's published v2 test keys: every token passes.
const (
	testSite   = "6LeIxAcTAAAAAJcZVRqyHh71UMIEGNQ_MXjiZKhI"
	testSecret = "6LeIxAcTAAAAAGG-vFI1TnRWxMZNFuojJ4WifJWe"
	// A made-up secret the fake knows: it passes goodToken only.
	knownSecret = "6LfakeAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	goodToken   = "a-token-from-the-checkbox"
	// A token shaped like one that the known secret rejects.
	rejectedToken = "a-token-google-rejects"
)

// fake answers like Google's siteverify: the test secret passes every
// token, the known secret passes goodToken, and any other secret is unknown.
// replies, when set, are given in turn instead (a status, then a body).
type fake struct {
	mu      sync.Mutex
	forms   []url.Values
	replies []reply
}

type reply struct {
	status int
	body   string
}

func (f *fake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	f.mu.Lock()
	f.forms = append(f.forms, r.PostForm)
	var next *reply
	if len(f.replies) > 0 {
		next = &f.replies[0]
		f.replies = f.replies[1:]
	}
	f.mu.Unlock()
	if next != nil {
		w.WriteHeader(next.status)
		_, _ = w.Write([]byte(next.body))
		return
	}
	out := challenge.Reply{}
	switch r.PostForm.Get("secret") {
	case testSecret:
		out.Success = true
	case knownSecret:
		out.Success = r.PostForm.Get("response") == goodToken
		if !out.Success {
			out.ErrorCodes = []string{"invalid-input-response"}
		}
	case "":
		out.ErrorCodes = []string{"missing-input-secret"}
	default:
		out.ErrorCodes = []string{"invalid-input-secret"}
	}
	_ = json.NewEncoder(w).Encode(out)
}

func (f *fake) calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.forms)
}

func newVerifier(t *testing.T, f *fake) *Verifier {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	v := New(challenge.NewMeter(FreeChecks, "auth.recaptcha.checks", nil))
	v.URL = srv.URL
	return v
}

// Every reply siteverify can give, and what sign-in makes of it.
func TestVerifyReplies(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name    string
		replies []reply
		want    error // nil passes
		over    bool  // the meter says over quota after it
	}{
		{"success", []reply{{200, `{"success":true,"challenge_ts":"2026-11-29T10:00:00Z","hostname":"localhost"}`}}, nil, false},
		{"missing-input-secret", []reply{{200, `{"success":false,"error-codes":["missing-input-secret"]}`}}, challenge.ErrUnavailable, false},
		{"invalid-input-secret", []reply{{200, `{"success":false,"error-codes":["invalid-input-secret"]}`}}, challenge.ErrUnavailable, false},
		{"missing-input-response", []reply{{200, `{"success":false,"error-codes":["missing-input-response"]}`}}, challenge.ErrRejected, false},
		{"invalid-input-response", []reply{{200, `{"success":false,"error-codes":["invalid-input-response"]}`}}, challenge.ErrRejected, false},
		{"bad-request", []reply{{200, `{"success":false,"error-codes":["bad-request"]}`}}, challenge.ErrUnavailable, false},
		{"timeout-or-duplicate", []reply{{200, `{"success":false,"error-codes":["timeout-or-duplicate"]}`}}, challenge.ErrRejected, false},
		// Over Google's free limit without billing, every token "passes".
		{"over free quota", []reply{{200, `{"success":true,"score":0.9,"error-codes":["Over free quota"]}`}}, challenge.ErrOverQuota, true},
		{"over free quota, failing", []reply{{200, `{"success":false,"error-codes":["Over free quota"]}`}}, challenge.ErrOverQuota, true},
		// Said anywhere else in the reply, it must not pass every token
		// either (the review of 2026-11-29).
		{"over free quota outside error-codes", []reply{{200, `{"success":true,"score":0.9,"reasons":["Over free quota"]}`}}, challenge.ErrOverQuota, true},
		{"over free quota as a message", []reply{{200, `{"success":true,"error-message":"Over free quota."}`}}, challenge.ErrOverQuota, true},
		{"over free quota as a key", []reply{{200, `{"success":true,"details":{"quota_exceeded":true}}`}}, challenge.ErrOverQuota, true},
		// The site's own names say nothing about Google's quota.
		{"a site named quota", []reply{{200, `{"success":true,"hostname":"quota.example.com","action":"quota"}`}}, nil, false},
		{"a 5xx, then success", []reply{{503, `unavailable`}, {200, `{"success":true}`}}, nil, false},
		// The first try may have used the token before its answer was lost.
		{"a duplicate after a retry", []reply{{502, ``}, {200, `{"success":false,"error-codes":["timeout-or-duplicate"]}`}}, challenge.ErrUnavailable, false},
		{"two 5xx", []reply{{500, ``}, {500, ``}}, challenge.ErrUnavailable, false},
		{"not JSON", []reply{{200, `<html>`}}, challenge.ErrUnavailable, false},
		// What isn't an answer about the token says nothing about the
		// visitor: it was counted against them as a rejection (the review
		// of 2026-11-29).
		{"a 4xx with JSON", []reply{{403, `{"error":"forbidden"}`}}, challenge.ErrUnavailable, false},
		{"a 4xx with codes", []reply{{400, `{"success":false,"error-codes":["invalid-input-response"]}`}}, challenge.ErrUnavailable, false},
		{"429 with Google's API error", []reply{{429, `{"error":{"code":429,"status":"RESOURCE_EXHAUSTED"}}`}}, challenge.ErrUnavailable, false},
		{"an empty object", []reply{{200, `{}`}}, challenge.ErrUnavailable, false},
		{"null", []reply{{200, `null`}}, challenge.ErrUnavailable, false},
		{"codes only", []reply{{200, `{"error-codes":["invalid-input-response"]}`}}, challenge.ErrRejected, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f := &fake{replies: c.replies}
			v := newVerifier(t, f)
			err := v.VerifyWith(t.Context(), knownSecret, goodToken, "198.51.100.7")
			if c.want == nil && err != nil || c.want != nil && !errors.Is(err, c.want) {
				t.Errorf("-> %v, want %v", err, c.want)
			}
			if got := v.Checks.OverQuota(); got != c.over {
				t.Errorf("over quota = %v", got)
			}
			// Over the limit is refused like an outage, in Google's words.
			if c.over && (!errors.Is(err, challenge.ErrUnavailable) || !strings.HasPrefix(challenge.Public(err), "Google's free checks for this month are used up")) {
				t.Errorf("over quota -> %v (%q)", err, challenge.Public(err))
			}
		})
	}
}

func TestVerify(t *testing.T) {
	t.Parallel()
	f := &fake{}
	v := newVerifier(t, f)
	ctx := t.Context()
	if err := v.VerifyWith(ctx, knownSecret, goodToken, "198.51.100.7"); err != nil {
		t.Fatalf("passing token -> %v", err)
	}
	form := f.forms[0]
	if form.Get("remoteip") != "198.51.100.7" || form.Get("response") != goodToken || form.Get("secret") != knownSecret {
		t.Errorf("form = %v", form)
	}
	if form.Has("idempotency_key") {
		t.Error("sent Cloudflare's idempotency key")
	}
	if err := v.VerifyWith(ctx, knownSecret, rejectedToken, ""); !errors.Is(err, ErrRejected) || errors.Is(err, challenge.ErrNotSent) {
		t.Errorf("bad token -> %v", err)
	}
	if f.forms[1].Has("remoteip") {
		t.Error("sent an unknown address")
	}
	// A token without a token's shape is refused without asking Google.
	n := f.calls()
	for _, junk := range []string{"  ", "junk", "made-up", strings.Repeat("x", maxTokenLen+1), "a token with spaces in it", `{"token":"a-token-from-the-checkbox"}`} {
		if err := v.VerifyWith(ctx, knownSecret, junk, ""); !errors.Is(err, ErrRejected) || !errors.Is(err, challenge.ErrNotSent) {
			t.Errorf("%.20q -> %v", junk, err)
		}
	}
	if err := v.VerifyWith(ctx, knownSecret, strings.Repeat("x", maxTokenLen), ""); !errors.Is(err, ErrRejected) || errors.Is(err, challenge.ErrNotSent) {
		t.Errorf("long token -> %v", err)
	}
	if f.calls() != n+1 {
		t.Errorf("%d calls for the junk and the long token, want 1", f.calls()-n)
	}
	if err := v.VerifyWith(ctx, testSecret, rejectedToken, ""); err != nil {
		t.Errorf("Google's test secret -> %v", err)
	}
	// Every answer Google gave is counted; the refused tokens weren't sent.
	if got := v.Checks.Count(); got != 4 {
		t.Errorf("counted %d checks, want 4", got)
	}
}

// Once the month's checks are used up, a check that passes again (billing
// linked, or a new month) clears the warning.
func TestOverQuotaClears(t *testing.T) {
	t.Parallel()
	f := &fake{replies: []reply{{200, `{"success":true,"score":0.9,"error-codes":["Over free quota"]}`}}}
	v := newVerifier(t, f)
	if err := v.VerifyWith(t.Context(), knownSecret, goodToken, ""); !errors.Is(err, challenge.ErrOverQuota) || !v.Checks.OverQuota() {
		t.Fatalf("over quota -> %v", err)
	}
	if err := v.VerifyWith(t.Context(), knownSecret, rejectedToken, ""); err == nil || !v.Checks.OverQuota() {
		t.Errorf("a rejected token cleared the warning: %v", err)
	}
	if err := v.VerifyWith(t.Context(), knownSecret, goodToken, ""); err != nil || v.Checks.OverQuota() {
		t.Errorf("a pass -> %v, over quota %v", err, v.Checks.OverQuota())
	}
}

func TestCheckSecret(t *testing.T) {
	t.Parallel()
	v := newVerifier(t, &fake{})
	ctx := t.Context()
	for _, s := range []string{knownSecret, testSecret} {
		if err := v.CheckSecret(ctx, s); err != nil {
			t.Errorf("%s -> %v", s, err)
		}
	}
	if err := v.CheckSecret(ctx, "6LnotarealsecretAAAAAAAAAAAAAAAAAAAAAAAA"); !errors.Is(err, challenge.ErrBadSecret) || !strings.Contains(err.Error(), "refused by Google") {
		t.Errorf("unknown secret -> %v", err)
	}
	down := newVerifier(t, &fake{replies: []reply{{500, ``}, {500, ``}}})
	if err := down.CheckSecret(ctx, knownSecret); !errors.Is(err, challenge.ErrUnavailable) {
		t.Errorf("Google down -> %v", err)
	}
}

func TestValidKey(t *testing.T) {
	t.Parallel()
	v := New(nil)
	for _, k := range []string{testSite, testSecret, knownSecret} {
		if !v.ValidKey(k) || !v.Recognizes(k) {
			t.Errorf("%q refused", k)
		}
	}
	for _, k := range []string{"", "6Lshort", "0x4AAAAAAABkMYinukE8nzY", "1x00000000000000000000AA", "6L" + strings.Repeat("A", 37) + " ", `6L"><script>AAAAAAAAAAAAAAAAAAAAAAAAAAAA`} {
		if v.ValidKey(k) {
			t.Errorf("%q accepted", k)
		}
	}
}

// TestGoogle runs against the real siteverify with Google's v2 test keys
// when WATCHMYMEDIA_TEST_RECAPTCHA=1 (it needs the internet).
func TestGoogle(t *testing.T) {
	if os.Getenv("WATCHMYMEDIA_TEST_RECAPTCHA") != "1" {
		t.Skip("set WATCHMYMEDIA_TEST_RECAPTCHA=1 to call Google")
	}
	v := New(nil)
	ctx := context.Background()
	if err := v.VerifyWith(ctx, testSecret, "a-token-for-google-test-keys", "198.51.100.7"); err != nil {
		t.Errorf("test secret -> %v", err)
	}
	if err := v.CheckSecret(ctx, testSecret); err != nil {
		t.Errorf("check test secret -> %v", err)
	}
	if err := v.CheckSecret(ctx, "6LnotarealsecretAAAAAAAAAAAAAAAAAAAAAAAA"); !errors.Is(err, challenge.ErrBadSecret) {
		t.Errorf("check made-up secret -> %v", err)
	}
}
