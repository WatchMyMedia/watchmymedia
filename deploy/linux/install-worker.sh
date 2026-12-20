#!/bin/sh
# Makes this machine a WatchMyMedia transcoding worker: it converts plays for
# a WatchMyMedia server on the same network, and runs no server of its own.
# On Debian, Ubuntu or Fedora, amd64 or arm64, as root:
#
#   curl --proto '=https' -fsSL https://downloads.watchmy.media/worker | sudo sh -s -- --server ID,ADDRESS,KEY
#
# --proto '=https' keeps curl on HTTPS, a redirect too. sh runs the script
# as curl gives it, and nothing runs before the last line: a download cut
# short ends in the middle of a function or of that line, which sh refuses.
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
# waits for the code it was given, which an admin types once on the
# server, in Settings > Transcoding. It reads the code, and what the worker
# is doing, from the worker's own status on its control address, never
# from its log: the worker logs what answers at the server's address,
# which anyone on the network could. Where the worker first has to move to
# its server's version, this waits for that, so the code shown is the one
# of the worker that stays. Nothing secret is in here: the worker makes its
# own key, and the server accepts it once the code is approved. The worker
# then keeps to its server's version by itself.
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
# The worker's folder, where it says where its control address is
# (control.json, root's and the worker's alone).
worker_dir=/var/lib/watchmymedia-worker
updates=watchmymedia-worker-update
join="curl --proto '=https' -fsSL https://downloads.watchmy.media/worker | sudo sh"
tab=$(printf '\t')
# The releases the packages are built and tested for, as CI names them.
supported='debian:12 debian:13 ubuntu:24.04 ubuntu:26.04 fedora:44 fedora:45'

say() { printf '%s\n' "$*"; }

# os_value NAME: NAME's value in os-release, unquoted, in plain characters.
os_value() {
  release_file=/etc/os-release
  [ -e "$release_file" ] || release_file=/usr/lib/os-release
  sed -n "s/^$1=//p" "$release_file" 2>/dev/null | tail -n 1 | tr -cd '0-9A-Za-z._-'
}

# A release the packages aren't tested on may lack what they need, and
# isn't one the repositories promise to keep: refused before anything
# changes, with the way that runs anywhere.
check_release() {
  release="$(os_value ID):$(os_value VERSION_ID)"
  case " $supported " in
    *" $release "*) ;;
    *) fail "this is for Debian 12 or 13, Ubuntu 24.04 or 26.04, or Fedora 44 or 45, and this machine runs ${release%:}. Elsewhere, run the worker in Docker: https://watchmy.media/download" ;;
  esac
}
fail() {
  printf 'install-worker: %s\n' "$*" >&2
  exit 1
}

usage() {
  say "Makes this machine a WatchMyMedia transcoding worker for a server on its network."
  say "usage: $join [-s -- --server ID,ADDRESS,KEY]"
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
  server_id=$id server_address=$address
}

# The command again, as root.
again() {
  if [ -n "$server" ]; then
    say "$join -s -- --server $server"
  else
    say "$join"
  fi
}

# fetch URL FILE: over the downloads site's own scheme alone, HTTPS but
# where a test names its own site, a redirect too. Its key is checked by its
# fingerprint whatever brought it: wget2 (Fedora's wget) follows no redirect
# away from HTTPS with --https-only, but wget 1.x (Debian's, Ubuntu's)
# applies it only to the links of a recursive fetch.
fetch() {
  if command -v curl >/dev/null 2>&1; then
    curl --proto "=${base%%://*}" -fsSL -o "$2" "$1"
  elif command -v wget >/dev/null 2>&1; then
    case $base in
      https://*) wget -q --https-only -O "$2" "$1" ;;
      *) wget -q -O "$2" "$1" ;;
    esac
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

# armored_block FILE: the first armored key block of FILE, as it is.
armored_block() {
  tr -d '\r' < "$1" | awk '
    /^-----BEGIN PGP PUBLIC KEY BLOCK-----$/ { inside = 1 }
    inside { print }
    inside && /^-----END PGP PUBLIC KEY BLOCK-----$/ { exit }'
}

