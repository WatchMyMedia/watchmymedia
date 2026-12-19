#!/bin/sh
# Runs as root inside the systemd container smoke.sh starts. It installs the
# older package, updates to the current one, removes it, installs it again
# and, where the package manager can, purges it, checking after each step
# what the packages promise: the service starts by itself as its own user with
# the bundled ffmpeg, an update restarts it and keeps the data and the config,
# and a removal stops it and keeps the library. The transcoding worker's
# service stays off until it is turned on; turned on, it joins the server
# here, and an update restarts it. Then the worker's own package: it can't
# be installed beside the server's, nor the server's beside it, and
# install-worker.sh installs it from a stand-in of the signed repository and
# shows what the worker says, asking a throwaway server to join. The first
# failure stops the run, since every later step builds on the one before.
#
#   smoke-check.sh deb|rpm OLDER CURRENT SIGNERS_KEY REPOSITORY_KEY WORKER
#   smoke-check.sh --no-systemd deb|rpm CURRENT WORKER   in a container without systemd:
#                                                        each package installs and starts nothing
#
# SIGNERS_KEY is the public key of the throwaway key the test .rpm files are
# signed with; REPOSITORY_KEY is the repositories' key, which the packages carry.
set -eu

plain=no
if [ "$1" = --no-systemd ]; then
  plain=yes; shift; kind=$1 current=$2 worker_package=$3
else
  kind=$1 older=$2 current=$3 key=$4 repository_key=$5 worker_package=$6
fi
unit=watchmymedia.service
worker=watchmymedia-worker.service
worker_env=/etc/watchmymedia/worker.env
worker_dir=/var/lib/watchmymedia-worker
workers_key=wmm-smoke-workers-key
port=27587
data=/var/lib/watchmymedia
cache=/var/cache/watchmymedia
config=/etc/watchmymedia/config.yaml
decoy=/var/log/watchmymedia-decoy.log
apt_entry=/etc/apt/sources.list.d/watchmymedia.sources
apt_key=/usr/share/keyrings/watchmymedia-archive-keyring.gpg
dnf_entry=/etc/yum.repos.d/watchmymedia.repo
dnf_key=/etc/pki/rpm-gpg/RPM-GPG-KEY-watchmymedia

step() { printf '\n== %s\n' "$*"; }
pass() { echo "ok:   $*"; }
fail() { echo "FAIL: $*" >&2; exit 1; }
# check DESCRIPTION COMMAND...: the command has to succeed.
check() {
  what=$1; shift
  if "$@" >/dev/null 2>&1; then pass "$what"; else fail "$what"; fi
}
# refute DESCRIPTION COMMAND...: the command has to fail.
refute() {
  what=$1; shift
  if "$@" >/dev/null 2>&1; then fail "$what"; else pass "$what"; fi
}

# Installing a file this way is also how an update from a file goes.
install_file() {
  case "$kind" in
    deb) DEBIAN_FRONTEND=noninteractive apt-get install -y "$1" ;;
    rpm) dnf install -y "$1" ;;
  esac
}
reinstall_file() {
  case "$kind" in
    deb) DEBIAN_FRONTEND=noninteractive apt-get install -y --reinstall "$1" ;;
    rpm) dnf reinstall -y "$1" ;;
  esac
}
# remove [PACKAGE]: the server's, or the one named.
remove() {
  case "$kind" in
    deb) apt-get remove -y "${1:-watchmymedia}" ;;
    rpm) dnf remove -y "${1:-watchmymedia}" ;;
  esac
}
installed_version() {
  case "$kind" in
    deb) dpkg-query -W -f='${Version}' "${1:-watchmymedia}" ;;
    rpm) rpm -q --qf '%{VERSION}' "${1:-watchmymedia}" ;;
  esac
}
# dpkg knows a package it refused, so its status says whether it is installed.
installed() {
  case "$kind" in
    deb) dpkg-query -W -f='${Status}' "$1" 2>/dev/null | grep -q ' installed$' ;;
    rpm) rpm -q --quiet "$1" ;;
  esac
}
# The package manager's own install from a file, which refuses a package
# that conflicts with one installed: apt would remove the other instead.
install_alone() {
  case "$kind" in
    deb) dpkg -i "$1" ;;
    rpm) dnf install -y "$1" ;;
  esac
}
# Whether the package manager would ask WatchMyMedia's repository for updates.
uses_repository() {
  case "$kind" in
    deb) apt-get update --print-uris 2>&1 | grep -q 'downloads\.watchmy\.media/apt/' ;;
    rpm) dnf repo list --enabled 2>/dev/null | grep -q '^watchmymedia ' ;;
  esac
}
field() { sed -n "s/.*\"$1\":\"\([^\"]*\)\".*/\1/p"; }
main_pid() { systemctl show -p MainPID --value "$unit"; }
server_id() { curl -fsS "http://127.0.0.1:$port/api/server" | field id; }

