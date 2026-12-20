#!/bin/sh
# Fails when a release's tag is a version before the workers' floor, the
# oldest version a transcoding worker moves to
# (server/internal/workers/testdata/worker-floor.txt, or FILE, "-" for
# stdin). A worker follows its server's version only from the floor on, so
# a release before the floor would never be followed, and a floor above the
# release that carries it would keep every worker where it is. A
# pre-release counts as its release's version, as the workers count it.
#
#   deploy/release/floor.sh v1.2.3[-pre] [FILE]
set -eu

tag=${1:?usage: floor.sh vMAJOR.MINOR.PATCH[-pre] [FILE]}
root=$(cd "$(dirname "$0")/../.." && pwd)
file=${2:-$root/server/internal/workers/testdata/worker-floor.txt}
version=${tag#v}
version=${version%%-*}
if [ "$file" = - ]; then
  floor=$(cat)
else
  floor=$(cat "$file")
fi

# The major, minor and patch numbers of a version, or nothing. No number
# has a leading zero or more than nine digits, as the workers'
# floor.Release holds too: awk reads a longer one as a rounded float.
numbers() {
  printf '%s\n' "$1" | awk -F. 'function num(s) { return s ~ /^(0|[1-9][0-9]*)$/ && length(s) <= 9 } NR == 1 && NF == 3 && num($1) && num($2) && num($3) { print $1 + 0, $2 + 0, $3 + 0; n++ } END { exit n != 1 || NR != 1 }'
}
have=$(numbers "$version") || { echo "floor.sh: $tag is not a release's version" >&2; exit 1; }
want=$(numbers "$floor") || { echo "floor.sh: the workers' floor file holds \"$floor\", not one release version" >&2; exit 1; }
if ! echo "$have $want" | awk '{ exit !($1 > $4 || ($1 == $4 && ($2 > $5 || ($2 == $5 && $3 >= $6)))) }'; then
  echo "floor.sh: $tag is before the workers' floor, $floor: workers never move to a release before it" >&2
  exit 1
fi
