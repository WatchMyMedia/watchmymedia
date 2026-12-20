#!/bin/sh
# Installs the version of watchmymedia-worker that the worker's server runs.
# A worker converts only for a server of its own version, so when its
# server runs another, the worker writes that version into update.json in
# its folder, {"version": "3.3.0"}, and watchmymedia-worker-update.path runs
# this, as root. It follows the server down as well as up. WatchMyMedia's
# repositories hold the last ten releases and no pre-releases: a server on
# a beta has no worker package to match, which this says, and the worker
# waits until its server is on a release. A release the repository hasn't
# got yet, as when the server's image is out before the packages, is tried
# again after five minutes, then half as often each time, down to every six
# hours, until it installs or the worker asks for another. The package's
# update restarts the worker.
#
# The worker's account writes update.json, and so could anything that
# account runs, its ffmpeg included. So nothing in the file but a release's
# version is read, and root keeps limits of its own on what it installs:
# never a version before the oldest any version of this script has
# allowed here, and never two versions within fifteen minutes.
#
#   update-worker /var/lib/watchmymedia-worker/update.json
set -eu

package=watchmymedia-worker
file=${1:?usage: update-worker UPDATE_JSON}
retry=watchmymedia-worker-update-retry
# The oldest version this installs: the first release whose workers join by
# approval, which the worker program's own floor names too. A release that
# must not be gone back from, such as one that fixes what runs as root
# here, raises it.
floor=3.3.0
# What root keeps for itself, out of the worker's reach, in the update
# service's StateDirectory: the highest floor any version of this script
# had here (floor), when it last moved the worker (moved, in seconds since
# 1970), and how many tries in a row failed, and at which version (failed).
state=${WMM_UPDATE_STATE:-/var/lib/watchmymedia-worker-update}
# The least time between two moves, in seconds.
spacing=900
# WatchMyMedia's repository entries, which the packages carry.
apt_entry=${WMM_APT_ENTRY:-/etc/apt/sources.list.d/watchmymedia.sources}
dnf_entry=${WMM_DNF_ENTRY:-/etc/yum.repos.d/watchmymedia.repo}

say() { printf '%s\n' "$*"; }
warn() { printf 'update-worker: %s\n' "$*" >&2; }

# read_wanted: the version update.json names, or nothing. The worker's
# account could put a link or a pipe in its place at any moment, between a
# check and a read too, so the file is opened once, refusing a link and
# without waiting on a pipe, and read once: 4096 bytes at most.
read_wanted() {
  dd if="$file" iflag=nofollow,nonblock bs=4096 count=1 status=none 2>/dev/null | tr -d '\n' \
    | sed -n 's/.*"version"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' || true
}

# release VERSION: VERSION is a release's tag, v3.3.0 or v3.3.0-beta.1, or
# the same without the v, as the worker writes it now, and nothing else:
# one line (grep matches each line alone), at most four digits a number and
# none with a leading zero, as the server's own check has it. 03.2.9 is no
# release's: its numbers would pass a floor of 3.3.0 that the text never
# meets, and no repository has a 90.0.02 to install.
release() {
  case $1 in
    '' | *[!0123456789abcdefghijklmnopqrstuvwxyz.-]*) return 1 ;;
  esac
  say "$1" | grep -Eqx 'v?(0|[1-9][0-9]{0,3})\.(0|[1-9][0-9]{0,3})\.(0|[1-9][0-9]{0,3})(-(alpha|beta|rc)\.(0|[1-9][0-9]{0,3}))?'
}

# numbers VERSION: the major, minor and patch numbers of a release's
# version or a package's (3.3.0, 3.3.0~rc.1, 3.2.3+27.g9430ce5), as three
# words; 0 0 0 for anything else.
numbers() {
  set -- "${1#v}"
  set -- "${1%%[~+-]*}"
  case $1 in
    *[!0123456789.]* | .* | *. | *..*) say 0 0 0; return ;;
  esac
  old=$IFS
  IFS=.
  # shellcheck disable=SC2086 # split at the dots
  set -- $1
  IFS=$old
  if [ $# = 3 ]; then say "$1 $2 $3"; else say 0 0 0; fi
}