wait_healthy() {
  tries=0
  until curl -fsS "http://127.0.0.1:$port/api/health" 2>/dev/null | grep -q '"status":"ok"'; do
    tries=$((tries + 1))
    [ "$tries" -lt 60 ] || fail "/api/health did not answer on port $port within a minute"
    sleep 1
  done
  pass "/api/health answers on port $port"
}

# Everything a running install has to show.
check_running() {
  check "the service is enabled" systemctl is-enabled --quiet "$unit"
  check "the service is active" systemctl is-active --quiet "$unit"
  wait_healthy
  version=$(curl -fsS "http://127.0.0.1:$port/api/health" | field version)
  [ "${version#v}" = "$(installed_version)" ] && pass "the running server is the installed version ($version)" \
    || fail "the server says $version, the package $(installed_version)"

  pid=$(main_pid)
  [ "$(stat -c %U "/proc/$pid")" = watchmymedia ] && pass "it runs as watchmymedia" || fail "it runs as $(stat -c %U "/proc/$pid")"
  groups=" $(sed -n 's/^Groups:[[:space:]]*//p' "/proc/$pid/status") "
  for group in render video; do
    gid=$(getent group "$group" | cut -d: -f3)
    case "$groups" in
      *" $gid "*) pass "its process is in $group" ;;
      *) fail "its process is not in $group (groups:$groups)" ;;
    esac
  done
  [ "$(readlink "/proc/$pid/exe")" = /usr/lib/watchmymedia/watchmymedia ] && pass "it is the packaged server" \
    || fail "it runs $(readlink "/proc/$pid/exe")"
  environment=$(tr '\0' '\n' < "/proc/$pid/environ")
  for value in "WATCHMYMEDIA_DATA_DIR=$data" "WATCHMYMEDIA_CONFIG=$config" \
    "WATCHMYMEDIA_TRANSCODE_DIR=$cache" "WATCHMYMEDIA_INSTALL=$kind"; do
    echo "$environment" | grep -qx "$value" && pass "$value" || fail "the service lacks $value"
  done

  check "the database is in $data" test -s "$data/watchmymedia.db"
  [ "$(stat -c %U "$data/watchmymedia.db")" = watchmymedia ] && pass "and belongs to watchmymedia" || fail "the database's owner"
  refute "no data folder beside where the service started" test -e /data
  # The database holds password hashes and the cache what people are
  # watching: only the service's user and group may look in either.
  for folder in "$data" "$cache"; do
    [ "$(stat -c '%a %U %G' "$folder")" = '750 watchmymedia watchmymedia' ] && pass "$folder is the service's alone (750)" \
      || fail "$folder is $(stat -c '%a %U %G' "$folder")"
    refute "another local user cannot list $folder" runuser -u nobody -- ls "$folder"
  done
  refute "another local user cannot read the database" runuser -u nobody -- cat "$data/watchmymedia.db"
  [ "$(curl -fsS "http://127.0.0.1:$port/api/server" | field install)" = "$kind" ] \
    && pass "the server says it was installed from the .$kind" || fail "the server does not say it is a $kind install"
  [ "$(stat -c '%a %U %G' "$config")" = '640 root watchmymedia' ] && pass "only root and the service read the config" \
    || fail "config.yaml is $(stat -c '%a %U %G' "$config")"

  # The server looks for ffmpeg beside its own binary first. The decoys on
  # PATH stand for a distribution's ffmpeg, which must never run.
  runuser -u watchmymedia -- watchmymedia probe-transcoder -h 2>&1 \
    | grep -q 'default "/usr/lib/watchmymedia/ffmpeg"' && pass "it finds the bundled ffmpeg" \
    || fail "it does not pick /usr/lib/watchmymedia/ffmpeg"
  runuser -u watchmymedia -- watchmymedia probe-transcoder -hwaccel software 2>/dev/null | grep -q '"libx264"' \
    && pass "the bundled ffmpeg encodes H.264 here" || fail "the bundled ffmpeg could not encode"
  [ ! -s "$decoy" ] && pass "nothing ran an ffmpeg from PATH" || fail "an ffmpeg from PATH ran: $(cat "$decoy")"
}

