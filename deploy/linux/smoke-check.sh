#!/bin/sh
# shellcheck disable=SC2015 # pass only prints and fail exits, so each
# `test && pass || fail` here is an if-then-else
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
# shows what the worker says, asking a throwaway server to join. Its update
# unit then takes it down to the older version and back, as update.json
# asks. The first failure stops the run, since every later step builds on
# the one before.
#
#   smoke-check.sh deb|rpm OLDER CURRENT SIGNERS_KEY REPOSITORY_KEY WORKER OLDER_WORKER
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
  kind=$1 older=$2 current=$3 key=$4 repository_key=$5 worker_package=$6 older_worker_package=$7
fi
unit=watchmymedia.service
worker=watchmymedia-worker.service
updates=watchmymedia-worker-update
# The worker's settings in the server's package, and in its own.
worker_env=/etc/watchmymedia/worker.env
worker_settings=/etc/watchmymedia-worker/worker.env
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
  check "and so is its update path unit" test -L "/etc/systemd/system/multi-user.target.wants/$updates.path"
  refute "the server's is not there" test -e /usr/lib/systemd/system/$unit
  in_groups watchmymedia-worker watchmymedia-worker render
  case " $(id -nG watchmymedia-worker) " in
    *" video "*) fail "watchmymedia-worker is in video" ;;
    *) pass "and not in video" ;;
  esac
  [ "$(stat -c '%a %U %G' "$worker_settings")" = '640 root watchmymedia-worker' ] && pass "only root and the worker read $worker_settings" \
    || fail "worker.env is $(stat -c '%a %U %G' "$worker_settings")"
  remove watchmymedia-worker >/dev/null 2>&1 || fail "the worker's removal failed without systemd"
  refute "a removal takes the worker's service away again" test -e "/etc/systemd/system/multi-user.target.wants/$worker"
  refute "and its update path unit" test -e "/etc/systemd/system/multi-user.target.wants/$updates.path"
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
  # shellcheck disable=SC2016 # the stand-in's own $0 and $*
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
# Its own account, as in the worker's package, never the server's.
[ "$(stat -c %U "/proc/$worker_pid")" = watchmymedia-worker ] && pass "the worker runs as watchmymedia-worker" \
  || fail "the worker runs as $(stat -c %U "/proc/$worker_pid")"
groups=" $(sed -n 's/^Groups:[[:space:]]*//p' "/proc/$worker_pid/status") "
render_gid=$(getent group render | cut -d: -f3) video_gid=$(getent group video | cut -d: -f3)
case "$groups" in
  *" $render_gid "*) pass "the worker is in render" ;;
  *) fail "the worker is not in render (groups:$groups)" ;;
esac
case "$groups" in
  *" $video_gid "*) fail "the worker is in video (groups:$groups)" ;;
  *) pass "and not in video" ;;
esac
[ "$(stat -c '%a %U %G' "$worker_dir")" = '700 watchmymedia-worker watchmymedia-worker' ] \
  && pass "$worker_dir is the worker's alone (700)" || fail "$worker_dir is $(stat -c '%a %U %G' "$worker_dir")"
journalctl --no-pager 2>/dev/null | grep -q "$workers_key" && fail "the workers key is in the journal" || pass "the workers key is in no log"

step "Update to the current build"
# As a package from before the folders were closed made them: open to all.
# The update has to close them.
chmod 755 "$data" "$cache"
check "before the update, another local user can list $data" runuser -u nobody -- ls "$data"
# And the worker's folder as a package from before the worker had an
# account of its own left it: the server's. The worker's restart gives it
# to the worker's account (systemd's StateDirectory).
chown -R watchmymedia:watchmymedia "$worker_dir"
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
left=$(find "$worker_dir" ! -user watchmymedia-worker 2>/dev/null | head -n 3)
[ -z "$left" ] && pass "what the server's account owned in $worker_dir is the worker's account's now" \
  || fail "$worker_dir still holds the server's account's files: $left"
[ "$(server_id)" = "$id" ] && pass "it is the same server: the data was kept" || fail "the server has a new id"
check "the config was kept (the server still listens on $port)" grep -qx 'port: 27590' "$config"
refute "no second copy of the config was left" test -e "$config.rpmnew" -o -e "$config.dpkg-dist" -o -e "$config.dpkg-new"
check_repository
if [ "$kind" = deb ]; then
  check "the firewall profile for ufw is there" test -f /etc/ufw/applications.d/watchmymedia
fi
check "the firewalld service definition is there" test -f /usr/lib/firewalld/services/watchmymedia.xml

# The worker in the server's package runs as an account of its own, which
# can't read the server's database, settings and cache, and its unit hides
# them as well: what a server elsewhere has it run must not reach them. It
# joined above with the key in worker.env, which is in the hidden
# /etc/watchmymedia: systemd reads that file first.
step "The server's worker can't read the server's files"
for path in "$data" "$cache" /etc/watchmymedia; do
  check "the server's account reads $path" runuser -u watchmymedia -- ls "$path"
done
check "and its config" runuser -u watchmymedia -- cat "$config"
for path in "$data" "$cache"; do
  refute "the worker's account doesn't read $path" runuser -u watchmymedia-worker -- ls "$path"
done
refute "nor the server's config" runuser -u watchmymedia-worker -- cat "$config"
sed -e '/^ExecStart=/d' -e '/^Restart/d' -e '/^\[Install\]/,$d' "/usr/lib/systemd/system/$worker" \
  > /run/systemd/system/wmm-sandbox-check.service
cat >> /run/systemd/system/wmm-sandbox-check.service <<EOF
Type=oneshot
ExecStart=/bin/sh -c 'for path in $data $cache /etc/watchmymedia; do if ls \$path; then echo "read \$path"; exit 1; fi; done; if cat $config; then exit 1; fi'
EOF
systemctl daemon-reload
if systemctl start wmm-sandbox-check.service; then
  pass "the worker's unit reads none of $data, $cache, /etc/watchmymedia or $config"
else
  journalctl -u wmm-sandbox-check --no-pager | tail -n 20
  fail "the worker's unit read the server's files"
fi
# Nor through the running server's /proc entries, which reach its files
# from its own mounts, whatever the worker's unit hides: its root, its open
# files, its environment, or a signal. The probe says each route it
# reaches, one word a line, and then that it is done, into a file systemd
# opens for it; a copy of the unit run as the server's account must reach
# every one, so each route is shown to be one the probe would see. It runs
# by sh, since the container's /run allows no programs to run from it.
cat > /run/wmm-proc-probe.sh <<'EOF'
pid=$1 config=$2 data=$3
head -c 1 "/proc/$pid/root$config" >/dev/null 2>&1 && echo root-config
head -c 1 "/proc/$pid/root$data/watchmymedia.db" >/dev/null 2>&1 && echo root-database
head -c 1 "/proc/$pid/environ" >/dev/null 2>&1 && echo environ
[ -n "$(ls "/proc/$pid/fd" 2>/dev/null)" ] && echo fd-list
for fd in "/proc/$pid/fd/"*; do
  case "$(readlink "$fd" 2>/dev/null)" in
    *.db) if head -c 1 "$fd" >/dev/null 2>&1; then echo fd-database; break; fi ;;
  esac
