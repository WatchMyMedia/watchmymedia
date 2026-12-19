#!/bin/sh
# Makes this machine a WatchMyMedia transcoding worker: it converts plays for
# a WatchMyMedia server on the same network, and runs no server of its own.
# On Debian, Ubuntu or Fedora, amd64 or arm64:
#
#   curl -fsSL https://downloads.watchmy.media/worker | sh
#
# or, where the worker doesn't find the server on the network by itself,
# with the server's address:
#
#   curl -fsSL https://downloads.watchmy.media/worker | sh -s -- http://192.168.1.10:27587
#
# Run by another user than root, it does what needs root with sudo, which
# asks for that user's password. Run by root, as `| sudo sh`, it needs none.
#
# It adds WatchMyMedia's signed apt or dnf repository, as the server's
# package does, installs the watchmymedia-worker package from it and turns
# the worker on. The worker asks the server to join, and this waits for the
# code it is given and shows it: an admin approves that code once on the
# server, in Settings > Transcoding. Nothing secret is in here: the server
# makes this machine its own key when it is approved. Updates then come with
# the system's other updates.
#
# Run again, it leaves what is in place alone and shows the code again, or
# says the worker has joined. It refuses a machine with the server's
# package, which converts its own plays already.
#
# For tests, WMM_DOWNLOADS names another place for the repositories' entries
# (https://downloads.watchmy.media without it) and WMM_INSTALL_WAIT how many
# seconds to wait for the code (90).
#
# Everything is in functions, run by the last line: sh has read the whole
# script before anything runs, so nothing here can read the rest of it from
# the pipe it came in on.
set -eu

package=watchmymedia-worker
unit=watchmymedia-worker.service
settings=/etc/watchmymedia/worker.env
apt_entry=/etc/apt/sources.list.d/watchmymedia.sources
apt_key=/usr/share/keyrings/watchmymedia-archive-keyring.gpg
dnf_entry=/etc/yum.repos.d/watchmymedia.repo
# The code's alphabet: no 0 and O, no 1 and I.
code_pattern='[23456789ABCDEFGHJKLMNPQRSTUVWXYZ]{4}'

say() { printf '%s\n' "$*"; }
fail() {
  printf 'install-worker: %s\n' "$*" >&2
  exit 1
}

# root COMMAND...: runs it as root, by sudo where this is another user.
root() {
  if [ "$uid" = 0 ]; then
    "$@"
  else
    sudo "$@"
  fi
}

usage() {
  say "Makes this machine a WatchMyMedia transcoding worker for a server on its network."
  say "usage: curl -fsSL https://downloads.watchmy.media/worker | sh [-s -- SERVER]"
  say "  SERVER  the server's address, such as http://192.168.1.10:27587, where the worker"
  say "          doesn't find the server on the network by itself"
}

# fetch URL FILE
fetch() {
  if command -v curl >/dev/null 2>&1; then
    curl -fsSL -o "$2" "$1"
  elif command -v wget >/dev/null 2>&1; then
    wget -q -O "$2" "$1"
  else
    fail "this needs curl or wget to fetch WatchMyMedia's repository"
  fi || fail "could not fetch $1"
}

# The server's address as worker.env takes it: http:// when no scheme is
# given, no slash at the end, and nothing but a host or an [IPv6] address
# and a port, so it goes into the file as it is.
server_address() {
  address=$1
  case $address in
    http://* | https://*) ;;
    *) address=http://$address ;;
  esac
  address=${address%/}
  say "$address" | grep -Eqx 'https?://([A-Za-z0-9.-]+|\[[0-9A-Fa-f:.]+\])(:[0-9]{1,5})?' \
    || fail "$1 is not a server's address, such as http://192.168.1.10:27587"
  say "$address"
}

installed() {
  case $kind in
    deb) dpkg-query -W -f='${Status}' "$1" 2>/dev/null | grep -q ' installed$' ;;
    rpm) rpm -q --quiet "$1" 2>/dev/null ;;
  esac
}

# What the server's package and this one each install, and an update leaves
# alone: the repository's entry, from where the packages' own copy is
# published, and the key that signs its lists.
add_repository() {
  base=${WMM_DOWNLOADS:-https://downloads.watchmy.media}
  work=$(mktemp -d)
  case $kind in
    deb)
      if [ ! -e "$apt_key" ]; then
        fetch "$base/apt/watchmymedia-archive-keyring.gpg" "$work/keyring"
        root install -m 0644 "$work/keyring" "$apt_key"
      fi
      if [ ! -e "$apt_entry" ]; then
        fetch "$base/apt/watchmymedia.sources" "$work/entry"
        root install -m 0644 "$work/entry" "$apt_entry"
        say "Added WatchMyMedia's apt repository: $apt_entry"
      fi
      ;;
    rpm)
      if [ ! -e "$dnf_entry" ]; then
        fetch "$base/rpm/watchmymedia.repo" "$work/entry"
        root install -m 0644 "$work/entry" "$dnf_entry"
        say "Added WatchMyMedia's dnf repository: $dnf_entry"
      fi
      ;;
  esac
  rm -rf "$work"
}

# The package's own config files are kept where they are already: the
# entry added above is the published copy of the package's own.
install_package() {
  case $kind in
    deb)
      root apt-get update </dev/null || say "Some of apt's lists could not be read; going on."
      root env DEBIAN_FRONTEND=noninteractive apt-get install -y \
        -o Dpkg::Options::=--force-confdef -o Dpkg::Options::=--force-confold "$package" </dev/null
      ;;
    rpm)
      root dnf install -y "$package" </dev/null
      ;;
  esac
}