# The folder message a package install gives for a folder the server cannot
# read: the service's user is let in by setfacl, which the package recommends.
check_folder_access() {
  check "setfacl is there, from the recommended acl package" command -v setfacl
  library=/srv/smoke-library
  mkdir -p "$library/Movies"
  echo film > "$library/Movies/film.txt"
  chmod -R go= "$library"
  refute "the service's user cannot read a folder closed to others" runuser -u watchmymedia -- cat "$library/Movies/film.txt"
  setfacl -R -m u:watchmymedia:rX "$library"
  check "and can after the folder message's setfacl command" runuser -u watchmymedia -- cat "$library/Movies/film.txt"
  refute "which lets nobody else in" runuser -u nobody -- cat "$library/Movies/film.txt"
}

# A backup made at a prompt as the service's user, as the restore steps run
# their commands: the wrapper finds the data, and the closed folder lets it in.
check_backup() {
  made=$(sudo -u watchmymedia watchmymedia backup) || fail "sudo -u watchmymedia watchmymedia backup failed"
  case "$made" in
    "$data"/backups/*) pass "sudo -u watchmymedia watchmymedia backup wrote $made" ;;
    *) fail "the backup went to '$made', not $data/backups" ;;
  esac
  check "the backup is there and not empty" test -s "$made"
  [ "$(stat -c %U "$made")" = watchmymedia ] && pass "and is the service's" || fail "the backup belongs to $(stat -c %U "$made")"
  refute "another local user cannot read it" runuser -u nobody -- cat "$made"
}

# The worker's service is installed and off, with its settings closed to
# others.
check_worker_off() {
  check "the worker's service is installed" test -f /usr/lib/systemd/system/$worker
  refute "and is not enabled" systemctl is-enabled --quiet "$worker"
  refute "nor running" systemctl is-active --quiet "$worker"
  [ "$(stat -c '%a %U %G' "$worker_env")" = '640 root watchmymedia' ] && pass "only root and the service read worker.env" \
    || fail "worker.env is $(stat -c '%a %U %G' "$worker_env")"
}

# joined SINCE: the server logged a worker joining since SINCE, a time
# journalctl reads.
joined() { journalctl -u "$unit" --since "$1" --no-pager 2>/dev/null | grep -q 'worker joined'; }
wait_joined() {
  tries=0
  until joined "$1"; do
    tries=$((tries + 1))
    [ "$tries" -lt 90 ] || { journalctl -u "$worker" --no-pager | tail -n 20; fail "the worker did not join within 90 s"; }
    sleep 1
  done
  pass "the worker joined the server"
}

check_stopped() {
  refute "the service is not active" systemctl is-active --quiet "$unit"
  refute "it is not enabled" test -e "/etc/systemd/system/multi-user.target.wants/$unit"
  refute "the server's process is gone" test -e "/proc/$1"
  refute "the server and its ffmpeg are gone" test -e /usr/lib/watchmymedia
  refute "nothing answers on port $port" curl -fsS "http://127.0.0.1:$port/api/health"
  check "the database is still in $data" test -s "$data/watchmymedia.db"
  refute "the package manager no longer asks the repository for updates" uses_repository
}

# newer A B: the package manager sorts version A after version B.
newer() {
  case "$kind" in
    deb) dpkg --compare-versions "$1" gt "$2" ;;
    rpm) [ "$(rpm --eval "%{lua: print(rpm.vercmp('$1', '$2'))}")" = 1 ] ;;
  esac
}
# The server and the worker are the same program.
server_running() {
  for exe in /proc/[0-9]*/exe; do
    [ "$(readlink "$exe" 2>/dev/null)" = /usr/lib/watchmymedia/watchmymedia ] && return 0
  done
  return 1
}
# in_groups USER GROUP...: the account is in each group.
in_groups() {
  account=" $(id -nG "$1") "
  user=$1; shift
  for group in "$@"; do
    case "$account" in *" $group "*) pass "the $user user is in $group" ;; *) fail "$user is not in $group ($account)" ;; esac
  done
}