done
kill -0 "$pid" 2>/dev/null && echo signal
echo done
EOF
chmod 644 /run/wmm-proc-probe.sh
every='root-config root-database environ fd-list fd-database signal done'
oneline() { tr '\n' ' ' | sed 's/ $//'; }
# probed ACCOUNT: the routes the unit's copy run as ACCOUNT reached, on one
# line. A start that fails mustn't end the script: set -e holds in a
# command substitution too.
probed() {
  rm -f "/run/wmm-proc-$1.out"
  systemctl start "wmm-proc-$1.service" >/dev/null 2>&1 || true
  if [ -e "/run/wmm-proc-$1.out" ]; then oneline < "/run/wmm-proc-$1.out"; fi
}
server_pid=$(main_pid)
for account in watchmymedia-worker watchmymedia; do
  sed -e '/^ExecStart=/d' -e '/^Restart/d' -e '/^\[Install\]/,$d' -e "s/^User=.*/User=$account/" \
    -e "s/^Group=.*/Group=$account/" "/usr/lib/systemd/system/$worker" > "/run/systemd/system/wmm-proc-$account.service"
  printf 'Type=oneshot\nStandardOutput=file:/run/wmm-proc-%s.out\nStandardError=journal\nExecStart=/bin/sh /run/wmm-proc-probe.sh %s %s %s\n' \
    "$account" "$server_pid" "$config" "$data" >> "/run/systemd/system/wmm-proc-$account.service"
done
systemctl daemon-reload
reached=$(probed watchmymedia-worker)
if [ "$reached" = 'done' ]; then
  pass "the worker's unit reaches nothing of the server's through /proc/$server_pid"
else
  journalctl -u wmm-proc-watchmymedia-worker --no-pager | tail -n 20
  fail "the worker's unit reached the server's through /proc, or the probe didn't run (it said: $reached)"
fi
reached=$(runuser -u watchmymedia-worker -- /bin/sh /run/wmm-proc-probe.sh "$server_pid" "$config" "$data" 2>&1 | oneline)
if [ "$reached" = 'done' ]; then
  pass "nor does the worker's account outside it"
else
  fail "the worker's account reached the server's through /proc, or the probe didn't run (it said: $reached)"
fi
reached=$(probed watchmymedia)
if [ "$reached" = "$every" ]; then
  pass "run as the server's account, the same unit reaches it by every route: $every"
else
  journalctl -u wmm-proc-watchmymedia --no-pager | tail -n 20
  fail "run as the server's account, the probe reached only: $reached (of $every), so it proves nothing of the rest"
fi
rm -f /run/systemd/system/wmm-proc-watchmymedia-worker.service /run/systemd/system/wmm-proc-watchmymedia.service \
  /run/systemd/system/wmm-sandbox-check.service /run/wmm-proc-probe.sh /run/wmm-proc-*.out
systemctl daemon-reload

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

  # One transaction installs the worker's package and then removes the
  # server's: the worker's install starts the worker before the server's
  # removal runs, which must leave the worker's service alone.
  step "dnf swap from the server to the worker leaves the worker on"
  # WatchMyMedia's own repository isn't there to be read in this test.
  dnf swap -y --disablerepo='*' watchmymedia "$worker_package" >/tmp/wmm-swap.log 2>&1 \
    || { cat /tmp/wmm-swap.log; fail "dnf swap"; }
  check "the swap installed the worker's package" installed watchmymedia-worker
  refute "and removed the server's" installed watchmymedia
  check "the worker's service is enabled" systemctl is-enabled --quiet watchmymedia-worker.service
  state=$(systemctl show -p ActiveState --value watchmymedia-worker.service)
  case $state in
    active | activating) pass "and started ($state)" ;;
    *) systemctl status --no-pager watchmymedia-worker.service || true; fail "the worker's service is $state" ;;
  esac
  check "its update path unit is on" systemctl is-active --quiet watchmymedia-worker-update.path
  rpm -e watchmymedia-worker
fi

