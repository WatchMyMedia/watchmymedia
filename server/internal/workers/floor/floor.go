// Package floor is what a transcoding worker may be moved to: a release's
// version, at the floor or later. The worker program decides with it which
// version its updater installs, and the Mac's launch daemon, which runs as
// root, checks again with it what the worker asks for.
package floor

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Version is the oldest version a worker moves to: the first release whose
// workers join by approval. One before it has no worker program to run, so
// a Mac or Windows app that installed it would be left with a service that
// never starts again. internal/workers/testdata/worker-floor.txt holds the
// same, for the apps' tests and the release workflow, which refuses a tag
// before it.
const Version = "3.3.0"

// release is a version a release has, in its bare form. No number has a
// leading zero: 03.3.0 is no release's, and an updater that took it would
// name a version no feed or package has. Nor more than nine digits, which
// no release has and an int holds on every system, so a version is never
// compared by a number that overflowed, and none is longer than 45 bytes:
// the match stops at the first byte past that, however long the string.
// deploy/release/floor.sh holds a tag to the same.
var release = regexp.MustCompile(`^(0|[1-9]\d{0,8})\.(0|[1-9]\d{0,8})\.(0|[1-9]\d{0,8})(-(alpha|beta|rc)\.(0|[1-9]\d{0,8}))?$`)

// Bare is v without the v a release build is stamped with: the release
// workflow builds with its tag's name (v3.3.0) and a development build has
// none (3.3.0). One leading v is dropped. Versions are compared in this
// form, the server's and the worker's alike, and written in it for what
// installs an update and for the apps.
func Bare(v string) string { return strings.TrimPrefix(v, "v") }

// Release reports whether v is a version a release has, in its bare form
// (take it through Bare first), as in 3.3.0 or 3.4.0-beta.1, and nothing
// else: no v, no build suffix, no spaces, no number with a leading zero.
func Release(v string) bool { return release.MatchString(v) }

// Reached reports whether v, bare, is a release's version at Version or
// later, by its numbers alone: a pre-release of the floor's own version
// counts, since every one was made with workers joining by approval.
func Reached(v string) bool {
	have, ok := numbers(v)
	floor, _ := numbers(Version)
	return Release(v) && ok && slices.Compare(have, floor) >= 0
}

// Same reports whether a and b are one version, stamped or not.
func Same(a, b string) bool { return Bare(a) == Bare(b) }

// numbers is the major, minor and patch numbers of the release version v;
// false when one isn't a number an int holds.
func numbers(v string) ([]int, bool) {
	core, _, _ := strings.Cut(v, "-")
	var n []int
	for part := range strings.SplitSeq(core, ".") {
		i, err := strconv.Atoi(part)
		if err != nil {
			return nil, false
		}
		n = append(n, i)
	}
	return n, true
}