if [ "$plain" = yes ]; then
  step "Install where systemd is not running"
  said=$(install_file "$current" 2>&1) || { echo "$said"; fail "the install failed without systemd"; }
  echo "$said" | tail -n 4
  echo "$said" | grep -q 'systemd is not running here, so the server was not started' \
    && pass "the install said the server was not started" || fail "the install did not say the server was not started"
  refute "and no server is running" server_running
  check "the service is enabled for the next boot" test -L "/etc/systemd/system/multi-user.target.wants/$unit"
  in_groups watchmymedia watchmymedia render video
  remove >/dev/null 2>&1 || fail "the removal failed without systemd"
  refute "a removal takes the service away again" test -e "/etc/systemd/system/multi-user.target.wants/$unit"

  step "The worker's package where systemd is not running"
  said=$(install_file "$worker_package" 2>&1) || { echo "$said"; fail "the worker's package did not install without systemd"; }
  echo "$said" | tail -n 2
  echo "$said" | grep -q 'systemd is not running here, so the worker was not started' \
    && pass "the install said the worker was not started" || fail "the install did not say the worker was not started"
  refute "and nothing is running" server_running
  check "the worker's service is enabled for the next boot" test -L "/etc/systemd/system/multi-user.target.wants/$worker"
  refute "the server's is not there" test -e /usr/lib/systemd/system/$unit
  in_groups watchmymedia-worker watchmymedia-worker render video
  [ "$(stat -c '%a %U %G' "$worker_env")" = '640 root watchmymedia-worker' ] && pass "only root and the worker read worker.env" \
    || fail "worker.env is $(stat -c '%a %U %G' "$worker_env")"
  remove watchmymedia-worker >/dev/null 2>&1 || fail "the worker's removal failed without systemd"
  refute "a removal takes the worker's service away again" test -e "/etc/systemd/system/multi-user.target.wants/$worker"
  echo
  echo "All checks passed."
  exit 0
fi

step "Versions sort as releases do"
check "a pre-release is older than its release" newer 1.7.0 '1.7.0~rc.1'
check "and newer than the release before" newer '1.7.0~rc.1' 1.6.9
check "a build between tags is newer than the tag it follows" newer 1.6.1+27.g9430ce5 1.6.1
check "and older than the next release" newer 1.6.2 1.6.1+27.g9430ce5

mkdir -p /usr/local/bin
: > "$decoy"
chmod 666 "$decoy"
for tool in ffmpeg ffprobe; do
  printf '#!/bin/sh\necho "$0 $*" >> %s\nexit 1\n' "$decoy" > "/usr/local/bin/$tool"
  chmod 755 "/usr/local/bin/$tool"
done

# The package's repository entry is in place, once, with the repositories' key.
check_repository() {
  check "the package manager would ask the package's repository for updates" uses_repository
  if [ "$kind" = deb ]; then
    check "its key is there" test -s "$apt_key"
    refute "and no second copy of the entry" test -e "$apt_entry.dpkg-dist" -o -e "$apt_entry.dpkg-new" -o -e "$apt_entry.dpkg-remove"
  else
    check "its key is the repositories' key" cmp -s "$repository_key" "$dnf_key"
    refute "and no second copy of the entry" test -e "$dnf_entry.rpmnew" -o -e "$dnf_entry.rpmsave"
  fi
}

step "Install the older build"
install_file "$older"
check_running
check_repository
check_folder_access
check_backup
older_version=$(installed_version)
id=$(server_id)
[ -n "$id" ] || fail "the server gave no id"

step "The config in /etc is the one the server reads"
echo 'port: 27590' >> "$config"
systemctl restart "$unit"
port=27590
wait_healthy

step "The worker's service is off until it is turned on, and then joins"
check_worker_off
printf 'workers:\n  key: %s\n' "$workers_key" >> "$config"
systemctl restart "$unit"
wait_healthy
printf 'WATCHMYMEDIA_WORKER_SERVER=http://127.0.0.1:%s\nWATCHMYMEDIA_WORKER_KEY=%s\n' "$port" "$workers_key" > "$worker_env"
since=$(date '+%Y-%m-%d %H:%M:%S')
systemctl enable --now "$worker"
wait_joined "$since"
worker_pid=$(systemctl show -p MainPID --value "$worker")
[ "$(stat -c %U "/proc/$worker_pid")" = watchmymedia ] && pass "the worker runs as watchmymedia" \
  || fail "the worker runs as $(stat -c %U "/proc/$worker_pid")"