if [ "$kind" = deb ]; then
  # Both packages carry the apt entry, a config file dpkg puts back only on
  # a first install. Removed, each sets it aside, and the other installed
  # in its place takes it back. One purged while the other's settings are
  # still there must leave it for that one, and an install that finds it
  # gone puts its own copy there.
  step "The apt entry outlives each package being removed and purged in turn"
  stock=/usr/share/watchmymedia/watchmymedia.sources
  dpkg_quiet() { dpkg "$@" </dev/null >/tmp/wmm-dpkg.log 2>&1 || { cat /tmp/wmm-dpkg.log; fail "dpkg $*"; }; }
  dpkg_quiet -i "$worker_package"
  dpkg_quiet -r watchmymedia-worker
  check "the worker's removal set the entry aside" test -e "$apt_entry.dpkg-remove"
  refute "and took it out of apt's lists" test -e "$apt_entry"
  dpkg_quiet -i "$current"
  check "the server, installed in its place, took it back" cmp -s "$stock" "$apt_entry"
  dpkg_quiet -r watchmymedia
  # As the packages before this one brought it, which named the key by its
  # path alone: set aside as it came, the package's own takes its place.
  printf '%s\n' "# WatchMyMedia's apt repository, added by the watchmymedia package so that" \
    "# updates arrive with the system's other updates." \
    '# To stop using it, add a line "Enabled: no" below; updates keep the change.' \
    'Types: deb' 'URIs: https://downloads.watchmy.media/apt' 'Suites: stable' 'Components: main' \
    'Architectures: amd64 arm64' 'Signed-By: /usr/share/keyrings/watchmymedia-archive-keyring.gpg' > "$apt_entry.dpkg-remove"
  dpkg_quiet --purge watchmymedia-worker
  check "purging the worker's leftovers kept the entry the server's will take back" test -e "$apt_entry.dpkg-remove"
  dpkg_quiet -i "$current"
  check "the server installed again has the entry, its own and not an older one" cmp -s "$stock" "$apt_entry"
  check "which names the key by its fingerprint" grep -Eq '^Signed-By: [^ ]+ [0-9A-F]{40}' "$apt_entry"
  refute "with nothing set beside it" test -e "$apt_entry.dpkg-remove" -o -e "$apt_entry.dpkg-dist" -o -e "$apt_entry.dpkg-new"
  # The other way round, and with the set-aside entry gone, as the packages
  # before this one purged it: dpkg won't put the entry back, its copy does.
  dpkg_quiet -r watchmymedia
  dpkg_quiet -i "$worker_package"
  dpkg_quiet -r watchmymedia-worker
  dpkg_quiet --purge watchmymedia
  check "purging the server's leftovers kept the entry the worker's will take back" test -e "$apt_entry.dpkg-remove"
  rm -f "$apt_entry.dpkg-remove"
  dpkg_quiet -i "$worker_package"
  grep -q "Added WatchMyMedia's apt repository again" /tmp/wmm-dpkg.log && pass "the worker put its own copy back, and said so" \
    || { cat /tmp/wmm-dpkg.log; fail "the worker's install did not put the entry back"; }
  check "the worker installed again has the entry" cmp -s "$stock" "$apt_entry"
  # Deleted, it stays deleted through an update, as a config file does.
  rm -f "$apt_entry"
  dpkg_quiet -i "$worker_package"
  refute "the worker updated in place leaves the entry someone deleted deleted" test -e "$apt_entry"
  # A person's own entry for the repository, which apt refuses beside the
  # package's when their Signed-By differ: the package's stays out.
  dpkg_quiet -r watchmymedia-worker
  printf 'deb [signed-by=/etc/apt/keyrings/theirs.gpg] https://downloads.watchmy.media/apt stable main\n' \
    > /etc/apt/sources.list.d/theirs.list
  dpkg_quiet -i "$worker_package"
  refute "installed again beside a person's own entry for the repository, it adds none" test -e "$apt_entry"
  grep -q "is in /etc/apt/sources.list.d/theirs.list, so $apt_entry is not put back" /tmp/wmm-dpkg.log \
    && pass "and says why" || { cat /tmp/wmm-dpkg.log; fail "the install did not say why it added no entry"; }
  rm -f /etc/apt/sources.list.d/theirs.list
  dpkg_quiet --purge watchmymedia-worker
  refute "purged with no package left, the entry is gone" test -e "$apt_entry" -o -e "$apt_entry.dpkg-remove"
  refute "and the key" test -e "$apt_key"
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
# repositories' key, and install-worker.sh is told its fingerprint; the
# worker's .rpm files are signed by the packages' throwaway key, which rpm
# was given above, as a release's are by the real one. It has both
# versions of the worker, for the update unit to move between, and the
# newer of two versions of a stand-in for the machine's other packages.
repo=/srv/wmm-repo
other_older=$(ls /smoke/other/wmm-smoke-other[-_]1.0.0[-_]*."$kind")
other_newer=$(ls /smoke/other/wmm-smoke-other[-_]2.0.0[-_]*."$kind")
gnupg=$(mktemp -d)
sign() { gpg --homedir "$gnupg" --batch --quiet --pinentry-mode loopback --passphrase '' "$@"; }
sign --quick-generate-key 'WatchMyMedia stand-in repository <repository@example.invalid>' ed25519 sign never
fingerprint=$(sign --list-keys --with-colons | awk -F: '$1 == "fpr" { print $10; exit }')
if [ "$kind" = deb ]; then
  arch=$(dpkg --print-architecture)
  mkdir -p "$repo/apt/pool" "$repo/apt/dists/stable/main/binary-$arch"
  cp "$worker_package" "$older_worker_package" "$other_newer" "$repo/apt/pool/"
  (cd "$repo/apt" && apt-ftparchive packages pool > "dists/stable/main/binary-$arch/Packages")
  apt-ftparchive -o APT::FTPArchive::Release::Suite=stable -o APT::FTPArchive::Release::Components=main \
    -o APT::FTPArchive::Release::Architectures="$arch" release "$repo/apt/dists/stable" > "$repo/apt/Release"
  mv "$repo/apt/Release" "$repo/apt/dists/stable/Release"
  sign --clearsign -o "$repo/apt/dists/stable/InRelease" "$repo/apt/dists/stable/Release"
  sign --export > "$repo/apt/watchmymedia-archive-keyring.gpg"
else
  arch=$(uname -m)
  mkdir -p "$repo/rpm/$arch"
  cp "$worker_package" "$older_worker_package" "$other_newer" "$repo/rpm/$arch/"
  createrepo_c --quiet "$repo/rpm/$arch"
  sign --detach-sign --armor "$repo/rpm/$arch/repodata/repomd.xml"
  sign --export --armor > "$repo/rpm/RPM-GPG-KEY-watchmymedia"
fi
systemd-run --quiet --unit wmm-repo python3 -m http.server 27599 --bind 127.0.0.1 --directory "$repo"
tries=0
until curl -fsS -o /dev/null http://127.0.0.1:27599/; do
  tries=$((tries + 1)); [ "$tries" -lt 30 ] || fail "the stand-in repository did not answer"; sleep 1
done
pass "the stand-in repository answers"
refute "no repository entry is left from the server's package" \
  test -e "$apt_entry" -o -e "$apt_key" -o -e "$dnf_entry" -o -e "$dnf_key"
# What the server's package left in /etc/watchmymedia (on Fedora its changed
# worker.env, with a workers key, as .rpmsave) stays the server's: the
# worker's package has settings of its own. The worker's folder went with
# the server's package, on both families.
refute "the worker's folder went with the server's package" test -e "$worker_dir"

step "install-worker.sh runs as root, and says so to anyone else"
useradd --create-home wmm-admin
said=$(runuser -u wmm-admin -- sh -c "cat /smoke/install-worker.sh | sh -s -- --server 127.0.0.1:$throwaway_port" 2>&1) \
  && { echo "$said"; fail "install-worker.sh ran as another user"; }
echo "$said"
echo "$said" | grep -qx "install-worker: run it as root, with sudo: curl --proto '=https' -fsSL https://downloads.watchmy.media/worker | sudo sh -s -- --server http://127.0.0.1:$throwaway_port" \
  && pass "it said, in one line, to run it with sudo" || fail "it did not say to run it with sudo"
refute "and installed nothing" installed watchmymedia-worker

# As the server's Add a worker gives it, piped into sh as root, but with the
# server's address alone: this build's worker may not take the ID too.
step "install-worker.sh installs the worker from the repository"
# Whether this build's worker asks to join, or needs a key to start: asked
# of a server that isn't there, so that it leaves the throwaway no request.
if WATCHMYMEDIA_WORKER_SERVER=http://127.0.0.1:9 WATCHMYMEDIA_WORKER_DIR="$(mktemp -d)" WATCHMYMEDIA_WORKER_HEALTH=off \
  timeout 10 /opt/wmm-throwaway/watchmymedia worker 2>&1 | grep -q "must give the server's workers key"; then
  asks=no
else
  asks=yes
fi
# shellcheck disable=SC2002 # piped into sh, as the server's command pipes it
said=$(cat /smoke/install-worker.sh | WMM_DOWNLOADS=http://127.0.0.1:27599 WMM_KEY_FINGERPRINT="$fingerprint" \
  WMM_INSTALL_WAIT=30 sh -s -- --server "127.0.0.1:$throwaway_port" 2>&1) && ran=yes || ran=no
echo "$said" | tail -n 8
check "the worker's package is installed" installed watchmymedia-worker
echo "$said" | grep -q "Added WatchMyMedia's" && pass "it added the repository's entry" || fail "it did not add the entry"
if [ "$kind" = deb ]; then
  check "the entry is the stand-in's" grep -qx 'URIs: http://127.0.0.1:27599/apt' "$apt_entry"
  check "and names its key by fingerprint" grep -qx "Signed-By: $apt_key $fingerprint" "$apt_entry"
  # The package's own entry names the real repository, so dpkg set it
  # beside this one; without --force-confold it would have asked, with no
  # one to answer. Where the two are the same, as for the real repository,
  # it sets nothing beside it (install_worker_test.py checks they are).
  check "the package's own entry was set beside it, with no question asked" test -e "$apt_entry.dpkg-dist"
