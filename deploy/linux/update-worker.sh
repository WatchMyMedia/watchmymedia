#!/bin/sh
# Installs the version of watchmymedia-worker that the worker's server runs.
# A worker converts only for a server of its own version, so when its
# server runs another, the worker writes that version into update.json in
# its folder, {"version": "3.3.0"}, and watchmymedia-worker-update.path runs
# this, as root. It follows the server down as well as up, so the system's
# own updates never leave the worker ahead of its server. WatchMyMedia's
# repositories hold the last ten releases and no pre-releases: a server on a
# beta has no worker package to match, which this says, and the worker
# waits until its server is on a release. A release the repository hasn't
# got yet, as when the server's image is out before the packages, is tried
# again an hour later, and each hour after, until it installs or the worker
# asks for another. The package's update restarts the worker.
#
#   update-worker /var/lib/watchmymedia-worker/update.json
set -eu

package=watchmymedia-worker
file=${1:?usage: update-worker UPDATE_JSON}
retry=watchmymedia-worker-update-retry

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

# installed_version: the worker package's version, as the package manager
# has it.
# shellcheck disable=SC2016 # ${Version} is dpkg-query's, not the shell's
installed_version() {
  case $kind in
    deb) dpkg-query -W -f='${Version}' "$package" 2>/dev/null ;;
    rpm) rpm -q --qf '%{VERSION}' "$package" 2>/dev/null ;;
  esac
}

# again: has the update unit run again in an hour, by a timer systemd
# forgets once it has fired, unless one is waiting already. One that fired
# a moment ago may not be gone yet, so this tries a few times.
again() {
  command -v systemd-run >/dev/null 2>&1 || return 0
  for _ in 1 2 3 4 5; do
    systemctl is-active --quiet "$retry.timer" 2>/dev/null && return 0
    systemd-run --quiet --unit="$retry" --on-active=1h --timer-property=RemainAfterElapse=no \
      --description="Try the WatchMyMedia worker's update again" \
      systemctl --no-block start watchmymedia-worker-update.service 2>/dev/null && return 0
    sleep 1
  done
  echo "update-worker: no later try could be set up; it runs again when the worker next asks." >&2
}

if command -v apt-get >/dev/null 2>&1 && command -v dpkg-query >/dev/null 2>&1; then
  kind=deb
elif command -v dnf >/dev/null 2>&1 && command -v rpm >/dev/null 2>&1; then
  kind=rpm
else
  echo "update-worker: this needs apt or dnf" >&2
  exit 1
fi
installed=$(installed_version) || installed=
if [ "$installed" = "$version" ]; then
  echo "The worker is at its server's version, $version."
  exit 0
fi
case $version in
  *~*)
    echo "The worker's server is on $wanted, a pre-release, which isn't out for Linux: WatchMyMedia's"
    echo "repositories hold releases alone. The worker waits, and updates itself once its server is"
    echo "on a release."
    exit 0
    ;;
esac

echo "Installing version $version of the worker, the version its server runs, in place of ${installed:-none}."
status=0
case $kind in
  deb)
    # Only WatchMyMedia's list is read again; the others are left as they
    # are. The system's own updates may hold apt's lock for a while. A
    # version named overrides the package's pin, which keeps the system's
    # own upgrades off it.
    apt-get update -q -o Dir::Etc::SourceList=sources.list.d/watchmymedia.sources -o Dir::Etc::SourceParts=- \
      -o APT::Get::List-Cleanup=0 </dev/null || status=$?
    [ "$status" != 0 ] || env DEBIAN_FRONTEND=noninteractive apt-get install -y -q --allow-downgrades \
      -o DPkg::Lock::Timeout=600 -o Dpkg::Options::=--force-confdef -o Dpkg::Options::=--force-confold \
      "$package=$version" </dev/null || status=$?
    ;;
  rpm)
    # Down, dnf downgrade; up, dnf install. dnf4 and dnf5 each install an
    # older version named exactly too, but a downgrade says what it does,
    # and one toward a newer version succeeds and does nothing, so the
    # direction is rpm's own comparison, which knows 3.3.0~rc.1 comes
    # before 3.3.0.
    order=$(rpm --eval "%{lua: print(rpm.vercmp('$version', '$installed'))}" 2>/dev/null) || order=
    if [ "$order" = -1 ]; then verb=downgrade; else verb=install; fi
    # The package's override hides the repository's versions of the worker
    # from dnf's own upgrades; this command alone sees them.
    dnf "$verb" -y -q --setopt=watchmymedia.metadata_expire=0 --setopt=watchmymedia.excludepkgs= \
      "$package-$version" </dev/null || status=$?
    ;;
esac

# The package manager has to leave the version asked for. A release older
# than the repository's last ten, or one not in it yet, leaves the worker
# where it was; so would a command that does nothing and succeeds.
now=$(installed_version) || now=
if [ "$status" != 0 ] || [ "$now" != "$version" ]; then
  echo "update-worker: version $version could not be installed, so the worker stays at ${now:-no version}." >&2
  echo "WatchMyMedia's repositories hold the last ten releases. This is tried again in an hour." >&2
  again
  exit 1
fi
echo "The worker is at its server's version, $version."