groups=" $(sed -n 's/^Groups:[[:space:]]*//p' "/proc/$worker_pid/status") "
for group in render video; do
  gid=$(getent group "$group" | cut -d: -f3)
  case "$groups" in
    *" $gid "*) pass "the worker is in $group" ;;
    *) fail "the worker is not in $group (groups:$groups)" ;;
  esac
done
[ "$(stat -c '%a %U %G' "$worker_dir")" = '700 watchmymedia watchmymedia' ] && pass "$worker_dir is the worker's alone (700)" \
  || fail "$worker_dir is $(stat -c '%a %U %G' "$worker_dir")"
journalctl --no-pager 2>/dev/null | grep -q "$workers_key" && fail "the workers key is in the journal" || pass "the workers key is in no log"

step "Update to the current build"
# As a package from before the folders were closed made them: open to all.
# The update has to close them.
chmod 755 "$data" "$cache"
check "before the update, another local user can list $data" runuser -u nobody -- ls "$data"
before=$(main_pid)
since=$(date '+%Y-%m-%d %H:%M:%S')
install_file "$current"
[ "$(installed_version)" != "$older_version" ] && pass "the package is $(installed_version), was $older_version" \
  || fail "the package is still $older_version"
[ "$(main_pid)" != "$before" ] && pass "the update restarted the service" || fail "the service was not restarted"
check_running
[ "$(systemctl show -p MainPID --value "$worker")" != "$worker_pid" ] && pass "the update restarted the worker, which was running" \
  || fail "the worker was not restarted"
wait_joined "$since"
[ "$(server_id)" = "$id" ] && pass "it is the same server: the data was kept" || fail "the server has a new id"
check "the config was kept (the server still listens on $port)" grep -qx 'port: 27590' "$config"
refute "no second copy of the config was left" test -e "$config.rpmnew" -o -e "$config.dpkg-dist" -o -e "$config.dpkg-new"
check_repository
if [ "$kind" = deb ]; then
  check "the firewall profile for ufw is there" test -f /etc/ufw/applications.d/watchmymedia
fi
check "the firewalld service definition is there" test -f /usr/lib/firewalld/services/watchmymedia.xml

step "An update leaves a stopped service stopped"
systemctl stop "$unit"
reinstall_file "$current"
refute "the service is still stopped" systemctl is-active --quiet "$unit"
check "and still enabled" systemctl is-enabled --quiet "$unit"
systemctl start "$unit"
wait_healthy

step "Remove"
before=$(main_pid)
remove
check_stopped "$before"
refute "the worker is stopped" systemctl is-active --quiet "$worker"
refute "and not enabled" test -e "/etc/systemd/system/multi-user.target.wants/$worker"
if [ "$kind" = deb ]; then
  check "the config was kept" grep -qx 'port: 27590' "$config"
else
  check "the changed config was kept as config.yaml.rpmsave" grep -qx 'port: 27590' "$config.rpmsave"
fi

step "Install again"
install_file "$current"
check_running
check_worker_off
check "the worker's settings were kept" grep -qx "WATCHMYMEDIA_WORKER_KEY=$workers_key" "$worker_env"
[ "$(server_id)" = "$id" ] && pass "it is the same server, with its data" || fail "the server has a new id"
check "the kept config is in use" grep -qx 'port: 27590' "$config"
refute "no saved copy is left over" test -e "$config.rpmsave"
check_repository

# The server converts its own plays: a worker beside it would only take its
# port and its GPU.
step "The worker's package can't be installed beside the server's"
said=$(install_alone "$worker_package" 2>&1) && { echo "$said"; fail "the worker's package installed beside the server's"; }
echo "$said" | grep -i 'conflict' | head -n 3
pass "the package manager refused it"
refute "the worker's package is not installed" installed watchmymedia-worker
check "the server is still installed" installed watchmymedia
check "and running" systemctl is-active --quiet "$unit"
said=$(sh /smoke/install-worker.sh 2>&1) && { echo "$said"; fail "install-worker.sh ran beside the server"; }
echo "$said" | grep -q "this machine has WatchMyMedia's server" && pass "install-worker.sh refused it too" \
  || { echo "$said"; fail "install-worker.sh did not say why it stopped"; }