else
  # shellcheck disable=SC2016 # dnf's own $basearch
  check "the entry is the stand-in's" grep -qx 'baseurl=http://127.0.0.1:27599/rpm/$basearch' "$dnf_entry"
fi
check "worker.env names the server" grep -qx "WATCHMYMEDIA_WORKER_SERVER=http://127.0.0.1:$throwaway_port" "$worker_settings"
refute "and has nothing the server's package left" grep -q '^WATCHMYMEDIA_WORKER_KEY' "$worker_settings"
[ "$(stat -c '%a %U %G' "$worker_settings")" = '640 root watchmymedia-worker' ] && pass "and only root and the worker read it" \
  || fail "worker.env is $(stat -c '%a %U %G' "$worker_settings")"
check "the worker's service is enabled" systemctl is-enabled --quiet "$worker"
check "its update path unit is enabled" systemctl is-enabled --quiet "$updates.path"
check "and watching" systemctl is-active --quiet "$updates.path"
if [ "$asks" = yes ]; then
  [ "$ran" = yes ] || fail "install-worker.sh failed"
  code=$(echo "$said" | sed -n 's/^Asking to join as .*\. Code: \([2-9A-Z]\{4\}\)$/\1/p')
  [ -n "$code" ] && pass "it showed the code the worker was given: $code" || fail "it showed no code"
  echo "$said" | grep -qx 'Approve it on .*, in Settings > Transcoding\.' && pass "and where to approve it" \
    || fail "it did not say where to approve the code"
  # The worker made the machine's own key to ask with.
  [ "$(stat -c '%a %U' "$worker_dir/key")" = '600 watchmymedia-worker' ] && pass "the machine's key is the worker's alone (600)" \
    || fail "the machine's key is $(stat -c '%a %U' "$worker_dir/key" 2>&1)"
else
  # This build's worker can't ask yet: it stops for want of a key, which is
  # given below. Nor has it a control address to say how it is, so the
  # script, which reads only that, says nothing of it.
  echo "skip: this build's worker needs a key to start and has no status to read, so no code is shown"
  [ "$ran" = no ] && pass "install-worker.sh said the worker had not asked" || fail "install-worker.sh said it worked"
fi
[ "$(stat -c '%a %U %G' "$worker_dir")" = '700 watchmymedia-worker watchmymedia-worker' ] \
  && pass "$worker_dir is the worker's alone (700)" || fail "$worker_dir is $(stat -c '%a %U %G' "$worker_dir")"
refute "no server was installed" test -e /usr/lib/systemd/system/$unit

step "Given a workers key instead, it joins; run again, the script changes nothing"
printf 'WATCHMYMEDIA_WORKER_KEY=%s\n' "$workers_key" >> "$worker_settings"
since=$(date '+%Y-%m-%d %H:%M:%S')
systemctl restart "$worker"
said=$(WMM_DOWNLOADS=http://127.0.0.1:27599 WMM_KEY_FINGERPRINT="$fingerprint" WMM_INSTALL_WAIT=60 sh /smoke/install-worker.sh 2>&1) \
  && ran=yes || ran=no
echo "$said" | tail -n 3
echo "$said" | grep -q 'installed already' && pass "it found the worker installed" || fail "it installed the worker again"
echo "$said" | grep -q "Added WatchMyMedia's" && fail "it added the entry again" || pass "it left the entry alone"
if [ "$asks" = yes ]; then
  [ "$ran" = yes ] || { echo "$said"; fail "install-worker.sh failed the second time"; }
  echo "$said" | grep -q 'has joined ' && pass "it said the worker has joined" || fail "it did not say the worker joined"
else
  echo "skip: this build's worker has no status to read, so the script can't say it joined"
fi
# The server's line reaches its journal a moment after the worker has
# been told, which can be after the script said so.
tries=0
until journalctl -u wmm-throwaway --since "$since" --no-pager 2>/dev/null | grep -q 'worker joined'; do
  tries=$((tries + 1)); [ "$tries" -lt 30 ] || fail "the throwaway server saw no worker join"; sleep 1
done
pass "the throwaway server says the worker joined"
worker_pid=$(systemctl show -p MainPID --value "$worker")
[ "$(stat -c %U "/proc/$worker_pid")" = watchmymedia-worker ] && pass "the worker runs as watchmymedia-worker" \
  || fail "the worker runs as $(stat -c %U "/proc/$worker_pid")"
groups=" $(sed -n 's/^Groups:[[:space:]]*//p' "/proc/$worker_pid/status") "
gid=$(getent group render | cut -d: -f3)
case "$groups" in
  *" $gid "*) pass "the worker is in render" ;;
  *) fail "the worker is not in render (groups:$groups)" ;;
esac
gid=$(getent group video | cut -d: -f3)
case "$groups" in
  *" $gid "*) fail "the worker is in video (groups:$groups)" ;;
  *) pass "and not in video, which owns cameras and displays" ;;
esac
[ "$(readlink "/proc/$worker_pid/exe")" = /usr/lib/watchmymedia/watchmymedia ] && pass "it is the packaged program" \
  || fail "it runs $(readlink "/proc/$worker_pid/exe")"
tr '\0' '\n' < "/proc/$worker_pid/environ" | grep -qx "WATCHMYMEDIA_INSTALL=$kind" && pass "WATCHMYMEDIA_INSTALL=$kind" \
  || fail "the worker lacks WATCHMYMEDIA_INSTALL=$kind"

step "The worker's sandbox"
# It joined above inside it. systemd itself finds nothing wrong in the
# units, and says how exposed each is (lower is better, out of 10).
said=$(systemd-analyze verify "/usr/lib/systemd/system/$worker" "/usr/lib/systemd/system/$updates.service" \
  "/usr/lib/systemd/system/$updates.path" 2>&1)
if echo "$said" | grep -q 'watchmymedia'; then
  echo "$said"
  fail "systemd-analyze verify found something in the worker's units"
fi
pass "systemd-analyze verify finds nothing in the worker's units"
for name in "$worker" "$updates.service"; do
  exposure=$(systemd-analyze security --no-pager "$name" 2>/dev/null | sed -n 's/^.*Overall exposure level for [^:]*: //p')
  [ -n "$exposure" ] || fail "systemd-analyze security said nothing of $name"
  echo "systemd-analyze security $name: $exposure"
done
exposure=$(systemd-analyze security --no-pager "$worker" | sed -n 's/^.*Overall exposure level for [^:]*: \([0-9]*\)\..*/\1/p')
[ "$exposure" -lt 3 ] && pass "the worker's exposure is under 3" || fail "the worker's exposure is $exposure or more"
# The GPU's devices are allowed by kind, char-nvidia* a pattern, which
# systemd matches against /proc/devices: here with /dev/null's kind, mem,
# as no GPU is here. A pattern for another kind doesn't open it, so the
# policy is enforced in this container and the first proves something.
systemd-run --quiet --wait --collect -p DevicePolicy=strict -p 'DeviceAllow=char-me* rw' sh -c 'echo > /dev/null' \
  && pass "a pattern of kinds allows a device of that kind" || fail "DeviceAllow=char-me* did not allow /dev/null"