# before A B: A's numbers come before B's. sh compares them as numbers:
# nothing from update.json is ever read as code.
before() {
  # shellcheck disable=SC2046 # six numbers, as six words
  set -- $(numbers "$1") $(numbers "$2")
  [ "$1" != "$4" ] && { [ "$1" -lt "$4" ]; return; }
  [ "$2" != "$5" ] && { [ "$2" -lt "$5" ]; return; }
  [ "$3" -lt "$6" ]
}

# after A B: A, a package's version, sorts after B, a release's, as dpkg
# and rpm sort them: higher numbers, or the same numbers and more after
# them that isn't a pre-release's ~ (3.3.0+27.g9430ce5, built after 3.3.0).
after() {
  before "$2" "$1" && return 0
  before "$1" "$2" && return 1
  case $1 in
    "$2" | *~*) return 1 ;;
    *[+-]*) return 0 ;;
  esac
  return 1
}

# installed_version: the worker package's version, once it is installed
# and configured: one dpkg left unpacked is not done.
# shellcheck disable=SC2016 # ${Status} and ${Version} are dpkg-query's
installed_version() {
  case $kind in
    deb) dpkg-query -W -f='${Status} ${Version}\n' "$package" 2>/dev/null | sed -n 's/^[a-z]* ok installed //p' ;;
    rpm) rpm -q --qf '%{VERSION}' "$package" 2>/dev/null ;;
  esac
}

# keep NAME TEXT: writes TEXT to the state file NAME, whole or not at all.
# follow runs where set -e doesn't stop at a failed command, so a write
# that fails, as on a full disk, must not go on to the move: an empty
# failed would start the tries' spacing over, and an empty floor or moved
# would lift their limits.
keep() {
  if mkdir -p "$state" && printf '%s\n' "$2" > "$state/$1.new" && mv -f "$state/$1.new" "$state/$1"; then
    return 0
  fi
  rm -f "$state/$1.new"
  return 1
}
kept() { head -n 1 "$state/$1" 2>/dev/null || true; }

# again SECONDS: has the update unit run again in SECONDS, by a timer
# systemd forgets once it has fired, in place of any try waiting already.
# One that fired a moment ago may not be gone yet, so this tries a few
# times.
again() {
  command -v systemd-run >/dev/null 2>&1 || return 0
  systemctl stop "$retry.timer" >/dev/null 2>&1 || true
  for _ in 1 2 3 4 5; do
    systemd-run --quiet --collect --unit="$retry" --on-active="${1}s" --timer-property=RemainAfterElapse=no \
      --description="Try the WatchMyMedia worker's update again" \
      systemctl --no-block start watchmymedia-worker-update.service 2>/dev/null && return 0
    sleep 1
  done
  warn "no later try could be set up; it runs again when the worker next asks."
}

# minutes SECONDS: SECONDS in words.
minutes() {
  if [ "$1" -ge 7200 ]; then
    say "$(($1 / 3600)) hours"
  elif [ "$1" -ge 3600 ]; then
    say "an hour"
  else
    say "$((($1 + 59) / 60)) minutes"
  fi
}

# failed: counts a failed try at $version and sets up the next: after 5
# minutes, then twice as long each time, up to 6 hours.
failed() {
  # shellcheck disable=SC2046 # the count and the version, as two words
  set -- $(kept failed)
  if [ "${2:-}" = "$version" ] && [ "${1:-0}" -ge 1 ] 2>/dev/null; then count=$(($1 + 1)); else count=1; fi
  # A count that can't be written, as on a full disk, leaves the one
  # before; the later try is set up all the same, even from the trap,
  # where set -e would otherwise stop here.
  keep failed "$count $version" || true
  wait=300
  while [ "$count" -gt 1 ] && [ "$wait" -lt 21600 ]; do
    wait=$((wait * 2))
    count=$((count - 1))
  done
  [ "$wait" -le 21600 ] || wait=21600
  warn "This is tried again in $(minutes "$wait")."
  again "$wait"
}