# The worker's steps at the end ask this build's server to join: a copy of
# it, run on its own, once the package is gone.
cp -a /usr/lib/watchmymedia /opt/wmm-throwaway

if [ "$kind" = deb ]; then
  step "Purge"
  before=$(main_pid)
  said=$(apt-get purge -y watchmymedia 2>&1) || { echo "$said"; fail "apt-get purge"; }
  echo "$said"
  check_stopped "$before"
  refute "the config and worker.env are gone" test -e /etc/watchmymedia
  refute "the playback cache is gone" test -e "$cache"
  refute "the worker's folder is gone" test -e "$worker_dir"
  refute "the repository entry is gone" test -e "$apt_entry" -o -e "$apt_entry.dpkg-remove"
  echo "$said" | grep -q "$data" && pass "and the purge said the data is still in $data" || fail "the purge did not say where the data is"
else
  step "Remove again"
  before=$(main_pid)
  remove
  check_stopped "$before"
  refute "the playback cache is gone" test -e "$cache"
  refute "the repository entry is gone" test -e "$dnf_entry"

  # Fedora 45's rpm refuses a package it cannot verify (%_pkgverify_level
  # all), so the signature has to pass with only the key imported. The test
  # packages are signed by a throwaway key's subkey, as a release is by the
  # real key's, so it is the throwaway key that is imported here.
  step "The signed package verifies once its signer's key is imported"
  rpm -K "$current" 2>&1 | grep -q 'signatures OK' && fail "the signature passed before the key was imported" \
    || pass "rpm -K does not pass without the key"
  rpm --import "$key"
  said=$(rpm -K "$current" 2>&1) || fail "rpm -K: $said"
  echo "$said" | grep -q 'digests signatures OK' && pass "rpm -K: digests signatures OK" || fail "rpm -K: $said"
  rpm -i "$current"
  check_running
  check_repository
  rpm -e watchmymedia
fi

step "A throwaway server for the worker to ask, and a stand-in of the signed repository"
throwaway=/srv/wmm-throwaway
throwaway_port=27591
mkdir -p "$throwaway"
printf 'workers:\n  key: %s\n' "$workers_key" > "$throwaway/config.yaml"
systemd-run --quiet --unit wmm-throwaway -E WATCHMYMEDIA_DATA_DIR="$throwaway/data" -E WATCHMYMEDIA_TRANSCODE_DIR="$throwaway/cache" \
  -E WATCHMYMEDIA_CONFIG="$throwaway/config.yaml" -E WATCHMYMEDIA_HOST=127.0.0.1 -E WATCHMYMEDIA_PORT="$throwaway_port" \
  -E WATCHMYMEDIA_DISCOVERY=false /opt/wmm-throwaway/watchmymedia
port=$throwaway_port
wait_healthy

# Its lists are signed by a key made here, as the real ones are by the
# repositories' key; the worker's .rpm is signed by the packages' throwaway
# key, as a release's are by the real one.
repo=/srv/wmm-repo
gnupg=$(mktemp -d)
sign() { gpg --homedir "$gnupg" --batch --quiet --pinentry-mode loopback --passphrase '' "$@"; }
sign --quick-generate-key 'WatchMyMedia stand-in repository <repository@example.invalid>' ed25519 sign never
if [ "$kind" = deb ]; then
  arch=$(dpkg --print-architecture)
  mkdir -p "$repo/apt/pool" "$repo/apt/dists/stable/main/binary-$arch"
  cp "$worker_package" "$repo/apt/pool/"
  (cd "$repo/apt" && apt-ftparchive packages pool > "dists/stable/main/binary-$arch/Packages")
  apt-ftparchive -o APT::FTPArchive::Release::Suite=stable -o APT::FTPArchive::Release::Components=main \
    -o APT::FTPArchive::Release::Architectures="$arch" release "$repo/apt/dists/stable" > "$repo/apt/Release"
  mv "$repo/apt/Release" "$repo/apt/dists/stable/Release"
  sign --clearsign -o "$repo/apt/dists/stable/InRelease" "$repo/apt/dists/stable/Release"
  sign --export > "$repo/apt/watchmymedia-archive-keyring.gpg"
  printf 'Types: deb\nURIs: http://127.0.0.1:27599/apt\nSuites: stable\nComponents: main\nSigned-By: %s\n' \
    "$apt_key" > "$repo/apt/watchmymedia.sources"
