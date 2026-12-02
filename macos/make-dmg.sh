#!/bin/sh
# Packs build/WatchMyMedia.app into dist/WatchMyMedia-<version>.dmg. The
# app is notarised and stapled first, then the DMG is signed, notarised and
# stapled too, so the download itself passes Gatekeeper. Each of those
# steps is skipped, with a note, when there is no Developer ID or no
# notarisation credentials (see identity.sh and notarize.sh).
set -eu

root=$(cd "$(dirname "$0")/.." && pwd)
. "$root/macos/identity.sh"
version=${VERSION:-$(git -C "$root" describe --tags --always --dirty 2>/dev/null || echo dev)}
app=$root/build/WatchMyMedia.app
out=$root/dist/WatchMyMedia-${version#v}.dmg
IDENTITY=$(codesign_identity)
[ -d "$app" ] || { echo "missing $app (run macos/build-app.sh)" >&2; exit 1; }

"$root/macos/notarize.sh" "$app"

stage=$(mktemp -d)
trap 'rm -rf "$stage"' EXIT
cp -R "$app" "$stage/"
ln -s /Applications "$stage/Applications"
mkdir -p "$root/dist"
rm -f "$out"
# hdiutil sizes an image from -srcfolder itself, and on GitHub's Mac
# runners its guess comes out too small: copying the server binary in
# fails with "No space left on device". v2.6.0's release job got through
# on the fifth try and v2.6.1's failed all five. Size it from what the
# folder holds, with a fifth more and 20 MB for the file system.
size_mb=$(( $(du -sk "$stage" | cut -f1) * 6 / 5 / 1024 + 20 ))
# It also fails now and then for no fault in what it packs ("Resource
# busy"): v2.5.0's release job failed here twice, and -quiet hid why. Try
# a few times, with its own words and the free space on each failure,
# before giving up.
tries=0
until hdiutil create -volname WatchMyMedia -srcfolder "$stage" -size "${size_mb}m" -ov -format UDZO "$out"; do
  tries=$((tries + 1))
  df -h "$stage" "$root/dist" >&2 || true
  if [ "$tries" -ge 5 ]; then
    echo "hdiutil could not make $out (${size_mb} MB) after $tries tries" >&2
    exit 1
  fi
  echo "hdiutil failed (try $tries of 5); trying again in $((tries * 10)) s" >&2
  rm -f "$out"
  sleep $((tries * 10))
done

if [ "$IDENTITY" != "-" ]; then
  codesign --force --sign "$IDENTITY" ${CODESIGN_KEYCHAIN:+--keychain "$CODESIGN_KEYCHAIN"} --timestamp "$out"
  "$root/macos/notarize.sh" "$out"
fi
echo "$out"