# follow WANTED: moves the worker to WANTED, a release's version, or says
# why not: 0 when there is nothing more to do, 1 when it failed.
follow() {
  wanted=$1
  # The path unit also sees the file removed, which asks for nothing.
  [ -e "$file" ] || return 0
  if ! release "$wanted"; then
    warn "$file names no release's version, so nothing is installed"
    return 1
  fi
  version=$(say "${wanted#v}" | sed 's/-/~/')

  installed=$(installed_version) || installed=
  if [ "$installed" = "$version" ]; then
    say "The worker is at its server's version, $version."
    rm -f "$state/failed"
    return 0
  fi

  # The highest floor any version of this has had here stays: going back
  # to an older release, with a lower floor of its own, doesn't lower it.
  lowest=$(kept floor)
  if ! release "$lowest" || before "$lowest" "$floor"; then
    lowest=$floor
  fi
  [ "$(kept floor)" = "$lowest" ] || keep floor "$lowest"
  if before "$version" "$lowest"; then
    warn "the worker's server is on $wanted, older than any version this machine's worker moves to ($lowest and later), so nothing is installed. Update the server."
    return 1
  fi

  case $version in
    *~*)
      say "The worker's server is on $wanted, a pre-release, which isn't out for Linux: WatchMyMedia's"
      say "repositories hold releases alone. The worker waits, and updates itself once its server is"
      say "on a release."
      return 0
      ;;
  esac

  # Two moves at least fifteen minutes apart.
  now=$(date +%s)
  last=$(kept moved)
  case $last in '' | *[!0123456789]*) last=0 ;; esac
  if [ "$last" -le "$now" ] && [ "$((now - last))" -lt "$spacing" ]; then
    wait=$((spacing - (now - last)))
    say "The worker moved to another version a moment ago: version $version is installed in $(minutes "$wait")."
    again "$wait"
    return 0
  fi

  # The repository's entry has to be there, and on: someone may have
  # turned it off, and a package's removal may have set it aside.
  case $kind in
    deb) entry=$apt_entry off='Enabled: no' ;;
    rpm) entry=$dnf_entry off='enabled=0' ;;
  esac
  if [ ! -f "$entry" ]; then
    warn "WatchMyMedia's repository entry, $entry, is missing, so version $version can't be installed."
    warn "Running the command from the server's Add a worker again puts it back."
    if [ "$kind" = deb ]; then
      warn "Not where another entry in /etc/apt names the repository: the worker's updates read $entry alone."
    fi
    failed
    return 1
  fi
  if grep -Eiq '^[[:space:]]*enabled[[:space:]]*[:=][[:space:]]*(0|no|false|off)[[:space:]]*$' "$entry"; then
    warn "WatchMyMedia's repository is turned off in $entry ($off), so version $version can't be installed."
    warn "Remove that line to let the worker follow its server."
    failed
    return 1
  fi
  # dnf5 also turns a repository off in files of its own, as dnf
  # config-manager setopt watchmymedia.enabled=0 does, which the entry
  # doesn't show, and --repo below would turn it on for the update's own
  # command: dnf says whether it is on. A dnf that can't say goes on, and
  # the install says what is wrong. Only the repository's id is read, which
  # is the same in any language.
  if [ "$kind" = rpm ] && listed=$(dnf repo list --enabled -q watchmymedia </dev/null 2>/dev/null) \
    && ! say "$listed" | grep -q '^watchmymedia[[:space:]]'; then
    warn "WatchMyMedia's repository is turned off for dnf, so version $version can't be installed."
    warn "To let the worker follow its server: sudo dnf config-manager setopt watchmymedia.enabled=1"
    failed
    return 1
  fi

  say "Installing version $version of the worker, the version its server runs, in place of ${installed:-none}."
  status=0
  case $kind in
    deb)
      # An install dpkg didn't finish stops apt until it is finished.
      if [ -n "$(dpkg --audit 2>/dev/null)" ]; then
        say "dpkg was interrupted: finishing what it was doing first."
        env DEBIAN_FRONTEND=noninteractive dpkg --configure -a --force-confdef --force-confold </dev/null || status=$?
      fi
      # Only WatchMyMedia's list is read again; the others are left as they
      # are. The system's own updates may hold apt's locks for a while. A
      # version named overrides the package's pin, which keeps the system's
      # own upgrades off it. Nothing is removed to make way.
      [ "$status" != 0 ] || apt-get update -q -o Dir::Etc::SourceList=sources.list.d/watchmymedia.sources \
        -o Dir::Etc::SourceParts=- -o APT::Get::List-Cleanup=0 -o DPkg::Lock::Timeout=600 </dev/null || status=$?
      [ "$status" != 0 ] || env DEBIAN_FRONTEND=noninteractive apt-get install -y -q --allow-downgrades --no-remove \
        -o DPkg::Lock::Timeout=600 -o Dpkg::Options::=--force-confdef -o Dpkg::Options::=--force-confold \
        "$package=$version" </dev/null || status=$?
      ;;
    rpm)
      # Down, dnf downgrade; up, dnf install. dnf4 and dnf5 each install an
      # older version named exactly too, but a downgrade says what it does,
      # and one toward a newer version succeeds and does nothing.
      if after "$installed" "$version"; then verb=downgrade; else verb=install; fi
      # The package's override hides the repository's versions of the worker
      # from dnf's own upgrades; this command alone sees them. dnf speaks the
      # system's language, which systemd gives the unit, and what it says is
      # read below: in English (LC_ALL=C).
      said=$(env LC_ALL=C dnf "$verb" -y -q --repo=watchmymedia --setopt=watchmymedia.metadata_expire=0 \
        --setopt=watchmymedia.excludepkgs= "$package-$version" </dev/null 2>&1) || status=$?
      [ -z "$said" ] || say "$said"
      # --repo leaves out Fedora's own repositories, which a version needing
      # something the machine lacks would take it from: then once more,
      # reading them all.
      if [ "$status" != 0 ] && say "$said" | grep -q 'nothing provides'; then
        say "Version $version needs more than WatchMyMedia's repository has: trying again with the system's own."
        status=0
        dnf "$verb" -y -q --setopt=watchmymedia.metadata_expire=0 \
          --setopt=watchmymedia.excludepkgs= "$package-$version" </dev/null || status=$?
      fi
      ;;
  esac

  # The package manager has to leave the version asked for. A release older
  # than the repository's last ten, or one not in it yet, leaves the worker
  # where it was; so would a command that does nothing and succeeds.
  moved=$(installed_version) || moved=
  if [ "$status" != 0 ] || [ "$moved" != "$version" ]; then
    warn "version $version could not be installed, so the worker stays at ${moved:-no version}."
    warn "WatchMyMedia's repositories hold the last ten releases."
    failed
    return 1
  fi
  keep moved "$(date +%s)"
  rm -f "$state/failed"
  systemctl stop "$retry.timer" >/dev/null 2>&1 || true
  say "The worker is at its server's version, $version."
}