# key_starts FILE: where each primary key's packet starts in a binary
# OpenPGP key file, one offset a line, then the file's length; it fails on
# a packet it can't read. A key runs from its primary key's packet to the
# next one's: its user IDs, signatures and subkeys come between.
key_starts() {
  od -An -v -tu1 "$1" | LC_ALL=C awk '
    { for (k = 1; k <= NF; k++) b[n++] = $k + 0 }
    END {
      i = 0
      while (i < n) {
        h = b[i]
        if (h < 128) exit 1
        if (h >= 192) {
          tag = h - 192; o = b[i + 1]
          if (o < 192) { len = o; head = 2 }
          else if (o < 224) { len = (o - 192) * 256 + b[i + 2] + 192; head = 3 }
          else if (o == 255) { len = ((b[i + 2] * 256 + b[i + 3]) * 256 + b[i + 4]) * 256 + b[i + 5]; head = 6 }
          else exit 1
        } else {
          tag = int((h - 128) / 4); o = h % 4
          if (o == 0) { len = b[i + 1]; head = 2 }
          else if (o == 1) { len = b[i + 1] * 256 + b[i + 2]; head = 3 }
          else if (o == 2) { len = ((b[i + 1] * 256 + b[i + 2]) * 256 + b[i + 3]) * 256 + b[i + 4]; head = 5 }
          else exit 1
        }
        if (i + head + len > n) exit 1
        if (tag == 6) print i
        i += head + len
      }
      print n
    }'
}