systemd-run --quiet --wait --collect -p DevicePolicy=strict -p 'DeviceAllow=char-nvidia* rw' sh -c 'echo > /dev/null' \
  2>/dev/null && fail "the device policy isn't enforced here" || pass "and not one of another kind"
# ffmpeg converts in it: the worker's own unit, with ffmpeg in place of the
# worker, once.
sed -e 's|^ExecStart=.*|ExecStart=/usr/lib/watchmymedia/ffmpeg -hide_banner -loglevel error -f lavfi -i testsrc2=size=1280x720:rate=30:duration=2 -c:v libx264 -preset veryfast -f null -|' \
  -e 's|^Restart=.*|Type=oneshot|' -e '/^RestartSec=/d' -e '/^RestartPreventExitStatus=/d' -e '/^\[Install\]/,$d' \
  "/usr/lib/systemd/system/$worker" > /run/systemd/system/wmm-sandbox-check.service
systemctl daemon-reload
if systemctl start wmm-sandbox-check.service; then
  pass "ffmpeg converts as the worker, in its sandbox"
else
  journalctl -u wmm-sandbox-check --no-pager | tail -n 20
  fail "ffmpeg failed in the worker's sandbox"
fi
rm -f /run/systemd/system/wmm-sandbox-check.service
systemctl daemon-reload

step "Run again naming another server, the worker leaves the one it follows first"
# A worker with a key of its own leaves; one on a workers key alone leaves
# by stopping, which the server asks of it. This worker joined with the
# workers key, and has the key of its own it made as it first asked, if
# its build makes one: this build's doesn't, and is given a stand-in.
stand_in=no
if [ ! -e "$worker_dir/key" ]; then
  runuser -u watchmymedia-worker -- sh -c "umask 077 && echo stand-in > $worker_dir/key"
  stand_in=yes
fi
said=$(WMM_DOWNLOADS=http://127.0.0.1:27599 WMM_KEY_FINGERPRINT="$fingerprint" WMM_INSTALL_WAIT=2 \
  sh /smoke/install-worker.sh --server http://192.0.2.1:27587 2>&1) || true
echo "$said" | head -n 4
echo "$said" | grep -q "follows another server, and leaves it first" && pass "it said the worker leaves its server" \
  || fail "it did not have the worker leave its server"
check "worker.env names the new server" grep -qx 'WATCHMYMEDIA_WORKER_SERVER=http://192.0.2.1:27587' "$worker_settings"
if [ "$asks" = yes ]; then
  echo "$said" | grep -q '^This machine left ' && pass "and the worker left" || fail "the worker did not leave its server"
else
  echo "$said" | grep -q 'could not tell its server it is leaving' \
    && pass "this build's worker can't leave, and leave-worker said so" || fail "leave-worker said nothing of it"
fi
[ "$stand_in" = no ] || rm -f "$worker_dir/key"

step "Run again with an IPv6 address, the second time nothing restarts"
for run in 1 2; do
  [ "$run" = 2 ] && pid=$(systemctl show -p MainPID --value "$worker")
  WMM_DOWNLOADS=http://127.0.0.1:27599 WMM_KEY_FINGERPRINT="$fingerprint" WMM_INSTALL_WAIT=2 \
    sh /smoke/install-worker.sh --server "http://[::1]:$throwaway_port" >/dev/null 2>&1 || true
done
check "worker.env names it" grep -qxF "WATCHMYMEDIA_WORKER_SERVER=http://[::1]:$throwaway_port" "$worker_settings"
[ "$(systemctl show -p MainPID --value "$worker")" = "$pid" ] && pass "the second run restarted nothing" \
  || fail "the second run with the same IPv6 server restarted the worker"
WMM_DOWNLOADS=http://127.0.0.1:27599 WMM_KEY_FINGERPRINT="$fingerprint" WMM_INSTALL_WAIT=2 \
  sh /smoke/install-worker.sh --server "127.0.0.1:$throwaway_port" >/dev/null 2>&1 || true
check "and back to the throwaway server" grep -qx "WATCHMYMEDIA_WORKER_SERVER=http://127.0.0.1:$throwaway_port" "$worker_settings"

# The worker writes update.json when its server runs another version; here
# it is written as the worker would, with the worker stopped, so that it
# writes none of its own meanwhile. The packages carry the real
# repository's key, which the stand-in's lists aren't signed with, so the
# stand-in's goes back where install-worker.sh put it, as the real one
# would be.
step "The update unit installs the version update.json names, down and back up"
if [ "$kind" = deb ]; then
  sign --export > "$apt_key"
  older_worker=$(dpkg-deb -f "$older_worker_package" Version)
else
  sign --export --armor > "$dnf_key"
  older_worker=$(rpm -qp --qf '%{VERSION}' "$older_worker_package")
fi
current_worker=$(installed_version watchmymedia-worker)
[ "$older_worker" != "$current_worker" ] || fail "the two worker packages are both $current_worker"
# updated: the update unit's runs so far. idle: it isn't running; a
# oneshot service is activating, not active, while it runs.
updated() { journalctl -u "$updates.service" --no-pager -o cat 2>/dev/null \
  | grep -c "^update-worker: \\|^The worker is at\\|^Installing version\\|^The worker's server is on\\|^The worker moved" || true; }
idle() { case $(systemctl show -p ActiveState --value "$updates.service") in inactive | failed) return 0 ;; esac; return 1; }
# ask VERSION: writes update.json as the worker would, and waits for the
# update unit to have run on it.
tell() {
  runuser -u watchmymedia-worker -- sh -c "printf '{\"version\":\"%s\"}\n' '$1' > $worker_dir/update.json.new \
    && mv $worker_dir/update.json.new $worker_dir/update.json"
}
# settle: waits until the update unit has been idle three seconds running.
# A run the worker's own write started as it restarted ends first: a write
# in the moment such a run ends, after update-worker's last read of the
# file, is one its path unit doesn't see.
settle() {
  quiet=0 tries=0
  while [ "$quiet" -lt 3 ]; do
    if idle; then quiet=$((quiet + 1)); else quiet=0; fi
    tries=$((tries + 1))
    [ "$tries" -lt 120 ] || fail "the update unit was still running after two minutes"
    sleep 1
  done
}
ask() {
  settle
  before=$(updated)
  tell "$1"
  tries=0
  until [ "$(updated)" -gt "$before" ] && idle; do
    tries=$((tries + 1))
    [ "$tries" -lt 180 ] || fail "the update unit did not run within three minutes of update.json asking for $1"
    sleep 1
  done
}
# hold NAME FILE SECONDS: holds one of apt's locks, as the system's own
# updates do, in the unit wmm-lock-NAME. A lock of fcntl's, as apt's are:
# flock's doesn't meet them.
hold() {
  systemd-run --quiet --collect --unit "wmm-lock-$1" python3 -c 'import fcntl, sys, time
f = open(sys.argv[1], "w")
fcntl.lockf(f, fcntl.LOCK_EX)
time.sleep(int(sys.argv[2]))' "$2" "$3"
  sleep 1
}
# logged TEXT: how many lines of the update unit's say TEXT.
logged() { journalctl -u "$updates.service" --no-pager -o cat 2>/dev/null | grep -c "$1" || true; }
# updating: waits for the update unit to be running.
updating() {
  tries=0
  until [ "$(systemctl show -p ActiveState --value "$updates.service")" = activating ]; do
    tries=$((tries + 1)); [ "$tries" -lt 60 ] || fail "the update unit did not start"; sleep 1
  done
}
# later: as if fifteen minutes had passed since the update unit last moved
# the worker, which it does no more often.
later() { rm -f /var/lib/watchmymedia-worker-update/moved; }
# at VERSION WHAT: the worker's package is at VERSION.
at() {
  [ "$(installed_version watchmymedia-worker)" = "$1" ] && pass "$2" \
    || { journalctl -u "$updates.service" --no-pager | tail -n 20; fail "the worker is at $(installed_version watchmymedia-worker), not $1"; }
}
systemctl stop "$worker"
ask "v$older_worker"
at "$older_worker" "update.json asked for $older_worker, which is installed"
refute "the update left the stopped worker stopped" systemctl is-active --quiet "$worker"
# The repository holds several releases, so the system's own upgrades
# would take the worker past its server: the package's apt pin or dnf
# override leaves it to the update unit. WatchMyMedia's repository alone,
# so the test waits on no mirror; neither depends on which are read.
case "$kind" in
  deb) dpkg -i "$other_older" >/dev/null ;;
  rpm) rpm -i "$other_older" ;;