if command -v apt-get >/dev/null 2>&1 && command -v dpkg-query >/dev/null 2>&1; then
  kind=deb
elif command -v dnf >/dev/null 2>&1 && command -v rpm >/dev/null 2>&1; then
  kind=rpm
else
  warn "this needs apt or dnf"
  exit 1
fi

# Stopped before it is done, by its 30 minutes running out or by systemctl
# stop, the move counts as a failed try and is tried again later: the
# worker writes update.json only when its server's version changes, so
# nothing else would start it. systemd stops the package manager too, and
# sh runs this once that has exited. A removal stops the later try after
# it has stopped this.
version=
# shellcheck disable=SC2317,SC2329 # the trap below runs it
stopped() {
  trap - TERM HUP INT
  warn "the update was stopped before it was done."
  if [ -n "$version" ]; then
    failed
  else
    warn "This is tried again in $(minutes 300)."
    again 300
  fi
  exit 1
}
trap stopped TERM HUP INT

# The path unit doesn't see a write while this runs, so the file is read
# again once it is done, and a version written meanwhile is followed too.
handled=
result=0
for _ in 1 2 3 4 5; do
  wanted=$(read_wanted)
  [ "$handled" != "<$wanted>" ] || break
  result=0
  follow "$wanted" || result=$?
  handled="<$wanted>"
done
exit "$result"