# first_key FILE OUT: the first key of a binary key file alone, into OUT.
first_key() {
  starts=$(key_starts "$1") || return 1
  [ "$(say "$starts" | head -n 1)" = 0 ] || return 1
  head -c "$(say "$starts" | sed -n 2p)" "$1" > "$2"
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

# read_on FILE: the lines apt reads in FILE, without comments or the
# stanzas of a .sources file that say Enabled: no (false, off).
read_on() {
  awk 'function flush() { if (!off) printf "%s", text; text = ""; off = 0 }
    /^[[:space:]]*#/ { next }
    /^[[:space:]]*$/ { flush(); next }
    { text = text $0 "\n" }
    tolower($0) ~ /^enabled[[:space:]]*:[[:space:]]*(no|false|off)[[:space:]]*$/ { off = 1 }
    END { flush() }' "$1"
}

# elsewhere: the first other apt source that names the repository, as one
# a person wrote, and isn't turned off. apt refuses two entries for one
# repository whose Signed-By differ, and then reads no list at all.
elsewhere() {
  for file in /etc/apt/sources.list /etc/apt/sources.list.d/*.list /etc/apt/sources.list.d/*.sources; do
    if [ -f "$file" ] && [ "$file" != "$apt_entry" ] && read_on "$file" | grep -qF "${base#*://}/apt"; then
      say "$file"
      return 0
    fi
  done
}

# The repository's entry and the key that signs it, where either is missing,
# on every run: the worker's updates read this entry alone, and someone may
# have deleted it or the key since the package was installed. Both packages
# install the same two files, and an update leaves them alone.
# What it adds is in added, which remove_added takes away again.
added=
add_repository() {
  case $kind in
    deb)
      # Only the key checked is installed: another key after it in the
      # file would be trusted with it.
      if [ ! -e "$apt_key" ]; then
        fetch "$base/apt/watchmymedia-archive-keyring.gpg" "$work/served"
        first_key "$work/served" "$work/key" || : > "$work/key"
        check_key "$work/key" "$base/apt/watchmymedia-archive-keyring.gpg"
        install -m 0644 "$work/key" "$apt_key"
        added="$added $apt_key"
      fi
      other=$(elsewhere)
      if [ ! -e "$apt_entry" ] && [ -n "$other" ]; then
        say "WatchMyMedia's apt repository is in $other, so $apt_entry isn't added. The worker updates"
        say "itself from $apt_entry alone: to let it, move that entry there."
      elif [ ! -e "$apt_entry" ]; then
        apt_entry_text > "$work/entry"
        install -m 0644 "$work/entry" "$apt_entry"
        added="$added $apt_entry"
        say "Added WatchMyMedia's apt repository: $apt_entry"
      fi
      ;;
    rpm)
      # Only the block checked is installed, and only where it holds that
      # key alone: rpm would import every key in the file.
      if [ ! -e "$dnf_key" ]; then
        fetch "$base/rpm/RPM-GPG-KEY-watchmymedia" "$work/served"
        armored_block "$work/served" > "$work/key.asc"
        dearmor "$work/key.asc" > "$work/key" 2>/dev/null || true
        if [ "$(key_starts "$work/key" 2>/dev/null | wc -l)" -ne 2 ]; then
          : > "$work/key"
        fi
        check_key "$work/key" "$base/rpm/RPM-GPG-KEY-watchmymedia"
        mkdir -p "${dnf_key%/*}"
        install -m 0644 "$work/key.asc" "$dnf_key"
        added="$added $dnf_key"
      fi
      if [ ! -e "$dnf_entry" ]; then
        dnf_entry_text > "$work/entry"
        install -m 0644 "$work/entry" "$dnf_entry"
        added="$added $dnf_entry"
        say "Added WatchMyMedia's dnf repository: $dnf_entry"
      fi
      ;;
  esac
}

# remove_added: takes away the entry and key this run added, after an
# install that failed, so that apt and dnf don't go on reading a repository
# for a package that isn't there, nor trusting its key. Not once any of the
# package is on the machine: they are its own files then.
remove_added() {
  [ -n "$added" ] || return 0
  # shellcheck disable=SC2016 # dpkg-query's own field
  case $kind in
    deb) case $(dpkg-query -W -f='${Status}' "$package" 2>/dev/null) in '' | *' not-installed') ;; *) return 0 ;; esac ;;
    rpm) if rpm -q --quiet "$package" 2>/dev/null; then return 0; fi ;;
  esac
  for path in $added; do
    rm -f "$path"
  done
  say "Took away what this added for the install:$added"
}

# An entry already in place is kept: it is the package's own, or a
# person's.
install_package() {
  case $kind in
    deb)
      apt-get update </dev/null || say "Some of apt's lists could not be read; going on."
      # --no-remove: a package apt would remove to make way fails the
      # install instead, as the server's would (it is checked for above).
      env DEBIAN_FRONTEND=noninteractive apt-get install -y --no-remove \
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
# read_own FILE BYTES: at most BYTES of FILE, in the worker's folder, which
# its account writes. It could put a link or a pipe in the file's place at
# any moment, between a check and a read too, so the file is opened once,
# refusing a link and without waiting on a pipe, and read once.
read_own() {
  dd if="$1" iflag=nofollow,nonblock bs="$2" count=1 status=none 2>/dev/null
}

# The server the worker follows now, as "ID<tab>ADDRESS": the one it keeps
# in its folder, else the one its settings name; nothing for none.
following() {
  saved=$(read_own "$worker_dir/server.json" 4096 | tr -d '\n' | flatten 2>/dev/null) || saved=
  if [ -n "$(status=$saved field address)" ]; then
    printf '%s\t%s\n' "$(status=$saved field id)" "$(status=$saved field address)"
    return
  fi
  old=$(sed -n 's/^WATCHMYMEDIA_WORKER_SERVER=//p' "$settings" | tail -n 1)
  case $old in
    '') ;;
    *,*) old_address=${old#*,} && printf '%s\t%s\n' "${old%%,*}" "${old_address%%,*}" ;;
    *) printf '\t%s\n' "$old" ;;
  esac
}

# Before it names another server, the worker leaves the one it follows,
# which forgets the machine's key there: kept, the key would be one the new
# server doesn't know. The same server is the one with the same ID, or at
# the same address, as the worker itself counts it.
leave_old() {
  [ -e "$worker_dir/key" ] || return 0
  was=$(following)
  [ -n "$was" ] || return 0
  was_id=${was%%"$tab"*} was_address=${was#*"$tab"}
  if [ -n "$server_id" ] && [ "$was_id" = "$server_id" ]; then
    return 0
  fi
  [ "$was_address" != "$server_address" ] || return 0
  say "This machine's worker follows another server, and leaves it first."
  systemctl stop "$unit"
  if [ -x /usr/lib/watchmymedia/leave-worker ]; then
    /usr/lib/watchmymedia/leave-worker || true
  fi
}

set_server() {
  line="WATCHMYMEDIA_WORKER_SERVER=$server"
  if [ ! -e "$settings" ]; then
    install -m 0640 -g "$package" /dev/null "$settings"
  fi
  # As it is, not as a pattern: an IPv6 address's brackets are text here.
  grep -qxF -- "$line" "$settings" && return 1
  leave_old
  if grep -q '^WATCHMYMEDIA_WORKER_SERVER=' "$settings"; then
    target='^WATCHMYMEDIA_WORKER_SERVER='
  else
    target='^# WATCHMYMEDIA_WORKER_SERVER='
  fi
  # Written beside it, with its owner and mode, then moved into its place:
  # a cut-off run leaves the old file or the new one, never half of one.
  cp -p "$settings" "$settings.new"
  awk -v line="$line" -v target="$target" \
    '!done && $0 ~ target { print line; done = 1; next } { print } END { if (!done) print line }' "$settings" > "$work/settings"
  cat "$work/settings" > "$settings.new"
  mv -f "$settings.new" "$settings"
  say "The worker will ask the server at $server_address."
}

# flatten: the JSON document on its input as lines of a path, a tab and a
# value, one for each string, number, true or false in it (server.name,
# servers.0.address). The worker's status holds what a server said, so a
# string loses every control character, C1's too, and a value that isn't a
# string is letters, digits, dots, + and - alone, or the whole is refused.
# Nothing in it reaches the terminal otherwise.
flatten() {
  LC_ALL=C awk '
    BEGIN { for (k = 1; k < 256; k++) ord[sprintf("%c", k)] = k }
    { s = s $0 "\n" }
    END {
      n = length(s); i = 1; bad = 0
      value("", 0)
      skip()
      if (i <= n) bad = 1
      exit bad
    }
    function skip() { while (i <= n && index(" \t\r\n", substr(s, i, 1))) i++ }
    function hex(h,   k, d, v) {
      v = 0
      for (k = 1; k <= 4; k++) {
        d = index("0123456789abcdef", tolower(substr(h, k, 1)))
        if (!d) { bad = 1; return -1 }
        v = v * 16 + d - 1
      }
      return v
    }
    function text(   c, b, out, v) {
      i++; out = ""
      while (i <= n) {
        c = substr(s, i, 1)
        if (c == "\"") { i++; return out }
        if (c == "\\") {
          c = substr(s, i + 1, 1); i += 2
          if (c == "u") { v = hex(substr(s, i, 4)); i += 4; if (v >= 32 && v < 127) out = out sprintf("%c", v) }
          else if (c == "\"" || c == "\\" || c == "/") out = out c
          continue
        }
        b = ord[c]
        if (b < 32 || b == 127) { i++; continue }
        if (b == 194 && ord[substr(s, i + 1, 1)] >= 128 && ord[substr(s, i + 1, 1)] < 160) { i += 2; continue }
        # The marks and overrides that turn the direction of text: U+061C,
        # U+200E and U+200F, U+202A to U+202E, U+2066 to U+2069.
        if (b == 216 && ord[substr(s, i + 1, 1)] == 156) { i += 2; continue }
        if (b == 226) {
          v = ord[substr(s, i + 1, 1)] * 256 + ord[substr(s, i + 2, 1)]
          if (v == 32910 || v == 32911 || (v >= 32938 && v <= 32942) || (v >= 33190 && v <= 33193)) { i += 3; continue }
        }
        out = out c; i++
      }
      bad = 1
      return out
    }
    function value(path, depth,   c, key, at, start, word) {
      if (depth > 8 || bad) { bad = 1; return }
      skip(); c = substr(s, i, 1)
      if (c == "{" || c == "[") {
        i++; skip(); at = 0
        if (substr(s, i, 1) == (c == "{" ? "}" : "]")) { i++; return }
        while (i <= n && !bad) {
          if (c == "{") {
            skip()
            if (substr(s, i, 1) != "\"") { bad = 1; return }
            key = text(); skip()
            if (substr(s, i, 1) != ":") { bad = 1; return }
            i++
          } else {
            key = at++
          }
          value(path == "" ? key : path "." key, depth + 1)
          skip(); word = substr(s, i, 1); i++
          if (word == (c == "{" ? "}" : "]")) return
          if (word != ",") { bad = 1; return }
        }
        bad = 1
        return
      }
      if (c == "\"") { print path "\t" text(); return }
      start = i
      while (i <= n && !index(",}] \t\r\n", substr(s, i, 1))) i++
      word = substr(s, start, i - start)
      if (word !~ /^[-+.0-9A-Za-z]+$/) { bad = 1; return }
      print path "\t" word
    }'
}

# field PATH: the value at PATH in the status read_status read.
field() { say "$status" | awk -F "$tab" -v path="$1" '$1 == path { print $2; exit }'; }

# get URL: a request to the worker's control address, with the token in
# $work/header for curl and $work/wgetrc for wget, so that no other user of
# the machine sees it in the list of processes. Never through a proxy.
get() {
  if command -v curl >/dev/null 2>&1; then
    curl -fsS --noproxy '*' --proto =http -m 5 --max-filesize 65536 -H "@$work/header" "$1" 2>/dev/null
  else
    wget -q -O - --no-proxy -T 5 --config="$work/wgetrc" "$1" 2>/dev/null
  fi | head -c 65536
}

# read_status: the worker's status from its control address, in status
# (as flatten has it); empty while the worker isn't running, or hasn't said
# where its control address is. control.json is the worker's to write, so
# it has to name a port on this machine and a token of plain characters.
read_status() {
  status=
  control=$(read_own "$worker_dir/control.json" 1024 | tr -d '\n' | flatten 2>/dev/null) || return 0
  address=$(status=$control field address)
  token=$(status=$control field token)
  say "$address" | grep -Eqx 'http://127\.0\.0\.1:[0-9]{1,5}' || return 0
  say "$token" | grep -Eqx '[0-9A-Za-z_-]{16,128}' || return 0
  printf 'Authorization: Bearer %s\n' "$token" > "$work/header"
  printf 'header = Authorization: Bearer %s\n' "$token" > "$work/wgetrc"
  status=$(get "$address/api/control/status" | flatten 2>/dev/null) || status=
}

# How the worker is, from its status: the server's name, or what to call
# it; its address; and the version the worker moves to, a release's.
server_name() {
  name=$(field server.name)
  say "${name:-the server}"
}
server_at() {
  at=$(field server.address)
  if say "$at" | grep -Eqx 'https?://([A-Za-z0-9.-]+|\[[0-9A-Fa-f:.]+\])(:[0-9]{1,5})?'; then say "$at"; else say "${server_address:-its address}"; fi
}
moves_to() {
  [ "$(field autoUpdate)" != false ] || return 0
  version=$(field update.version)
  say "$version" | grep -Eqx 'v?[0-9]{1,4}\.[0-9]{1,4}\.[0-9]{1,4}(-[a-z]+\.[0-9]{1,4})?' && say "$version"
  return 0
}

# Why the worker can't go on joining, in words, from its status.
why() {
  case $(field error) in
    not_local) say "Its server takes workers from its own network only, and this machine isn't on it." ;;
    no_answer) say "No server answered at $(server_at)." ;;
    busy) say "Five machines are asking $(server_name) to join already. This one asks again when one is answered." ;;
    version) say "$(server_name) runs a version this machine's worker can't move to: update the server." ;;
    proxied) say "$(server_at) reaches the server through a proxy on its machine. Use the server's own address on the network." ;;
    duplicate) say "Another machine has joined $(server_name) with this machine's key." ;;
    server_changed) say "$(server_name) no longer knows this machine, or answers with another key than the one it was given." ;;
    no_gpu) say "It found no GPU to convert with, and converts on its processor once an admin lets it." ;;
  esac
}

# Waits for the worker to say where it is, then says it here: the code to
# approve, that it has joined, or what is in the way. Only the code of the
# worker that stays: while it moves to its server's version, which
# restarts it with a new code, this waits.
show_state() {
  limit=${WMM_INSTALL_WAIT:-600}
  waited=0 idle=0 told=
  say "Waiting for the worker to ask its server to join..."
  while :; do
    read_status
    code=$(field code)
    say "$code" | grep -Eqx '[23456789ABCDEFGHJKLMNPQRSTUVWXYZ]{4}' || code=
    version=$(moves_to)
    if [ "$(systemctl show -p ActiveState --value "$updates.service" 2>/dev/null)" = activating ]; then
      # Installing the server's version, which restarts the worker.
      idle=0
      if [ -z "$told" ]; then
        say "The worker is moving to ${version:-the version its server runs}..."
        told=yes
      fi
    elif [ -n "$version" ]; then
      # The path unit starts the update at once; one that has stayed idle
      # this long has had its try.
      idle=$((idle + 2))
      if [ "$idle" -gt 20 ]; then
        say ""
        if systemctl is-active --quiet "$updates-retry.timer" 2>/dev/null; then
          say "The worker has to move to $version, the version $(server_name) runs, and couldn't yet."
          say "It tries again by itself; run this again then to see its code."
        else
          say "The worker has to move to $version, the version $(server_name) runs, and can't."
        fi
        say "Why: journalctl -u $updates"
        exit 1
      fi
    else
      idle=0
      case $(field state) in
        waiting)
          if [ -n "$code" ]; then
            say ""
            say "Found $(server_name) at $(server_at)."
            say "Asking to join as $(field name). Code: $code"
            say "Approve it on $(server_name), in Settings > Transcoding."
            say "The code changes if no one approves it within 10 minutes: run this again to see the new one."
            return 0
          fi
          ;;
        joined | paused | testing | needs_update)
          say ""
          say "This machine is a WatchMyMedia worker, and has joined $(server_name) as $(field name)."
          if [ "$(field state)" = needs_update ]; then
            say "It takes no plays until it runs $(field update.version), the version its server runs, and moving"
            say "to it by itself is turned off (no-auto-update in $worker_dir)."
          fi
          say "Its log: journalctl -u watchmymedia-worker"
          return 0
          ;;
        turned_away)
          say ""
          say "An admin on $(server_name) turned this machine away. It asks again later by itself."
          exit 1
          ;;
        removed)
          say ""
          why
          say "$(server_name) removed this worker. Its log says how to join again: journalctl -u watchmymedia-worker"
          exit 1
          ;;
      esac
    fi
    # Between a failure and its restart the service is activating; failed
    # or inactive, it has stopped for good.
    case $(systemctl show -p ActiveState --value "$unit" 2>/dev/null) in
      failed | inactive)
        systemctl status --no-pager --lines=10 "$unit" >&2 || true
        fail "the worker stopped before it asked to join. Its log: journalctl -u watchmymedia-worker"
        ;;
    esac
    if [ "$waited" -ge "$limit" ]; then
      say ""
      why
      say "The worker is installed and running, but hasn't asked a server to join yet."
      say "It goes on trying. To see its code, run this again."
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
  server='' server_id='' server_address=''
  work=$(mktemp -d)
  trap 'rm -rf "$work"' EXIT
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
  check_release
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

  add_repository
  if installed "$package"; then
    say "The WatchMyMedia worker is installed already."
  else
    if ! install_package || ! installed "$package"; then
      remove_added
      fail "$package did not install"
    fi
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
  show_state
}

{ main "$@"; exit; }
