#!/usr/bin/env bash
# Official WinSparkle package, pinned like the FFmpeg downloads.
set -euo pipefail
root=$(cd "$(dirname "$0")/../.." && pwd)
out=${1:-$root/build/winsparkle}
version=0.9.4
sha=6037df37fc263bd1650a1c4949681a9d40ffe991d01f35892a406cb5d103c976
checksum() {
 if command -v sha256sum >/dev/null 2>&1; then sha256sum "$1"; else shasum -a 256 "$1"; fi | cut -d' ' -f1
}
mkdir -p "$out"
archive=$out/package.zip
if [[ ! -f $archive ]] || [[ $(checksum "$archive") != "$sha" ]]; then
 curl -fsSL "https://github.com/vslavik/winsparkle/releases/download/v$version/WinSparkle-$version.zip" -o "$archive.tmp"
 [[ $(checksum "$archive.tmp") == "$sha" ]] || { echo "WinSparkle checksum mismatch" >&2; exit 1; }
 mv "$archive.tmp" "$archive"
fi
# With unzip, or on Windows without it with Windows' own tar, which is
# bsdtar and reads zip archives. Git for Windows 2.56.1.windows.2, on
# GitHub's Windows images from 2026-12-07, has no unzip, and the tar it does
# have is GNU tar, which can't.
unzip_to() { # archive dir member...
 local a=$1 d=$2
 shift 2
 if command -v unzip >/dev/null 2>&1; then
  unzip -o -q "$a" "$@" -d "$d"
 elif command -v cygpath >/dev/null 2>&1; then
  "$(cygpath -u "${SYSTEMROOT:-C:\\Windows}")/System32/tar.exe" -xf "$a" -C "$d" "$@"
 else
  echo "$0: unzip is needed to unpack $a" >&2
  return 1
 fi
}
pkg=WinSparkle-$version
rm -rf "$out/$pkg"
unzip_to "$archive" "$out" "$pkg/x64/Release/WinSparkle.dll" "$pkg/COPYING" "$pkg/COPYING.expat"
cp "$out/$pkg/x64/Release/WinSparkle.dll" "$out/WinSparkle.dll"
cat "$out/$pkg/COPYING" "$out/$pkg/COPYING.expat" > "$out/WINSPARKLE-LICENSE.txt"
rm -rf "${out:?}/$pkg"
printf '%s\n' "$version" > "$out/WINSPARKLE-VERSION"
