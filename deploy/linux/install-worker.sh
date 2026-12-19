#!/bin/sh
# Makes this machine a WatchMyMedia transcoding worker: it converts plays for
# a WatchMyMedia server on the same network, and runs no server of its own.
# On Debian, Ubuntu or Fedora, amd64 or arm64, as root:
#
#   curl -fsSL https://downloads.watchmy.media/worker | sudo sh -s -- --server ID,ADDRESS,KEY
#
# The server's Settings > Transcoding > Add a worker gives that line with
# its own ID, address and public key, so the worker asks that server and no
# other, finds it again by its ID if its address changes, and knows it by
# its key before it first asks. Without --server, the worker asks the
# server it finds on the network.
#
# It adds WatchMyMedia's signed apt or dnf repository, as the packages do:
# it checks the repository's key by its fingerprint before it trusts it,
# and apt trusts that key for that repository alone. It installs the
# watchmymedia-worker package, names the server in the worker's settings
# and turns the worker on. The worker asks the server to join, and this
# waits for the code it shows: an admin approves that code once on the
# server, in Settings > Transcoding. Nothing secret is in here: the worker
# makes its own key, and the server accepts it once the code is approved.
# The worker then keeps to its server's version by itself.
#
# Run again, it leaves what is in place alone and shows the code again, or
# says the worker has joined. It refuses a machine with the server's
# package, which converts its own plays already.
#
# For tests, WMM_DOWNLOADS names another place for the repositories
# (https://downloads.watchmy.media without it), WMM_KEY_FINGERPRINT the key
# that signs them, and WMM_INSTALL_WAIT how many seconds to wait for the
# code (600).
#
# Everything is in functions, run by the last line: sh has read the whole
# script before anything runs, so a download cut short runs nothing, and
# nothing here can read the rest of it from the pipe it came in on.
set -eu

package=watchmymedia-worker
unit=watchmymedia-worker.service
settings=/etc/watchmymedia-worker/worker.env
apt_entry=/etc/apt/sources.list.d/watchmymedia.sources
apt_key=/usr/share/keyrings/watchmymedia-archive-keyring.gpg
dnf_entry=/etc/yum.repos.d/watchmymedia.repo
dnf_key=/etc/pki/rpm-gpg/RPM-GPG-KEY-watchmymedia
# The key that signs WatchMyMedia's repositories and packages: the
# fingerprint of its primary key, which is public.
fingerprint=${WMM_KEY_FINGERPRINT:-3C3CE93DA59EBE83C4B3ED24CB959CFB56BCDBB9}
base=${WMM_DOWNLOADS:-https://downloads.watchmy.media}
# The code's alphabet: no 0 and O, no 1 and I.
code_pattern='[23456789ABCDEFGHJKLMNPQRSTUVWXYZ]{4}'
# The worker's lines that say what it is doing, in slog's text form or its
# JSON: the one with the code it was given (code=K7PX), and the one that
# says it has joined.
code_line="(^|[[:space:]])code=$code_pattern([[:space:]]|\$)|\"code\":\"$code_pattern\""
joined_line='msg="worker joined"|"msg":"worker joined"'
join_url=https://downloads.watchmy.media/worker

say() { printf '%s\n' "$*"; }
fail() {
  printf 'install-worker: %s\n' "$*" >&2
  exit 1
}

usage() {
  say "Makes this machine a WatchMyMedia transcoding worker for a server on its network."
  say "usage: curl -fsSL $join_url | sudo sh [-s -- --server ID,ADDRESS,KEY]"
  say "  --server ID,ADDRESS,KEY  the server to ask, as its Settings > Transcoding > Add a"
  say "                           worker gives it: its ID, address and public key, its ID"
  say "                           and address, or just its address, such as"
  say "                           http://192.168.1.10:27587. Without it, the worker asks"
  say "                           the server it finds on the network."
}

# parse_server VALUE: sets server to VALUE as worker.env takes it, and
# server_address to its address: the server's ID, address and public key,
# its ID and address, or its address alone, separated by commas. The address
# gets http:// when it has no scheme and loses a slash at the end, and holds
# nothing but a host or an [IPv6] address and a port; the ID and the key are
# checked and kept as they are. So the value goes into the file as it is.
parse_server() {
  case $1 in
    *[!]0-9A-Za-z_.:/,[-]*) fail "$1 is not a server's address, such as http://192.168.1.10:27587" ;;
    *,*,*)
      id=${1%%,*}
      address=${1#*,}
      key=${address#*,}
      address=${address%%,*}
      ;;
    *,*) id=${1%%,*} address=${1#*,} ;;
    *) id='' address=$1 ;;
  esac
  case $address in
    http://* | https://*) ;;
    *) address=http://$address ;;
  esac
  address=${address%/}
  say "$address" | grep -Eqx 'https?://([A-Za-z0-9.-]+|\[[0-9A-Fa-f:.]+\])(:[0-9]{1,5})?' \
    || fail "$1 is not a server's address, such as http://192.168.1.10:27587"
  case $1 in
    *,*)
      say "$id" | grep -Eqx '[0-9A-Za-z_-]{1,64}' \
        || fail "$1 is not a server's ID and address, as the server's Add a worker gives them"
      server=$id,$address
      ;;
    *) server=$address ;;
  esac
  # The server's public key: an Ed25519 key, 32 bytes, in base64url without
  # padding, which is 43 characters.
  case $1 in
    *,*,*)
      say "$key" | grep -Eqx '[0-9A-Za-z_-]{43}' \
        || fail "$1 does not end in a server's public key, as the server's Add a worker gives it"
      server=$server,$key
      ;;
  esac
  server_address=$address
}