esac || fail "the stand-in for the machine's other packages did not install"
if [ "$kind" = deb ]; then
  # An admin's pin on the whole repository, at any priority, doesn't reach
  # the worker: its own records come first.
  for priority in 1001 1100 32767; do
    printf '%s\n' 'Package: *' 'Pin: release o=WatchMyMedia' "Pin-Priority: $priority" > /etc/apt/preferences.d/00-wmm-admin
    said=$(env DEBIAN_FRONTEND=noninteractive apt-get dist-upgrade -y \
      -o Dir::Etc::SourceList=sources.list.d/watchmymedia.sources -o Dir::Etc::SourceParts=- 2>&1) \
      || { echo "$said"; fail "apt-get dist-upgrade"; }
    at "$older_worker" "with an admin's pin on the repository at $priority, apt-get dist-upgrade leaves the worker"
  done
  rm -f /etc/apt/preferences.d/00-wmm-admin
  dpkg -i "$other_older" >/dev/null || fail "the stand-in for the machine's other packages did not install again"
  said=$(env DEBIAN_FRONTEND=noninteractive apt-get upgrade -y -o Dir::Etc::SourceList=sources.list.d/watchmymedia.sources \
    -o Dir::Etc::SourceParts=- 2>&1) || { echo "$said"; fail "apt-get upgrade"; }
  check "the worker's package pins its own version" grep -qx "Pin: version $older_worker" /etc/apt/preferences.d/watchmymedia-worker.pref
else
  # Another repository with the worker in it, at the version after: the
  # package's override holds for every repository, not WatchMyMedia's alone.
  mkdir -p /srv/wmm-second
  cp "$worker_package" /srv/wmm-second/
  createrepo_c --quiet /srv/wmm-second
  printf '%s\n' '[wmm-second]' 'name=Another repository' 'baseurl=file:///srv/wmm-second' 'enabled=1' 'gpgcheck=0' \
    > /etc/yum.repos.d/wmm-second.repo
  said=$(dnf upgrade -y --disablerepo='*' --enablerepo=watchmymedia --enablerepo=wmm-second 2>&1) \
    || { echo "$said"; fail "dnf upgrade"; }
  check "the worker's package hides every repository's versions of it from dnf" \
    grep -qx 'excludepkgs=watchmymedia-worker' /etc/dnf/repos.override.d/50-watchmymedia-worker.repo
  rm -rf /etc/yum.repos.d/wmm-second.repo /srv/wmm-second
fi
at "$older_worker" "a system upgrade leaves the worker at $older_worker"
[ "$(installed_version wmm-smoke-other)" = 2.0.0 ] && pass "and upgrades the machine's other packages" \
  || { echo "$said"; fail "the system upgrade left the stand-in at $(installed_version wmm-smoke-other)"; }
if [ "$kind" = deb ]; then
  said=$(env DEBIAN_FRONTEND=noninteractive apt-get install -y watchmymedia-worker 2>&1) || { echo "$said"; fail "apt-get install"; }
else
  said=$(dnf install -y --disablerepo='*' --enablerepo=watchmymedia watchmymedia-worker 2>&1) || { echo "$said"; fail "dnf install"; }
fi
at "$older_worker" "and installing the worker by name moves it neither"
[ "$(stat -c '%a %U' /var/lib/watchmymedia-worker-update)" = '700 root' ] \
  && pass "what the update unit keeps is root's alone" || fail "/var/lib/watchmymedia-worker-update is $(stat -c '%a %U' /var/lib/watchmymedia-worker-update)"
ask "v$current_worker"
at "$older_worker" "a second move within fifteen minutes waits"
journalctl -u "$updates.service" --no-pager | grep -q "version $current_worker is installed in 15 minutes" \
  && pass "and the unit says when" || fail "the update unit did not say when it moves the worker"
check "and sets up that try" systemctl is-active --quiet "$updates-retry.timer"
later
# Another repository that can't be read, which a dnf reading every one
# would stop at: the update unit reads WatchMyMedia's alone.
if [ "$kind" = rpm ]; then
  printf '%s\n' '[wmm-broken]' 'name=A repository that is down' 'baseurl=http://127.0.0.1:9/' 'enabled=1' \
    'gpgcheck=0' 'skip_if_unavailable=0' > /etc/yum.repos.d/wmm-broken.repo
  refute "dnf can't read that repository" dnf makecache --disablerepo='*' --enablerepo=wmm-broken
fi
ask "v$current_worker"
at "$current_worker" "and back up to $current_worker"
rm -f /etc/yum.repos.d/wmm-broken.repo
refute "which the later try isn't needed for" systemctl is-active --quiet "$updates-retry.timer"
if [ "$kind" = rpm ]; then
  # Turned off the dnf5 way, in dnf config-manager's own file, which the
  # entry doesn't show: --repo would turn it on for the update's command.
  later
  printf '%s\n' '[watchmymedia]' 'enabled=0' > /etc/dnf/repos.override.d/99-config_manager.repo
  ask "v$older_worker"
  at "$current_worker" "with the repository turned off by dnf config-manager's file, the update installs nothing"
  journalctl -u "$updates.service" --no-pager | grep -q "turned off for dnf" && pass "and the unit says so" \
    || fail "the update unit did not say the repository is off"
  rm -f /etc/dnf/repos.override.d/99-config_manager.repo
  systemctl stop "$updates-retry.timer"
