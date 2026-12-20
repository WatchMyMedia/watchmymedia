#!/bin/sh
# Writes the apt and dnf repositories' lists for one release's packages, with
# the distributions' own tools: apt-ftparchive (Debian's and Ubuntu's
# apt-utils) and createrepo_c. The lists are for that release alone and are
# not signed: the maintainers sign `Release` and `repomd.xml` when they
# publish, with a key this repository never holds.
#
#   deploy/linux/repository.sh PACKAGES OUT
#   PACKAGES  the folder with one release's eight packages: the server's
#             (watchmymedia) and the worker's (watchmymedia-worker), each a
#             .deb and an .rpm for amd64 and arm64
#   OUT       gets the lists, laid out as downloads.watchmy.media serves them,
#             and the apt repository's entry the packages carry:
#
#     watchmymedia.sources
#     apt/dists/stable/Release
#     apt/dists/stable/main/binary-{amd64,arm64}/Packages, Packages.gz
#     apt/dists/stable/main/binary-{amd64,arm64}/by-hash/SHA256/<hash>
#     rpm/{x86_64,aarch64}/repodata/repomd.xml, <hash>-primary.xml.gz, ...
#
# The packages themselves are not copied: the lists name them at
# apt/pool/<file> and rpm/<arch>/<file>, where they are published. Each
# list names both packages of its architecture.
#
# The entry is the one inside the packages, byte for byte, which
# downloads.watchmy.media hosts for the newest release it holds. dpkg asks
# what to do with a config file that differs from the one a package
# brings, and an install with no terminal to answer fails; so the hosted
# entry is taken from the release's own packages, never kept apart from
# them. Every .deb of the release carries the same one, or nothing is
# written.
#
# apt fetches the lists by hash, so a list always matches the signed file
# that named it. Only SHA-256 is written: apt asks for by-hash/<its strongest
# hash>/, and one hash keeps that to the one folder there is.
set -eu

packages=${1:?usage: repository.sh PACKAGES OUT}
out=${2:?usage: repository.sh PACKAGES OUT}
for tool in apt-ftparchive createrepo_c dpkg-deb gzip sha256sum tar; do
  command -v "$tool" >/dev/null 2>&1 || { echo "repository.sh: $tool is missing (apt-utils and createrepo-c have the two list tools)" >&2; exit 2; }
done
packages=$(cd "$packages" && pwd)
mkdir -p "$out"
out=$(cd "$out" && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

# Both packages. A version starts with a digit, so watchmymedia-[0-9]* is the
# server's .rpm and never the worker's.
names="watchmymedia watchmymedia-worker"

# one PATTERN: the one file in PACKAGES that matches, or an error.
one() {
  # shellcheck disable=SC2086 # PATTERN is a glob
  set -- "$packages"/$1
  if [ $# -ne 1 ] || [ ! -f "$1" ]; then
    echo "repository.sh: expected one $(basename "$1") in $packages" >&2
    exit 1
  fi
  echo "$1"
}

# apt. apt-ftparchive names each package by its path from the folder it runs
# in, so it runs where apt/ will be served from, with the packages in pool/.
mkdir -p "$work/apt/pool"
for arch in amd64 arm64; do
  for name in $names; do
    cp "$(one "${name}_*_$arch.deb")" "$work/apt/pool/"
  done
done
# The packages' apt entry, from each .deb: the same in all four.
for deb in "$work"/apt/pool/*.deb; do
  if ! dpkg-deb --fsys-tarfile "$deb" > "$work/data.tar" \
    || ! tar -xOf "$work/data.tar" ./etc/apt/sources.list.d/watchmymedia.sources > "$work/entry" 2>/dev/null; then
    echo "repository.sh: $(basename "$deb") carries no apt entry: build it with the repository's key" >&2
    exit 1
  fi
  rm -f "$work/data.tar"
  if [ -e "$work/watchmymedia.sources" ]; then
    cmp -s "$work/entry" "$work/watchmymedia.sources" \
      || { echo "repository.sh: $(basename "$deb") carries another apt entry than the release's other packages" >&2; exit 1; }
  else
    mv "$work/entry" "$work/watchmymedia.sources"
  fi
done
# What downloads.watchmy.media hosts: its own address, and the key that
# signs the lists named by fingerprint.
if ! grep -qx 'URIs: https://downloads.watchmy.media/apt' "$work/watchmymedia.sources" \
  || ! grep -Eqx 'Signed-By: /usr/share/keyrings/watchmymedia-archive-keyring\.gpg( [0-9A-F]{40})+' \
    "$work/watchmymedia.sources"; then
  echo "repository.sh: the packages' apt entry doesn't name downloads.watchmy.media and its key" >&2
  exit 1
fi
(
  cd "$work/apt"
  for arch in amd64 arm64; do
    dir=dists/stable/main/binary-$arch
    mkdir -p "$dir/by-hash/SHA256"
    apt-ftparchive --arch "$arch" --no-md5 --no-sha1 --no-sha512 packages pool > "$dir/Packages"
    for name in $names; do
      grep -qx "Package: $name" "$dir/Packages" || { echo "repository.sh: apt-ftparchive did not list $name for $arch" >&2; exit 1; }
    done
    # -n leaves the time out, so the same list always packs to the same file.
    gzip -9n -c "$dir/Packages" > "$dir/Packages.gz"
    for list in Packages Packages.gz; do
      cp "$dir/$list" "$dir/by-hash/SHA256/$(sha256sum "$dir/$list" | cut -d' ' -f1)"
    done
  done
  # Written outside dists/stable, so the file does not list itself.
  apt-ftparchive --no-md5 --no-sha1 --no-sha512 \
    -o APT::FTPArchive::Release::Origin=WatchMyMedia \
    -o APT::FTPArchive::Release::Label=WatchMyMedia \
    -o APT::FTPArchive::Release::Suite=stable \
    -o APT::FTPArchive::Release::Codename=stable \
    -o APT::FTPArchive::Release::Architectures='amd64 arm64' \
    -o APT::FTPArchive::Release::Components=main \
    -o APT::FTPArchive::Release::Description='The WatchMyMedia server for Debian and Ubuntu' \
    -o APT::FTPArchive::Release::Acquire-By-Hash=yes \
    release dists/stable > "$work/Release"
  mv "$work/Release" dists/stable/Release
)
mkdir -p "$out/apt"
rm -rf "$out/apt/dists"
cp -R "$work/apt/dists" "$out/apt/dists"
cp "$work/watchmymedia.sources" "$out/watchmymedia.sources"
chmod 0644 "$out/watchmymedia.sources"

# dnf. One repository for each architecture, which is what $basearch in the
# repository entry picks. gzip, which every dnf reads, so each list's name
# ends .xml.gz whatever createrepo_c's default becomes. The hash in front of
# it is createrepo_c's own, so a dnf that read one repomd.xml fetches the
# lists it names, never newer ones published under the same name.
for arch in x86_64 aarch64; do
  mkdir -p "$work/rpm/$arch"
  for name in $names; do
    cp "$(one "$name-[0-9]*.$arch.rpm")" "$work/rpm/$arch/"
  done
  createrepo_c --quiet --checksum sha256 --general-compress-type gz --unique-md-filenames --no-database \
    "$work/rpm/$arch"
  mkdir -p "$out/rpm/$arch"
  rm -rf "$out/rpm/$arch/repodata"
  cp -R "$work/rpm/$arch/repodata" "$out/rpm/$arch/repodata"
done