# set_server ADDRESS: names the server in worker.env, in place of the line
# that named one, or the commented-out line, and says whether that changed
# anything. The file is written over, not replaced, so it keeps its owner
# and mode; only root and the worker read it.
set_server() {
  line="WATCHMYMEDIA_WORKER_SERVER=$1"
  root grep -qx "$line" "$settings" && return 1
  if root grep -q '^WATCHMYMEDIA_WORKER_SERVER=' "$settings"; then
    target='^WATCHMYMEDIA_WORKER_SERVER='
  else
    target='^# WATCHMYMEDIA_WORKER_SERVER='
  fi
  new=$(mktemp)
  root cat "$settings" | awk -v line="$line" -v target="$target" \
    '!done && $0 ~ target { print line; done = 1; next } { print } END { if (!done) print line }' > "$new"
  root tee "$settings" < "$new" >/dev/null
  rm -f "$new"
  say "The worker will ask the server at $1."
}

# The worker's own lines since it last started, newest last.
worker_log() {
  id=$(systemctl show -p InvocationID --value "$unit" 2>/dev/null) || id=
  [ -n "$id" ] || return 0
  root journalctl -q --no-pager -o cat "_SYSTEMD_INVOCATION_ID=$id" 2>/dev/null || true
}

# Waits for the worker to say what it is doing, then says it here: the code
# to approve, that it has joined, or what is in the way. The worker's last
# word decides: a code it was given after it joined means it was removed and
# asks again.
show_code() {
  limit=${WMM_INSTALL_WAIT:-90}
  waited=0
  say "Waiting for the worker to ask its server to join..."
  while :; do
    log=$(worker_log)
    last=$(say "$log" | grep -E "worker joined|[Cc]ode[:=] ?\"?$code_pattern([^0-9A-Za-z]|\$)" | tail -n 1) || last=
    case $last in
      *'worker joined'*)
        say ""
        say "This machine is a WatchMyMedia worker, and has joined its server."
        say "Its log: journalctl -u watchmymedia-worker"
        return 0
        ;;
      ?*)
        code=$(say "$last" | grep -Eo "[Cc]ode[:=] ?\"?$code_pattern" | grep -Eo "$code_pattern\$")
        say ""
        say "This machine asked to join. Its code is $code."
        say ""
        say "Approve it on the server, in Settings > Transcoding, where the machine asking"
        say "is listed with its code. A code lasts 10 minutes; the worker then asks again"
        say "with a new one. To follow it: journalctl -u watchmymedia-worker -f"
        return 0
        ;;
    esac
    # Between a failure and its restart the service is activating; failed
    # or inactive, it has stopped for good.
    case $(systemctl show -p ActiveState --value "$unit" 2>/dev/null) in
      failed | inactive)
        systemctl status --no-pager --lines=10 "$unit" >&2 || true
        fail "the worker stopped before it asked to join. Its log: journalctl -u watchmymedia-worker"
        ;;
    esac
    if [ "$waited" -ge "$limit" ]; then
      say "$log" | tail -n 5
      say ""
      say "The worker hasn't asked a server to join yet. Its log: journalctl -u watchmymedia-worker -f"
      say "If it doesn't find your server, give it the server's address, which the server's"
      say "Settings > Transcoding > Add a worker shows, and run this again with it:"
      say "  curl -fsSL https://downloads.watchmy.media/worker | sh -s -- http://SERVER:27587"
      exit 1
    fi
    sleep 2
    waited=$((waited + 2))
  done
}

main() {
  server=
  case $# in
    0) ;;
    1)
      case $1 in
        -h | --help) usage; exit 0 ;;
        *) server=$(server_address "$1") ;;
      esac
      ;;
    *) usage >&2; exit 2 ;;
  esac

  [ "$(uname -s)" = Linux ] || fail "this is for Linux. On a Mac or a Windows PC, the WatchMyMedia app becomes a worker: https://watchmy.media/download"
  uid=$(id -u)
  if [ "$uid" != 0 ]; then
    command -v sudo >/dev/null 2>&1 || fail "run it as root: curl -fsSL https://downloads.watchmy.media/worker | sudo sh"
    say "Installing the worker needs root: sudo may ask for your password."
    # Asked once, here, before anything changes.
    sudo true || fail "sudo could not run as root"
  fi
  if command -v apt-get >/dev/null 2>&1 && command -v dpkg >/dev/null 2>&1; then
    kind=deb
    arch=$(dpkg --print-architecture)
  elif command -v dnf >/dev/null 2>&1; then
    kind=rpm
    arch=$(uname -m)
  else
    fail "this needs apt (Debian, Ubuntu) or dnf (Fedora). Elsewhere, run the worker in Docker."
  fi
  case $arch in
    amd64 | arm64 | x86_64 | aarch64) ;;
    *) fail "there is no worker package for $arch: only amd64 and arm64" ;;
  esac
  [ -d /run/systemd/system ] || fail "systemd isn't running here, as in a container, so the worker's service can't start. Run the worker in Docker instead."
  if installed watchmymedia; then
    fail "this machine has WatchMyMedia's server, which converts its own plays already. To make it a worker instead, remove the server first (its library stays in /var/lib/watchmymedia), then run this again."
  fi

  if installed "$package"; then
    say "The WatchMyMedia worker is installed already."
  else
    add_repository
    install_package
    installed "$package" || fail "$package did not install"
  fi

  changed=no
  if [ -n "$server" ] && set_server "$server"; then
    changed=yes
  fi
  root systemctl enable "$unit" >/dev/null 2>&1 || true
  if [ "$changed" = yes ]; then
    root systemctl restart "$unit"
  else
    root systemctl start "$unit"
  fi
  show_code
}

main "$@"
