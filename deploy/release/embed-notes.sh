#!/bin/sh
# Puts a release's notes where the server embeds them, for Settings' What's
# new in this version (getUpdateStatus' currentNotes): the section of
# CHANGELOG.md that notes.sh prints, which the GitHub release has too, in
# server/internal/updates/notes/X.Y.Z.md. A pre-release (v1.2.3-rc.1) gets
# the section of the release it leads to. A version that is no release's (a
# development build's: dev, a commit between tags, a dirty tree) leaves
# none, and so does a release whose section is missing, which it says. A
# release whose section is there but can't be read (empty, or notes.sh
# failing) fails the build: the server would ship without its notes. It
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
if [ ! -f "$root/CHANGELOG.md" ]; then
  echo "embed-notes.sh: there is no CHANGELOG.md to take $release's notes from" >&2
  exit 1
fi
# Without carriage returns: a Windows checkout (windows/build.sh in CI) can
# have them, and notes.sh would then find no section.
changelog=$(tr -d '\r' < "$root/CHANGELOG.md")
# Whether there is a section at all, as notes.sh finds one (its heading's
# second word). awk reads to the end, so printf never writes to a closed
# pipe.
if ! printf '%s\n' "$changelog" | awk -v v="$release" '$1 == "##" && $2 == v { found = 1 } END { exit !found }'; then
  echo "embed-notes.sh: CHANGELOG.md has no notes for $release; the server is built without them" >&2
  exit 0
fi
if ! notes=$(printf '%s\n' "$changelog" | sh "$root/deploy/release/notes.sh" "v$bare" -); then
  echo "embed-notes.sh: CHANGELOG.md has a section for $release, but notes.sh could not read it; the build stops rather than ship the server without its notes" >&2
  exit 1
fi
printf '%s\n' "$notes" > "$dir/$release.md"