else
  arch=$(uname -m)
  mkdir -p "$repo/rpm/$arch"
  cp "$worker_package" "$repo/rpm/$arch/"
  createrepo_c --quiet "$repo/rpm/$arch"
  sign --detach-sign --armor "$repo/rpm/$arch/repodata/repomd.xml"
  sign --export --armor > "$repo/rpm/lists.asc"
  printf '[watchmymedia]\nname=WatchMyMedia stand-in\nbaseurl=http://127.0.0.1:27599/rpm/$basearch\nenabled=1\ngpgcheck=1\nrepo_gpgcheck=1\ngpgkey=file://%s http://127.0.0.1:27599/rpm/lists.asc\n' \
    "$key" > "$repo/rpm/watchmymedia.repo"
fi
systemd-run --quiet --unit wmm-repo python3 -m http.server 27599 --bind 127.0.0.1 --directory "$repo"
tries=0
until curl -fsS -o /dev/null http://127.0.0.1:27599/; do
  tries=$((tries + 1)); [ "$tries" -lt 30 ] || fail "the stand-in repository did not answer"; sleep 1
done
pass "the stand-in repository answers"
refute "no repository entry is left from the server's package" test -e "$apt_entry" -o -e "$apt_key" -o -e "$dnf_entry"
# As on a machine that never had the server: dnf kept its changed settings,
# with a workers key, as .rpmsave, which the worker's package would take
# back. The worker's folder stays, to see it pass to the worker's account.
rm -rf /etc/watchmymedia

# As the server's Add a worker gives it: piped into sh by a user who may use
# sudo.
step "install-worker.sh installs the worker from the repository"
useradd --create-home wmm-admin
echo 'wmm-admin ALL=(ALL) NOPASSWD: ALL' > /etc/sudoers.d/wmm-admin
chmod 0440 /etc/sudoers.d/wmm-admin
# Whether this build's worker asks to join, or needs a key to start: asked
# of a server that isn't there, so that it leaves the throwaway no request.
if WATCHMYMEDIA_WORKER_SERVER=http://127.0.0.1:9 WATCHMYMEDIA_WORKER_DIR="$(mktemp -d)" WATCHMYMEDIA_WORKER_HEALTH=off \
  timeout 10 /opt/wmm-throwaway/watchmymedia worker 2>&1 | grep -q "must give the server's workers key"; then
  asks=no
else
  asks=yes
fi
said=$(runuser -u wmm-admin -- env WMM_DOWNLOADS=http://127.0.0.1:27599 WMM_INSTALL_WAIT=30 \
  sh -c "cat /smoke/install-worker.sh | sh -s -- 127.0.0.1:$throwaway_port" 2>&1) && ran=yes || ran=no
echo "$said" | tail -n 8
check "the worker's package is installed" installed watchmymedia-worker
echo "$said" | grep -q "Added WatchMyMedia's" && pass "it added the repository's entry" || fail "it did not add the entry"
if [ "$kind" = deb ]; then entry=$apt_entry; else entry=$dnf_entry; fi
check "the entry is the one it fetched" grep -q 'http://127.0.0.1:27599/' "$entry"
if [ "$kind" = deb ]; then
  # Without --force-confold, dpkg would have asked, with no one to answer.
  check "the package's own entry was set beside it, with no question asked" test -e "$apt_entry.dpkg-dist"
fi
check "worker.env names the server" grep -qx "WATCHMYMEDIA_WORKER_SERVER=http://127.0.0.1:$throwaway_port" "$worker_env"
[ "$(stat -c '%a %U %G' "$worker_env")" = '640 root watchmymedia-worker' ] && pass "and only root and the worker read it" \
  || fail "worker.env is $(stat -c '%a %U %G' "$worker_env")"
check "the worker's service is enabled" systemctl is-enabled --quiet "$worker"
if [ "$asks" = yes ]; then
  [ "$ran" = yes ] || fail "install-worker.sh failed"
  code=$(echo "$said" | sed -n 's/^This machine asked to join. Its code is \([2-9A-Z]\{4\}\)\.$/\1/p')
  [ -n "$code" ] && pass "it showed the code the worker was given: $code" || fail "it showed no code"
  refute "the worker has no key until it is approved" test -e "$worker_dir/key"