fi
ask v3.2.3
at "$current_worker" "a version from before the floor installs nothing"
journalctl -u "$updates.service" --no-pager | grep -q "older than any version this machine's worker moves to (3.3.0 and later)" \
  && pass "and the unit says why" || fail "the update unit did not refuse a version before the floor"
ask "v$current_worker"
journalctl -u "$updates.service" --no-pager | grep -q "at its server's version, $current_worker" \
  && pass "the version installed already installs nothing" || fail "the update unit did not say the worker is at its version"
if [ "$kind" = deb ]; then
  # dpkg cut off midway leaves the package unpacked, not configured, and
  # every apt install refuses until it is finished.
  later
  dpkg --unpack "$older_worker_package" >/dev/null 2>&1 || fail "dpkg --unpack"
  dpkg-query -W -f='${Status}' watchmymedia-worker | grep -q ' unpacked$' && pass "dpkg left the worker unpacked" \
    || fail "dpkg left the worker $(dpkg-query -W -f='${Status}' watchmymedia-worker)"
  ask "v$current_worker"
  at "$current_worker" "the update unit finished dpkg's work, then installed $current_worker"
  [ -z "$(dpkg --audit)" ] && pass "and dpkg has nothing left to finish" || fail "dpkg --audit: $(dpkg --audit)"
  # The lists' lock held, as while the system's own updates read theirs:
  # apt-get update doesn't wait for it, so the unit fails, and tries
  # again in 5 minutes, not an hour.
  later
  hold lists /var/lib/apt/lists/lock 60
  tried=$(logged "This is tried again in 5 minutes")
  ask "v$older_worker"
  at "$current_worker" "with apt's lists locked, the update changes nothing"
  check "and fails" systemctl is-failed --quiet "$updates.service"
  [ "$(logged "This is tried again in 5 minutes")" -gt "$tried" ] && pass "and is tried again in 5 minutes" \
    || fail "the update unit did not try again in 5 minutes"
  check "by a later try" systemctl is-active --quiet "$updates-retry.timer"
  systemctl stop wmm-lock-lists
  # apt's own lock held: the unit waits for it, then installs.
  hold frontend /var/lib/dpkg/lock-frontend 15
  before=$(updated)
  tell "v$older_worker"
  updating
  sleep 5
  check "with apt's lock held, the update waits" systemctl is-active --quiet wmm-lock-frontend
  [ "$(systemctl show -p ActiveState --value "$updates.service")" = activating ] && pass "and is still running" \
    || fail "the update unit stopped waiting for apt's lock"
  at "$current_worker" "and has installed nothing yet"
  tries=0
  until [ "$(updated)" -gt "$before" ] && idle; do
    tries=$((tries + 1)); [ "$tries" -lt 180 ] || fail "the update unit did not finish after apt's lock was let go"; sleep 1
  done
  at "$older_worker" "then installs $older_worker once the lock is let go"
  refute "and needs no later try" systemctl is-active --quiet "$updates-retry.timer"
  later
  ask "v$current_worker"
  at "$current_worker" "and back to $current_worker"
  # Stopped while it waits, as when its 30 minutes run out, the update is
  # tried again later: nothing else would start it.
  later
  hold frontend /var/lib/dpkg/lock-frontend 60
  tell "v$older_worker"
  updating
  sleep 2
  systemctl stop "$updates.service"
  check "an update stopped before it was done sets up a later try" systemctl is-active --quiet "$updates-retry.timer"
  [ "$(logged "the update was stopped before it was done")" -gt 0 ] && pass "and says so" \
    || fail "the update unit did not say it was stopped"
  at "$current_worker" "and has installed nothing"
  systemctl stop wmm-lock-frontend "$updates-retry.timer"
else
  echo "skip: dpkg's interrupted state and apt's lock are Debian's and Ubuntu's"
fi
later
tried=$(logged "This is tried again in 5 minutes")
ask v99.0.0
check "a version the repository hasn't got fails" systemctl is-failed --quiet "$updates.service"
at "$current_worker" "and changes nothing"
# The worker asks only when its server's version changes, so the update
# unit sets up a later try. Its service is what the timer starts.
check "and is tried again in 5 minutes" systemctl is-active --quiet "$updates-retry.timer"
[ "$(logged "This is tried again in 5 minutes")" -gt "$tried" ] \
  && pass "and says so" || fail "the update unit did not say when it tries again"
before=$(updated)
systemctl start "$updates-retry.service"
tries=0
until [ "$(updated)" -gt "$before" ] && idle; do
  tries=$((tries + 1))
  [ "$tries" -lt 180 ] || fail "the later try did not run the update unit within three minutes"
  sleep 1
done
check "which runs the update unit again" systemctl is-failed --quiet "$updates.service"
check "and keeps the one later try" systemctl is-active --quiet "$updates-retry.timer"
journalctl -u "$updates.service" --no-pager | grep -q "This is tried again in 10 minutes" \
  && pass "twice as long after" || fail "the update unit did not wait longer after a second failure"
ask "v$current_worker; touch /tmp/wmm-update-ran"
refute "what isn't a release's version runs nothing" test -e /tmp/wmm-update-ran
journalctl -u "$updates.service" --no-pager | grep -q "names no release's version" \
  && pass "and is refused" || fail "the update unit did not refuse it"
# The repositories hold no pre-releases: a server on a beta is not
# followed, and the unit says so rather than failing.
ask "v$current_worker-beta.1"
refute "a server on a pre-release fails nothing" systemctl is-failed --quiet "$updates.service"
journalctl -u "$updates.service" --no-pager | grep -q "a pre-release, which isn't out for Linux" \
  && pass "and the unit says it isn't out for Linux" || fail "the update unit did not say a pre-release isn't out"
at "$current_worker" "and the worker stays at $current_worker"

if [ "$asks" = yes ]; then
  # This build's worker writes update.json itself: started on the older
  # version, it asks for its server's, and the update restarts it.
  step "The worker on an older version brings itself up to its server's"
  later
  ask "v$older_worker"
  at "$older_worker" "the worker is at $older_worker"
  later
  systemctl start "$worker"
  tries=0
  until [ "$(installed_version watchmymedia-worker)" = "$current_worker" ] && idle; do
    tries=$((tries + 1))
    [ "$tries" -lt 180 ] || { journalctl -u "$updates.service" --no-pager | tail -n 20; ls -l "$worker_dir"
      fail "the worker on $older_worker did not update itself to $current_worker within three minutes"; }
    sleep 1
  done
  pass "it asked for $current_worker, which is installed"
  check "and the update restarted it" systemctl is-active --quiet "$worker"
else
  echo "skip: this build's worker doesn't write update.json, so it is written by hand alone"
  systemctl start "$worker"
fi
check "the worker runs" systemctl is-active --quiet "$worker"
check "and the path unit still watches, after updates that failed" systemctl is-active --quiet "$updates.path"

step "The server's package can't be installed beside the worker's"
said=$(install_alone "$current" 2>&1) && { echo "$said"; fail "the server's package installed beside the worker's"; }
echo "$said" | grep -i 'conflict' | head -n 3
pass "the package manager refused it"
refute "the server's package is not installed" installed watchmymedia
check "the worker is still running" systemctl is-active --quiet "$worker"

