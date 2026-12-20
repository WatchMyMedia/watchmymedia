package api

import (
	_ "embed"
	"slices"
	"strings"
	"testing"

	"watchmymedia/server/internal/challenge"
	"watchmymedia/server/internal/recaptcha"
	"watchmymedia/server/internal/turnstile"
)

// cspDefault is the policy the web app's pages are served with while no
// sign-in check, no casting and no YouTube trailers are on. The web's tests
// read the same file, to check that its pages may do what they do under it
// (open the worker app's link in a frame).
//
//go:embed testdata/csp-default.txt
var cspDefault string

func TestContentSecurityPolicyDefault(t *testing.T) {
	t.Parallel()
	if got, want := contentSecurityPolicy(challenge.Sources{}, false, false), strings.TrimSpace(cspDefault); got != want {
		t.Errorf("the policy with nothing on is\n%s\nnot testdata/csp-default.txt's\n%s", got, want)
	}
}

// The worker app's link may be framed whatever else is on, and its scheme
// is all that is added for it: frame-src lists the check's frames, then
// YouTube's player while trailers are on, then the scheme.
func TestContentSecurityPolicyFramesTheWorkerApp(t *testing.T) {
	t.Parallel()
	for _, check := range []challenge.Sources{{}, turnstile.New().Sources(), recaptcha.New(nil).Sources()} {
		for _, cast := range []bool{false, true} {
			for _, youtube := range []bool{false, true} {
				csp := contentSecurityPolicy(check, cast, youtube)
				want := slices.Clone(check.Frame)
				if youtube {
					want = append(want, youTubeEmbedOrigin)
				}
				want = append(want, "watchmymedia-worker:")
				var frames []string
				for d := range strings.SplitSeq(csp, "; ") {
					if f := strings.Fields(d); len(f) > 0 && f[0] == "frame-src" {
						if frames != nil {
							t.Errorf("two frame-src: %q", csp)
						}
						frames = f[1:]
					}
				}
				if !slices.Equal(frames, want) || strings.Count(csp, "watchmymedia-worker") != 1 {
					t.Errorf("check %v, cast %v, YouTube %v: frame-src %q, not %q", check.Frame, cast, youtube, frames, want)
				}
			}
		}
	}
}