else
  # This build's worker can't ask yet: it stops for want of a key, which is
  # given below.
  echo "skip: this build's worker needs a key to start, so no code is shown"
  [ "$ran" = no ] && pass "install-worker.sh said the worker had not asked" || fail "install-worker.sh said it worked"
fi
[ "$(stat -c '%a %U %G' "$worker_dir")" = '700 watchmymedia-worker watchmymedia-worker' ] \
  && pass "$worker_dir is the worker's alone (700)" || fail "$worker_dir is $(stat -c '%a %U %G' "$worker_dir")"
refute "no server was installed" test -e /usr/lib/systemd/system/$unit

step "Given a workers key instead, it joins; run again, the script changes nothing"
printf 'WATCHMYMEDIA_WORKER_KEY=%s\n' "$workers_key" >> "$worker_env"
since=$(date '+%Y-%m-%d %H:%M:%S')
systemctl restart "$worker"
said=$(WMM_DOWNLOADS=http://127.0.0.1:27599 WMM_INSTALL_WAIT=60 sh /smoke/install-worker.sh 2>&1) \
  || { echo "$said"; fail "install-worker.sh failed the second time"; }
echo "$said" | tail -n 3
echo "$said" | grep -q 'installed already' && pass "it found the worker installed" || fail "it installed the worker again"
echo "$said" | grep -q "Added WatchMyMedia's" && fail "it added the entry again" || pass "it left the entry alone"
echo "$said" | grep -q 'has joined its server' && pass "it said the worker has joined" || fail "it did not say the worker joined"
journalctl -u wmm-throwaway --since "$since" --no-pager 2>/dev/null | grep -q 'worker joined' \
  && pass "the throwaway server says the worker joined" || fail "the throwaway server saw no worker join"
worker_pid=$(systemctl show -p MainPID --value "$worker")
[ "$(stat -c %U "/proc/$worker_pid")" = watchmymedia-worker ] && pass "the worker runs as watchmymedia-worker" \
  || fail "the worker runs as $(stat -c %U "/proc/$worker_pid")"
groups=" $(sed -n 's/^Groups:[[:space:]]*//p' "/proc/$worker_pid/status") "
for group in render video; do
  gid=$(getent group "$group" | cut -d: -f3)
  case "$groups" in
    *" $gid "*) pass "the worker is in $group" ;;
    *) fail "the worker is not in $group (groups:$groups)" ;;
  esac
done
[ "$(readlink "/proc/$worker_pid/exe")" = /usr/lib/watchmymedia/watchmymedia ] && pass "it is the packaged program" \
  || fail "it runs $(readlink "/proc/$worker_pid/exe")"
tr '\0' '\n' < "/proc/$worker_pid/environ" | grep -qx "WATCHMYMEDIA_INSTALL=$kind" && pass "WATCHMYMEDIA_INSTALL=$kind" \
  || fail "the worker lacks WATCHMYMEDIA_INSTALL=$kind"

step "The server's package can't be installed beside the worker's"
said=$(install_alone "$current" 2>&1) && { echo "$said"; fail "the server's package installed beside the worker's"; }
echo "$said" | grep -i 'conflict' | head -n 3
pass "the package manager refused it"
refute "the server's package is not installed" installed watchmymedia
check "the worker is still running" systemctl is-active --quiet "$worker"

step "Remove the worker"
remove watchmymedia-worker
refute "the worker is stopped" systemctl is-active --quiet "$worker"
refute "and not enabled" test -e "/etc/systemd/system/multi-user.target.wants/$worker"
refute "nothing of it is running" server_running
if [ "$kind" = deb ]; then
  check "its settings were kept" grep -qx "WATCHMYMEDIA_WORKER_KEY=$workers_key" "$worker_env"
else
  check "its changed settings were kept as worker.env.rpmsave" grep -qx "WATCHMYMEDIA_WORKER_KEY=$workers_key" "$worker_env.rpmsave"
fi
check "and its folder" test -d "$worker_dir"
if [ "$kind" = deb ]; then
  step "Purge the worker"
  said=$(apt-get purge -y watchmymedia-worker 2>&1) || { echo "$said"; fail "apt-get purge"; }
  refute "its folder is gone" test -e "$worker_dir"
  refute "and its settings" test -e /etc/watchmymedia
  refute "and the repository entry" test -e "$apt_entry" -o -e "$apt_entry.dpkg-remove"
fi

echo
echo "All checks passed."
