#!/bin/sh
# Installs the version of watchmymedia-worker that the worker's server runs.
# A worker converts only for a server of its own version, so when its
# server runs another, the worker writes that version into update.json in
# its folder, {"version": "3.3.0"}, and watchmymedia-worker-update.path runs
# this, as root. It follows the server down as well as up, betas too, so the
# system's own updates never leave the worker ahead of its server. Only a
# release's version is installed, from WatchMyMedia's repository, and the
# package's update restarts the worker.
#
#   update-worker /var/lib/watchmymedia-worker/update.json
set -eu

package=watchmymedia-worker
file=${1:?usage: update-worker UPDATE_JSON}

# The path unit also sees the file removed, which asks for nothing.
[ -f "$file" ] || exit 0
wanted=$(head -c 4096 "$file" | tr -d '\n' | sed -n 's/.*"version"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p')
# A release's tag, v3.3.0 or v3.3.0-beta.1, which the packages call 3.3.0
# and 3.3.0~beta.1. Nothing else is in the repository, and nothing else is
# handed to apt or dnf: the file is the worker's to write, not root's.
if ! printf '%s\n' "$wanted" | grep -Eqx 'v?[0-9]{1,4}\.[0-9]{1,4}\.[0-9]{1,4}(-(alpha|beta|rc)\.[0-9]{1,4})?'; then
  echo "update-worker: $file names no release's version, so nothing is installed" >&2
  exit 1
fi
version=$(printf '%s\n' "${wanted#v}" | sed 's/-/~/')

if command -v apt-get >/dev/null 2>&1 && command -v dpkg-query >/dev/null 2>&1; then
  # shellcheck disable=SC2016 # ${Version} is dpkg-query's, not the shell's
  installed=$(dpkg-query -W -f='${Version}' "$package" 2>/dev/null) || installed=
  kind=deb
elif command -v dnf >/dev/null 2>&1 && command -v rpm >/dev/null 2>&1; then
  installed=$(rpm -q --qf '%{VERSION}' "$package" 2>/dev/null) || installed=
  kind=rpm
else
  echo "update-worker: this needs apt or dnf" >&2
  exit 1
fi
if [ "$installed" = "$version" ]; then
  echo "The worker is at its server's version, $version."
  exit 0
fi

echo "Installing version $version of the worker, the version its server runs, in place of ${installed:-none}."
case $kind in
  deb)
    # Only WatchMyMedia's list is read again; the others are left as they are.
    apt-get update -q -o Dir::Etc::SourceList=sources.list.d/watchmymedia.sources -o Dir::Etc::SourceParts=- \
      -o APT::Get::List-Cleanup=0 </dev/null
    # The system's own updates may hold apt's lock for a while.
    env DEBIAN_FRONTEND=noninteractive apt-get install -y -q --allow-downgrades -o DPkg::Lock::Timeout=600 \
      -o Dpkg::Options::=--force-confdef -o Dpkg::Options::=--force-confold "$package=$version" </dev/null
    ;;
  rpm)
    # dnf installs the version named, older or newer than the one installed.
    dnf install -y -q --setopt=watchmymedia.metadata_expire=0 "$package-$version" </dev/null
    ;;
esac
