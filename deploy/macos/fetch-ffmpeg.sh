#!/bin/sh
# Downloads the pinned jellyfin-ffmpeg portable build and unpacks ffmpeg and
# ffprobe into build/ffmpeg/<os>-<arch>/. The macOS build is static, with
# VideoToolbox, AudioToolbox, libass, zimg, dav1d, x264 and x265, so the
# server's tone mapping, subtitle burn-in and GPU paths all work without
# Homebrew. The portable Linux build is what CI's race-detector job tests
# with. The Windows build (ffmpeg.exe, ffprobe.exe) adds NVENC/CUDA, QSV,
# AMF, D3D11VA and OpenCL for the GPU pipelines in server/internal/playback.
# The download is kept in build/ffmpeg/cache so repeated runs (and CI, which
# caches that directory) do not fetch it again.
#
# Checksums are pinned here: bump VERSION and every sum together, taking the
# sums from a download you have checked (shasum -a 256 <file>) or from the
# digests GitHub lists for the release's assets.
#
#   deploy/macos/fetch-ffmpeg.sh arm64|amd64|linux-amd64|linux-arm64|windows-amd64|windows-arm64 [outdir]
set -eu

VERSION=8.1.3-2
SHA256_ARM64=d898cc819e7c4e9219d6410ddbdaada0838f14bec6ff89e283639915394cb43f
SHA256_AMD64=d394180f1155f84857544a48a99869f5741ccc50c5a1f73d2797429a2b326448
SHA256_LINUX64=1df84d04c4322902dba81c290508cdf3d89524d210b9fe03154bea6c4e3bfbb6
SHA256_LINUXARM64=6522585818059cc886363fb1dee86ac9b8579fec3b914337fb92974ef9eb9884
SHA256_WIN64=b65dd5011a80b5abec08bd559489cf188217238c8e38b5bf553504c974f5694d
SHA256_WINARM64=e1e0373cb989440590ce2d124f40988e3165ed338971ae14a97476cd61284785

target=${1:-}
case "$target" in
  arm64) dir=darwin-arm64; file=portable_macarm64-gpl.tar.xz; sum=$SHA256_ARM64 ;;
  amd64) dir=darwin-amd64; file=portable_mac64-gpl.tar.xz; sum=$SHA256_AMD64 ;;
  linux-amd64) dir=linux-amd64; file=portable_linux64-gpl.tar.xz; sum=$SHA256_LINUX64 ;;
  linux-arm64) dir=linux-arm64; file=portable_linuxarm64-gpl.tar.xz; sum=$SHA256_LINUXARM64 ;;
  windows-amd64) dir=windows-amd64; file=portable_win64-clang-gpl.zip; sum=$SHA256_WIN64 ;;
  windows-arm64) dir=windows-arm64; file=portable_winarm64-clang-gpl.zip; sum=$SHA256_WINARM64 ;;
  *) echo "usage: $0 arm64|amd64|linux-amd64|linux-arm64|windows-amd64|windows-arm64 [outdir]" >&2; exit 2 ;;
esac

root=$(cd "$(dirname "$0")/../.." && pwd)
out=${2:-$root/build/ffmpeg/$dir}
cache=${FFMPEG_CACHE:-$root/build/ffmpeg/cache}
file=jellyfin-ffmpeg_${VERSION}_$file
url=https://github.com/jellyfin/jellyfin-ffmpeg/releases/download/v${VERSION}/$file

checksum() {
  if command -v sha256sum >/dev/null 2>&1; then sha256sum "$1"; else shasum -a 256 "$1"; fi | cut -d' ' -f1
}

mkdir -p "$cache" "$out"
if [ ! -f "$cache/$file" ] || [ "$(checksum "$cache/$file")" != "$sum" ]; then
  echo "fetching $url"
  curl -fsSL --retry 3 -o "$cache/$file.part" "$url"
  mv "$cache/$file.part" "$cache/$file"
fi
got=$(checksum "$cache/$file")
if [ "$got" != "$sum" ]; then
  echo "$file: checksum $got, expected $sum" >&2
  rm -f "$cache/$file"
  exit 1
fi

# unzip_to archive dir member...: with unzip, or on Windows without it with
# Windows' own tar, which is bsdtar and reads zip archives. Git for Windows
# 2.56.1.windows.2, on GitHub's Windows images from 2026-12-07, has no unzip,
# and the tar it does have is GNU tar, which can't.
unzip_to() {
  a=$1 d=$2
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

# Each archive holds just the two binaries at its root.
case "$file" in
  *.zip) unzip_to "$cache/$file" "$out" ffmpeg.exe ffprobe.exe ;;
  *) tar -xJf "$cache/$file" -C "$out" ffmpeg ffprobe ;;
esac
printf 'jellyfin-ffmpeg %s (%s)\n' "$VERSION" "$dir" > "$out/VERSION"
echo "ffmpeg $VERSION for $dir -> $out"