# The command again, as root.
again() {
  if [ -n "$server" ]; then
    say "curl -fsSL $join_url | sudo sh -s -- --server $server"
  else
    say "curl -fsSL $join_url | sudo sh"
  fi
}

# fetch URL FILE
fetch() {
  if command -v curl >/dev/null 2>&1; then
    curl -fsSL -o "$2" "$1"
  elif command -v wget >/dev/null 2>&1; then
    wget -q -O "$2" "$1"
  else
    fail "this needs curl or wget to fetch WatchMyMedia's repository key"
  fi || fail "could not fetch $1"
}

# dearmor FILE: the first key of an armored OpenPGP key file, as binary.
dearmor() {
  tr -d '\r' < "$1" | awk '
    /^-----BEGIN PGP PUBLIC KEY BLOCK-----$/ { inside = 1; next }
    !inside { next }
    /^-----END PGP PUBLIC KEY BLOCK-----$/ { exit }
    !body { if ($0 ~ /^$/) body = 1; else if ($0 !~ /: /) { body = 1; print } next }
    /^=/ { next }
    { print }' | base64 -d
}

# fingerprint_of FILE: the fingerprint of the first key in a binary OpenPGP
# key file, as gpg shows it: SHA-1 over 0x99, the key packet's length in two
# bytes and the packet, whose header says how long it is.
fingerprint_of() {
  keyfile=$1
  # shellcheck disable=SC2046 # od's three numbers, as three words
  set -- $(od -An -tu1 -N3 "$keyfile")
  case ${1:-} in
    152) header=2 length=${2:-0} ;;
    153) header=3 length=$((${2:-0} * 256 + ${3:-0})) ;;
    198)
      if [ "${2:-0}" -lt 192 ]; then
        header=2 length=${2:-0}
      elif [ "$2" -lt 224 ]; then
        header=3 length=$((($2 - 192) * 256 + ${3:-0} + 192))
      else
        return 1
      fi
      ;;
    *) return 1 ;;
  esac
  {
    # shellcheck disable=SC2059 # the format is the octal escapes made here
    printf "$(printf '\\%03o\\%03o\\%03o' 153 $((length / 256)) $((length % 256)))"
    tail -c +$((header + 1)) "$keyfile" | head -c "$length"
  } | sha1sum | cut -d ' ' -f 1 | tr abcdef ABCDEF
}

# check_key FILE URL: the key fetched from URL is WatchMyMedia's.
check_key() {
  found=$(fingerprint_of "$1") || found=
  [ "$found" = "$fingerprint" ] \
    || fail "the key at $2 is not the key that signs WatchMyMedia's repository (${found:-not a key}, not $fingerprint)"
}

# The repository's entries, as the packages have them, so that installing
# the package finds nothing of its own to set beside them.
apt_entry_text() {
  cat <<EOF
# WatchMyMedia's apt repository, so that updates arrive with the system's
# other updates. Its lists count only when the key named here signs them.
# To stop using it, add a line "Enabled: no" below; updates keep the change.
Types: deb
URIs: $base/apt
Suites: stable
Components: main
Architectures: amd64 arm64
Signed-By: $apt_key $fingerprint
EOF
}
dnf_entry_text() {
  cat <<EOF
# WatchMyMedia's dnf repository, so that updates arrive with the system's
# other updates.
# To stop using it, change enabled=1 to enabled=0; updates keep the change.
[watchmymedia]
name=WatchMyMedia
baseurl=$base/rpm/\$basearch
enabled=1
gpgcheck=1
repo_gpgcheck=1
gpgkey=file://$dnf_key
# If downloads.watchmy.media cannot be reached, the system's other updates
# still install. This is dnf's own default on Fedora 44 and 45; it is written
# here so that it holds where the default differs.
skip_if_unavailable=1
EOF
}

installed() {
  case $kind in
    deb) dpkg-query -W -f='${Status}' "$1" 2>/dev/null | grep -q ' installed$' ;;
    rpm) rpm -q --quiet "$1" 2>/dev/null ;;
  esac
}

