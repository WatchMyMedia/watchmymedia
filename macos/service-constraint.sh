#!/bin/sh
# Holds the worker's system service to WatchMyMedia's own helper. launchd
# runs Contents/Helpers/watchmymedia as root for Starts › Before anyone logs
# in, and starts it only if its signature meets the SpawnConstraint in the
# service's plist (enforced from macOS 14, the oldest the app runs on), so a
# helper that another program replaced in the app's folder doesn't run. The
# plist names the team releases are signed by and the helper's signing
# identifier. This checks the helper, as build-app.sh signed it, against
# both, before the bundle is sealed with the plist in it. An ad hoc signature
# has no team, so a local build's plist leaves the team out and names the
# identifier alone: the one way it differs from a release's.
#
#   macos/service-constraint.sh <the bundle's service plist> <the signed helper>
#
# It stops the build when the helper is unsigned, signed under another
# identifier, or signed by a Developer ID of another team (a fork signing
# with its own puts its team in macos/LaunchDaemons first).
set -eu
plist=$1
helper=$2
buddy=/usr/libexec/PlistBuddy
signature=$(codesign -dv "$helper" 2>&1) || { echo "$helper isn't signed: $signature" >&2; exit 1; }
field() { printf '%s\n' "$signature" | sed -n "s/^$1=//p"; }
team=$(field TeamIdentifier)
identifier=$(field Identifier)
want_team=$("$buddy" -c "Print :SpawnConstraint:team-identifier" "$plist")
want_identifier=$("$buddy" -c "Print :SpawnConstraint:signing-identifier" "$plist")
if [ "$identifier" != "$want_identifier" ]; then
  echo "$helper is signed as $identifier, but the service's plist runs only $want_identifier" >&2
  exit 1
fi
case "$team" in
  "$want_team") ;;
  "not set")
    "$buddy" -c "Delete :SpawnConstraint:team-identifier" "$plist" ;;
  *)
    echo "$helper is signed by team ${team:-(none)}, but the service's plist runs only team $want_team's; for builds of your own, put your team in macos/LaunchDaemons" >&2
    exit 1 ;;
esac
