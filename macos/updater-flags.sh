#!/bin/sh
# Prints the go build -ldflags that give the Mac worker's installer
# (server/internal/workers/macupdate) what it trusts a release by: the
# update feed's public key (SPARKLE_PUBLIC_KEY, as the app's SUPublicEDKey),
# the team of the Developer ID identity that signs the app (CODESIGN_TEAM,
# else read from the identity identity.sh picks), and the app's bundle
# identifier. Prints nothing for a build without the key or a Developer ID
# identity: such a build has no installer, and its worker says so.
set -eu
root=$(cd "$(dirname "$0")/.." && pwd)
. "$root/macos/identity.sh"

[ -n "${SPARKLE_PUBLIC_KEY:-}" ] || exit 0
team=${CODESIGN_TEAM:-}
if [ -z "$team" ]; then
  identity=$(codesign_identity)
  [ "$identity" != "-" ] || exit 0
  # The identity is a certificate's name or its hash; the team is the
  # parenthesised ten characters ending its name.
  team=$(security find-identity -v -p codesigning ${CODESIGN_KEYCHAIN:+"$CODESIGN_KEYCHAIN"} 2>/dev/null \
    | grep -F -- "$identity" | sed -n 's/.*"Developer ID Application: .* (\([A-Z0-9]\{10\}\))".*/\1/p' | head -1)
  if [ -z "$team" ]; then
    echo "updater-flags.sh: no team in the signing identity $identity; set CODESIGN_TEAM" >&2
    exit 1
  fi
fi
id=$(/usr/libexec/PlistBuddy -c 'Print :CFBundleIdentifier' "$root/macos/Info.plist")
pkg=watchmymedia/server/internal/workers/macupdate
printf -- '-X %s.publicKey=%s -X %s.team=%s -X %s.identifier=%s\n' "$pkg" "$SPARKLE_PUBLIC_KEY" "$pkg" "$team" "$pkg" "$id"