step "Remove the worker"
# Stopped first, as the removal stops it, so that its own writes of
# update.json, as it starts up, don't cross the test's below.
systemctl stop "$worker"
# A later try waiting, as after an update that failed, which the removal
# stops: a move since stopped the one above, as a move does.
systemctl is-active --quiet "$updates-retry.timer" || { later; ask v99.0.0; }
check "a later try at an update is waiting" systemctl is-active --quiet "$updates-retry.timer"
if [ "$kind" = deb ]; then
  # During an update waiting for apt's lock: the removal goes first, by
  # dpkg alone with apt's lock still held, which then is let go. An update
  # left waiting would install the worker again once it had the lock.
  later
  hold removal /var/lib/dpkg/lock-frontend 120
  tell "v$older_worker"
  updating
  sleep 2
  said=$(DPKG_FRONTEND_LOCKED=1 dpkg -r watchmymedia-worker 2>&1) || { echo "$said"; fail "the worker's removal failed"; }
  systemctl stop wmm-lock-removal
  tries=0
  until idle; do
    tries=$((tries + 1)); [ "$tries" -lt 60 ] || fail "the update unit was still running after the removal"; sleep 1
  done
  sleep 5
  refute "the update under way did not install the worker again" installed watchmymedia-worker
else
  said=$(remove watchmymedia-worker 2>&1) || { echo "$said"; fail "the worker's removal failed"; }
fi
echo "$said" | tail -n 4
refute "the worker is stopped" systemctl is-active --quiet "$worker"
refute "and not enabled" test -e "/etc/systemd/system/multi-user.target.wants/$worker"
refute "nothing of it is running" server_running
refute "its update path unit is stopped" systemctl is-active --quiet "$updates.path"
refute "and not enabled" test -e "/etc/systemd/system/multi-user.target.wants/$updates.path"
refute "and the later try at an update is gone" systemctl is-active --quiet "$updates-retry.timer"
refute "and what kept the system's upgrades off it" \
  test -e /etc/apt/preferences.d/watchmymedia-worker.pref -o -e /etc/dnf/repos.override.d/50-watchmymedia-worker.repo
if [ "$kind" = deb ]; then
  check "its settings were kept" grep -qx "WATCHMYMEDIA_WORKER_KEY=$workers_key" "$worker_settings"
else
  check "its changed settings were kept as worker.env.rpmsave" grep -qx "WATCHMYMEDIA_WORKER_KEY=$workers_key" "$worker_settings.rpmsave"
fi
# On both families alike: its key, the server it followed and its plays'
# files go with it, and the update unit's own folder.
refute "its folder is gone" test -e "$worker_dir"
refute "and the update unit's" test -e /var/lib/watchmymedia-worker-update
if [ "$asks" = yes ]; then
  # Stopped, it left its server, as the worker's account. dnf5 sets ">>> "
  # before what a package's scripts say.
  echo "$said" | grep -q '^\(>>> \)\{0,1\}This machine left ' && pass "the removal had the worker leave its server" \
    || { echo "$said"; fail "the worker did not leave its server as it was removed"; }
fi
if [ "$kind" = deb ]; then
  step "Purge the worker"
  said=$(apt-get purge -y watchmymedia-worker 2>&1) || { echo "$said"; fail "apt-get purge"; }
  refute "its folder is gone" test -e "$worker_dir"
  refute "and its settings" test -e /etc/watchmymedia-worker
  refute "and the repository entry" test -e "$apt_entry" -o -e "$apt_entry.dpkg-remove"

  # dpkg unpacks the entry, a config file, on any first install, as here
  # after the purge. Beside a person's own entry for the repository, whose
  # Signed-By differs, apt would read no list at all: the install sets the
  # package's own aside. The steps above install again after a removal,
  # when dpkg unpacks nothing.
  step "A first install beside a person's own entry for the repository leaves apt reading its lists"
  theirs=/etc/apt/sources.list.d/theirs.list
  printf 'deb [signed-by=/etc/apt/keyrings/theirs.gpg] https://downloads.watchmy.media/apt stable main\n' > "$theirs"
  sources_read() {
    apt-get --print-uris update >/tmp/wmm-apt.log 2>&1 && pass "$1" || { cat /tmp/wmm-apt.log; fail "$1: apt read no list"; }
  }
  dpkg_quiet -i "$worker_package"
  sources_read "installed with dpkg, apt reads its sources"
  refute "the package's entry is out of them" test -e "$apt_entry"
  check "set aside as it came" cmp -s "$stock" "$apt_entry.dpkg-remove"
  grep -q "is in $theirs, so $apt_entry is set aside as $apt_entry.dpkg-remove" /tmp/wmm-dpkg.log \
    && pass "and it said so" || { cat /tmp/wmm-dpkg.log; fail "the install did not say it set the entry aside"; }
  dpkg_quiet --purge watchmymedia-worker
  refute "purged, the entry set aside is gone" test -e "$apt_entry" -o -e "$apt_entry.dpkg-remove"
  # The same through install-worker.sh, which installs from the stand-in:
  # the person's own source names it too, so the script adds no entry.
  mkdir -p /etc/apt/keyrings
  sign --export > /etc/apt/keyrings/wmm-stand-in.gpg
  printf 'deb [signed-by=/etc/apt/keyrings/wmm-stand-in.gpg] http://127.0.0.1:27599/apt stable main\n' >> "$theirs"
  said=$(WMM_DOWNLOADS=http://127.0.0.1:27599 WMM_KEY_FINGERPRINT="$fingerprint" WMM_INSTALL_WAIT=2 \
    sh /smoke/install-worker.sh 2>&1) || true
  check "install-worker.sh installed the worker beside it" installed watchmymedia-worker
  echo "$said" | grep -q "is in $theirs, so $apt_entry isn't added" && pass "it said it adds no entry" \
    || { echo "$said"; fail "install-worker.sh did not say why it added no entry"; }
  sources_read "and apt reads its sources"
  refute "with the package's entry set aside" test -e "$apt_entry"
  dpkg_quiet --purge watchmymedia-worker
  rm -f "$theirs" /etc/apt/keyrings/wmm-stand-in.gpg
  # An update that brings the entry, unchanged, beside a person's own that
  # names the key by its path, as the packages' entry once did: dpkg updates
  # the entry, and the update sets it aside too.
  dpkg_quiet -i "$worker_package"
  check "installed alone, the worker has the entry" cmp -s "$stock" "$apt_entry"
  printf 'deb [signed-by=%s] https://downloads.watchmy.media/apt stable main\n' "$apt_key" > "$theirs"
  dpkg_quiet -i "$worker_package"
  sources_read "updated beside a person's entry naming the key by its path, apt reads its sources"
  check "the package's entry is set aside" cmp -s "$stock" "$apt_entry.dpkg-remove"
  refute "and out of them" test -e "$apt_entry"
  dpkg_quiet --purge watchmymedia-worker
  rm -f "$theirs"
fi

echo
echo "All checks passed."
