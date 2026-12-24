#!/bin/sh
# Downloads the pinned nfpm, which builds the .deb and the .rpm, into
# build/nfpm/ and prints the path of the binary. nfpm is one static Go
# program, so the Linux packages build on a Mac as well as on Linux.
#
# Checksums are pinned here: bump VERSION and every sum together, from the
# digests GitHub lists for the release's assets or a download you checked.
#
#   deploy/linux/fetch-nfpm.sh [outdir]
set -eu

VERSION=2.49.2
SHA256_DARWIN_ARM64=fefbb37d38ab236eb467d01ae231354e87bdeca49556fab0a3799d75de1900c5
SHA256_DARWIN_X86_64=9d1da4552d61985a234904fb09323b0df334392e439f5957e3bff85408e71d1e
SHA256_LINUX_ARM64=c8fbda66464c76d0dff238ac6edbca5d818c14b333a10611f7dd9a492b7cefde
SHA256_LINUX_X86_64=494554fc9105c0bcea5c5e8e6cb9b4ac155ff5b22f27501c9e9e8d8803ca1c15

case "$(uname -s)-$(uname -m)" in
  Darwin-arm64) platform=Darwin_arm64; sum=$SHA256_DARWIN_ARM64 ;;
  Darwin-x86_64) platform=Darwin_x86_64; sum=$SHA256_DARWIN_X86_64 ;;
  Linux-aarch64 | Linux-arm64) platform=Linux_arm64; sum=$SHA256_LINUX_ARM64 ;;
  Linux-x86_64) platform=Linux_x86_64; sum=$SHA256_LINUX_X86_64 ;;
  *) echo "no pinned nfpm for $(uname -s)-$(uname -m)" >&2; exit 1 ;;
esac

root=$(cd "$(dirname "$0")/../.." && pwd)
out=${1:-$root/build/nfpm}
file=nfpm_${VERSION}_$platform.tar.gz
url=https://github.com/goreleaser/nfpm/releases/download/v$VERSION/$file

checksum() {
  if command -v sha256sum >/dev/null 2>&1; then sha256sum "$1"; else shasum -a 256 "$1"; fi | cut -d' ' -f1
}

mkdir -p "$out"
if [ ! -f "$out/$file" ] || [ "$(checksum "$out/$file")" != "$sum" ]; then
  echo "fetching $url" >&2
  curl -fsSL --retry 3 -o "$out/$file.part" "$url"
  mv "$out/$file.part" "$out/$file"
fi
got=$(checksum "$out/$file")
if [ "$got" != "$sum" ]; then
  echo "$file: checksum $got, expected $sum" >&2
  rm -f "$out/$file"
  exit 1
fi
tar -xzf "$out/$file" -C "$out" nfpm
echo "$out/nfpm"
