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

// release is a version a release has.
var release = regexp.MustCompile(`^\d+\.\d+\.\d+(-(alpha|beta|rc)\.\d+)?$`)

// Release reports whether v is a version a release has, as in 3.3.0 or
// 3.4.0-beta.1, and nothing else: no v, no build suffix, no spaces.
func Release(v string) bool { return release.MatchString(v) }

// Reached reports whether v is a release's version at Version or later, by
// its numbers alone: a pre-release of the floor's own version counts,
// since every one was made with workers joining by approval.
func Reached(v string) bool {
	return Release(v) && slices.Compare(numbers(v), numbers(Version)) >= 0
}

// numbers is the major, minor and patch numbers of the release version v.
func numbers(v string) []int {
	core, _, _ := strings.Cut(v, "-")
	var n []int
	for part := range strings.SplitSeq(core, ".") {
		i, _ := strconv.Atoi(part)
		n = append(n, i)
	}
	return n
}