# The repository's entry and the key that signs it, where either is missing.
# Both packages install the same two files, and an update leaves them alone.
add_repository() {
  work=$(mktemp -d)
  case $kind in
    deb)
      if [ ! -e "$apt_key" ]; then
        fetch "$base/apt/watchmymedia-archive-keyring.gpg" "$work/key"
        check_key "$work/key" "$base/apt/watchmymedia-archive-keyring.gpg"
        install -m 0644 "$work/key" "$apt_key"
      fi
      if [ ! -e "$apt_entry" ]; then
        apt_entry_text > "$work/entry"
        install -m 0644 "$work/entry" "$apt_entry"
        say "Added WatchMyMedia's apt repository: $apt_entry"
      fi
      ;;
    rpm)
      if [ ! -e "$dnf_key" ]; then
        fetch "$base/rpm/RPM-GPG-KEY-watchmymedia" "$work/key.asc"
        dearmor "$work/key.asc" > "$work/key" 2>/dev/null || true
        check_key "$work/key" "$base/rpm/RPM-GPG-KEY-watchmymedia"
        mkdir -p "${dnf_key%/*}"
        install -m 0644 "$work/key.asc" "$dnf_key"
      fi
      if [ ! -e "$dnf_entry" ]; then
        dnf_entry_text > "$work/entry"
        install -m 0644 "$work/entry" "$dnf_entry"
        say "Added WatchMyMedia's dnf repository: $dnf_entry"
      fi
      ;;
  esac
  rm -rf "$work"
}

# An entry already in place is kept: it is the package's own, or a
# person's.
install_package() {
  case $kind in
    deb)
      apt-get update </dev/null || say "Some of apt's lists could not be read; going on."
      env DEBIAN_FRONTEND=noninteractive apt-get install -y \
        -o Dpkg::Options::=--force-confdef -o Dpkg::Options::=--force-confold "$package" </dev/null
      ;;
    rpm)
      dnf install -y "$package" </dev/null
      ;;
  esac
}

# set_server: names the server in worker.env, in place of the line that
# named one, or the commented-out line, and says whether that changed
# anything. The file is written over, not replaced, so it keeps its owner
# and mode: only root and the worker read it.
set_server() {
  line="WATCHMYMEDIA_WORKER_SERVER=$server"
  if [ ! -e "$settings" ]; then
    install -m 0640 -g "$package" /dev/null "$settings"
  fi
  grep -qx "$line" "$settings" && return 1
  if grep -q '^WATCHMYMEDIA_WORKER_SERVER=' "$settings"; then
    target='^WATCHMYMEDIA_WORKER_SERVER='
  else
    target='^# WATCHMYMEDIA_WORKER_SERVER='
  fi
  new=$(mktemp)
  awk -v line="$line" -v target="$target" \
    '!done && $0 ~ target { print line; done = 1; next } { print } END { if (!done) print line }' "$settings" > "$new"
  cat "$new" > "$settings"
  rm -f "$new"
  say "The worker will ask the server at $server_address."
}

# The worker's own lines since it last started, newest last.
worker_log() {
  id=$(systemctl show -p InvocationID --value "$unit" 2>/dev/null) || id=
  [ -n "$id" ] || return 0
  journalctl -q --no-pager -o cat "_SYSTEMD_INVOCATION_ID=$id" 2>/dev/null || true
}

# Waits for the worker to say what it is doing, then says it here: the code
# to approve, that it has joined, or what is in the way. The worker's last
# word decides: a code it was given after it joined means it was removed and
# asks again.
show_code() {
  limit=${WMM_INSTALL_WAIT:-600}
  waited=0
  say "Waiting for the worker to ask its server to join..."
  while :; do
    log=$(worker_log)
    last=$(say "$log" | grep -E "$joined_line|$code_line" | tail -n 1) || last=
    case $last in
      *'worker joined'*)
        say ""
        say "This machine is a WatchMyMedia worker, and has joined its server."
        say "Its log: journalctl -u watchmymedia-worker"
        return 0
        ;;
      ?*)
        code=$(say "$last" | grep -Eo "code=$code_pattern|\"code\":\"$code_pattern" | grep -Eo "$code_pattern\$" | tail -n 1)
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
      say "The worker is installed and running, but hasn't asked a server to join yet."
      say "It goes on trying. To see its code when it asks: journalctl -u watchmymedia-worker -f"
      if [ -z "$server" ]; then
        say "If it doesn't find your server, run this again with the line the server's"
        say "Settings > Transcoding > Add a worker gives, which names the server."
      fi
      exit 1
    fi
    sleep 2
    waited=$((waited + 2))
  done
}

main() {
  server=
  while [ $# -gt 0 ]; do
    case $1 in
      -h | --help) usage; exit 0 ;;
      --server)
        [ $# -ge 2 ] || { usage >&2; exit 2; }
        parse_server "$2"
        shift 2
        ;;
      --server=*) parse_server "${1#--server=}"; shift ;;
      *) usage >&2; exit 2 ;;
    esac
  done

  [ "$(uname -s)" = Linux ] || fail "this is for Linux. On a Mac or a Windows PC, the WatchMyMedia app becomes a worker: https://watchmy.media/download"
  [ "$(id -u)" = 0 ] || fail "run it as root, with sudo: $(again)"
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
  # The two packages conflict, and apt would remove the server to make way.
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
  if [ -n "$server" ] && set_server; then
    changed=yes
  fi
  systemctl enable "$unit" >/dev/null 2>&1 || true
  if [ "$changed" = yes ]; then
    systemctl restart "$unit"
  else
    systemctl start "$unit"
  fi
  show_code
}

main "$@"
