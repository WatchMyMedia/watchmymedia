#!/usr/bin/env bash
# Removes Gradle's caches on main that its newest set no longer uses.
#
#   deploy/ci/drop-replaced-gradle-caches.sh <home key> <folder>...
#
# setup-gradle keeps Gradle's home as one small cache (the home entry) that
# names about ten others: the dependencies, the transforms, the build cache,
# the wrapper and so on, each under a key made from its contents. A run on
# main saves a new home entry and a new cache for each part that changed,
# and nothing removes the ones they replace. On 2026-12-24 three Android
# runs on main left 5 GB of them, half of the 10 GB GitHub keeps for the
# repository, where one set is 1.7 GB.
#
# <home key> is the newest home entry on main and the folders are what it
# restores to. The caches it uses are the keys written in those files,
# wherever they are, so this does not depend on how setup-gradle lays them
# out. Removed are main's older caches of the kinds the home entry names,
# and the older home entries of the same job. Left alone: every cache the
# home entry names, any kind it does not name, and anything saved after it.
#
# It removes nothing when it is unsure: no home entry, a home entry that
# names no cache or none that main has, or a list it could not get. With
# REMOVE unset or not "true" it only says what it would remove, which is
# how a pull request runs it. A cache it cannot remove is reported and left.
#
# Needs GH_TOKEN (actions: write to remove, read otherwise) and
# GITHUB_REPOSITORY, as a job has.
set -euo pipefail

home=${1:-}
[ $# -eq 0 ] || shift
repo=${GITHUB_REPOSITORY:?}
remove=${REMOVE:-}

if [ -z "$home" ] || [ $# -eq 0 ]; then
  echo "::warning::main has no Gradle home cache that could be read: nothing removed"
  exit 0
fi

# A key as setup-gradle writes it: gradle-dependencies-v2-<32 hex digits>.
named=$(LC_ALL=C grep -rahoE 'gradle-[a-z-]+-v[0-9]+-[0-9a-f]{32}' -- "$@" 2>/dev/null | sort -u || true)
if [ -z "$named" ]; then
  echo "::warning::the Gradle home cache $home names no other cache: nothing removed"
  exit 0
fi

if ! caches=$(gh api --paginate -X GET "repos/$repo/actions/caches" -f key=gradle- -f ref=refs/heads/main -f per_page=100 \
    --jq '.actions_caches[] | [.id, .created_at, .size_in_bytes, .key] | @tsv'); then
  echo "::warning::could not list main's caches: nothing removed"
  exit 0
fi

saved=$(awk -F '\t' -v key="$home" '$4 == key { print $2 }' <<< "$caches" | head -n 1)
if [ -z "$saved" ]; then
  echo "::warning::main does not have the Gradle home cache $home: nothing removed"
  exit 0
fi

# What main has of the caches the home entry names, and their kinds: a key
# without the digits it ends with.
used=$(cut -f 4 <<< "$caches" | grep -Fxf <(printf '%s\n' "$named") || true)
if [ -z "$used" ]; then
  echo "::warning::main has none of the caches the Gradle home cache $home names: nothing removed"
  exit 0
fi
kinds=$(sed -E 's/[0-9a-f]{32}$//' <<< "$used" | sort -u)
homes=${home%-*}-

kept=0 removed=0 bytes=0
while IFS=$'\t' read -r id created size name; do
  [ -n "$id" ] || continue
  if [ "$name" = "$home" ] || grep -Fxq -- "$name" <<< "$named"; then
    kept=$((kept + 1))
    continue
  fi
  # Times as GitHub writes them, 2026-12-24T17:44:03.123456Z, sort as text.
  [[ "$created" < "$saved" ]] || continue
  case $name in
    "$homes"*) ;;
    *) grep -Fxq -- "$(sed -E 's/[0-9a-f]{32}$//' <<< "$name")" <<< "$kinds" || continue ;;
  esac
  if [ "$remove" != true ]; then
    echo "would remove $name ($((size / 1048576)) MB)"
  elif gh api -X DELETE "repos/$repo/actions/caches/$id" >/dev/null; then
    echo "removed $name ($((size / 1048576)) MB)"
  else
    echo "::warning::could not remove $name"
    continue
  fi
  removed=$((removed + 1))
  bytes=$((bytes + size))
done <<< "$caches"

if [ "$remove" = true ]; then
  echo "Gradle's caches on main: $kept kept, $removed removed ($((bytes / 1048576)) MB)"
else
  echo "Gradle's caches on main: $kept in use, $removed would be removed ($((bytes / 1048576)) MB)"
fi
