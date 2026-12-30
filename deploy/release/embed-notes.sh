#!/bin/sh
# Puts a release's notes where the server embeds them, for Settings' What's
# new in this version (getUpdateStatus' currentNotes): the section of
# CHANGELOG.md that notes.sh prints, which the GitHub release has too, in
# server/internal/updates/notes/X.Y.Z.md. A pre-release (v1.2.3-rc.1) gets
# the section of the release it leads to. A version that is no release's (a
# development build's: dev, a commit between tags, a dirty tree) leaves
# none, and so does a release whose section is missing, which it says. It
# removes what an earlier build left first, so a build never carries
# another version's notes.
#
# Every way the server is built runs it before go build: the Makefile's
# builds, the Docker image (deploy/Dockerfile) and windows/build.sh.
#
#   deploy/release/embed-notes.sh VERSION
set -eu

root=$(cd "$(dirname "$0")/../.." && pwd)
dir=$root/server/internal/updates/notes
version=${1:-}
bare=${version#v}

rm -f "$dir"/*.md
if ! printf '%s\n' "$bare" | grep -Eq '^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-(alpha|beta|rc)\.(0|[1-9][0-9]*))?$'; then
  exit 0
fi
release=${bare%%-*}
# Without carriage returns: a Windows checkout (windows/build.sh in CI) can
# have them, and notes.sh would then find no section.
if notes=$(tr -d '\r' < "$root/CHANGELOG.md" | sh "$root/deploy/release/notes.sh" "v$bare" - 2>/dev/null); then
  printf '%s\n' "$notes" > "$dir/$release.md"
else
  echo "embed-notes.sh: CHANGELOG.md has no notes for $release; the server is built without them" >&2
fi
