#!/bin/sh
# Before the package unpacks, on an install and on an update: the accounts
# and groups its files and services need (watchmymedia for the server, in
# the server's package alone, and watchmymedia-worker for the worker, in
# both). systemd-sysusers makes them from the lines the package also
# installs in /usr/lib/sysusers.d (keep the two the same); where it is
# missing or fails, as in a minimal container, useradd does.
# build.py writes the package's name for @PACKAGE@.
set -e

sysusers() {
  command -v systemd-sysusers >/dev/null 2>&1 || return 1
  systemd-sysusers --replace=/usr/lib/sysusers.d/@PACKAGE@.conf - <<'EOF'
# server: begin
u watchmymedia - "WatchMyMedia server" /var/lib/watchmymedia
m watchmymedia render
m watchmymedia video
# server: end
u watchmymedia-worker - "WatchMyMedia transcoding worker" /var/lib/watchmymedia-worker
m watchmymedia-worker render
EOF
}

# account NAME COMMENT GROUP...: the account and its group, in those groups.
account() {
  user=$1 comment=$2
  shift 2
  getent group "$user" >/dev/null || groupadd --system "$user"
  getent passwd "$user" >/dev/null || useradd --system --gid "$user" \
    --home-dir "/var/lib/$user" --no-create-home --shell /usr/sbin/nologin \
    --comment "$comment" "$user"
  for group in "$@"; do
    getent group "$group" >/dev/null || groupadd --system "$group"
    usermod --append --groups "$group" "$user"
  done
}

by_hand() {
  # server: begin
  account watchmymedia "WatchMyMedia server" render video
  # server: end
  account watchmymedia-worker "WatchMyMedia transcoding worker" render
}

sysusers 2>/dev/null || by_hand

# dpkg says "install" for a first install and for one after a removal that
# kept the config, and "upgrade" for an update; its postinst cannot tell the
# last two apart, so leave it a note. rpm passes 1 and 2 to both scripts.
# touch, not a redirection: where /run cannot be written (a chroot), dash
# stops the whole script at a failed redirection, and the install with it.
note=/run/@PACKAGE@.install
case "$1" in
  install) touch "$note" 2>/dev/null || true ;;
  upgrade) rm -f "$note" 2>/dev/null || true ;;
esac
