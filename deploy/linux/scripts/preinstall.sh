#!/bin/sh
# Before the package unpacks, on an install and on an update: the package's
# user and group, which its files and its service need (watchmymedia for the
# server, watchmymedia-worker for the worker on its own). systemd-sysusers
# makes them from the lines the package also installs in
# /usr/lib/sysusers.d (keep the two the same); where it is missing or fails,
# as in a minimal container, useradd does.
# build.py writes the package's name for @PACKAGE@ and what its account is for @ACCOUNT@.
set -e

user=@PACKAGE@

sysusers() {
  command -v systemd-sysusers >/dev/null 2>&1 || return 1
  systemd-sysusers --replace=/usr/lib/sysusers.d/@PACKAGE@.conf - <<'EOF'
u @PACKAGE@ - "@ACCOUNT@" /var/lib/@PACKAGE@
m @PACKAGE@ render
# server: begin
m @PACKAGE@ video
# server: end
EOF
}

by_hand() {
  getent group "$user" >/dev/null || groupadd --system "$user"
  getent passwd "$user" >/dev/null || useradd --system --gid "$user" \
    --home-dir "/var/lib/$user" --no-create-home --shell /usr/sbin/nologin \
    --comment "@ACCOUNT@" "$user"
  groups=render
  # server: begin
  groups='render video'
  # server: end
  for group in $groups; do
    getent group "$group" >/dev/null || groupadd --system "$group"
    usermod --append --groups "$group" "$user"
  done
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
