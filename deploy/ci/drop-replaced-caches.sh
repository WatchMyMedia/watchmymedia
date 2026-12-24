#!/usr/bin/env bash
# Removes the caches on main that the one just saved replaces.
#
#   deploy/ci/drop-replaced-caches.sh <key> <prefix>
#
# Each push to main saves a job's cache under a new key, and GitHub keeps
# 10 GB for the whole repository: past that it removes whatever was read
# longest ago, which was the Swift packages and the API generator's build,
# not the cache the new one replaces (on 2026-12-24 one set of main's caches
# filled the 10 GB, and 16 of 24 Apple jobs found no packages). So the job
# that saved <key> removes main's older caches whose key starts with
# <prefix>, and the total stays near one set.
#
# It removes nothing unless <key> is there, so a save that failed leaves the
# cache before it, and nothing saved after <key>, so running an old commit's
# run again leaves the newer caches. A cache it cannot remove is reported
# and left: the job has done its work by then.
#
# Needs GH_TOKEN with actions: write and GITHUB_REPOSITORY, as a job has.
set -euo pipefail

key=${1:?the key just saved}
prefix=${2:?the prefix its older caches share}
repo=${GITHUB_REPOSITORY:?}

case $key in
  "$prefix"*) ;;
  *) echo "::warning::$key does not start with $prefix: nothing removed"; exit 0 ;;
esac

if ! caches=$(gh api -X GET "repos/$repo/actions/caches" -f key="$prefix" -f ref=refs/heads/main -f per_page=100 \
    --jq '.actions_caches[] | [.id, .created_at, .key] | @tsv'); then
  echo "::warning::could not list main's caches: nothing removed"
  exit 0
fi

saved=$(printf '%s\n' "$caches" | awk -F '\t' -v key="$key" '$3 == key { print $2; exit }')
if [ -z "$saved" ]; then
  echo "$key was not saved: nothing removed"
  exit 0
fi

printf '%s\n' "$caches" | while IFS=$'\t' read -r id created name; do
  [ -n "$id" ] || continue
  [ "$name" != "$key" ] || continue
  case $name in "$prefix"*) ;; *) continue ;; esac
  # Times as GitHub writes them, 2026-12-24T17:44:03.123456Z, sort as text.
  [[ "$created" < "$saved" ]] || continue
  if gh api -X DELETE "repos/$repo/actions/caches/$id" >/dev/null; then
    echo "removed $name"
  else
    echo "::warning::could not remove $name"
  fi
done
