#!/bin/sh
# After the files are in place. A first install enables and starts the
# package's service: the server, which then says where to open it, or the
# worker on its own, which asks to join its server and says where its code
# shows. An update restarts the services only if they were running. Where
# systemd is not running (a container, a chroot) nothing starts: the
# service is enabled for the next boot and that is all. The server's package
# also has the transcoding worker's service, which it never turns on: an
# update restarts it only if it was running, since a worker takes plays only
# on its server's version.
# build.py writes the package's name for @PACKAGE@.
set -e

package=@PACKAGE@
worker=watchmymedia-worker.service
if [ "$package" = watchmymedia ]; then
  unit=watchmymedia.service what=server restart="$unit $worker"
else
  unit=$worker what=worker restart=$worker
fi
note=/run/$package.install

# dpkg: "configure" and the version configured before, which is empty on a
# first install; preinstall.sh's note marks an install after a removal.
# rpm: 1 for an install, 2 for an update.
case "$1" in
  configure)
    if [ -z "$2" ] || [ -e "$note" ]; then action=install; else action=update; fi
    rm -f "$note"
    ;;
  1) action=install ;;
  2) action=update ;;
  *) exit 0 ;;
esac

if [ "$action" = update ]; then
  if [ -d /run/systemd/system ]; then
    systemctl daemon-reload || true
    for each in $restart; do
      systemctl try-restart "$each" || true
    done
  fi
  exit 0
fi

# What a removal kept comes back: rpm saved a changed config.yaml,
# worker.env and repository entry as .rpmsave, and postremove.sh set the
# apt entry aside, which the other package of the two, removed to make way
# for this one, may have done. A repository entry returns only to a package
# that has its key (a build without the key has neither). A file this
# package doesn't have, such as the server's config.yaml in the worker's,
# stays where it is.
for file in /etc/watchmymedia/config.yaml /etc/watchmymedia/worker.env /etc/yum.repos.d/watchmymedia.repo; do
  if [ -e "$file" ] && [ -e "$file.rpmsave" ]; then
    mv -f "$file.rpmsave" "$file"
    echo "Kept your earlier $file."
  fi
done
# Both packages have worker.env, readable by root and the package's account.
# One the other package left, kept by rpm or taken over by dpkg as it was,
# goes to this one's account, as its own file would.
if [ -e /etc/watchmymedia/worker.env ]; then
  chgrp "$package" /etc/watchmymedia/worker.env 2>/dev/null || true
fi
entry=/etc/apt/sources.list.d/watchmymedia.sources
if [ -e "$entry.dpkg-remove" ] && [ -e /usr/share/keyrings/watchmymedia-archive-keyring.gpg ]; then
  mv -f "$entry.dpkg-remove" "$entry"
fi

if command -v systemctl >/dev/null 2>&1; then
  systemctl enable "$unit" >/dev/null 2>&1 || true
fi
if [ ! -d /run/systemd/system ]; then
  echo "WatchMyMedia is installed. systemd is not running here, so the $what was not started."
  exit 0
fi
systemctl daemon-reload || true
if ! systemctl start "$unit"; then
  echo "WatchMyMedia is installed, but the $what did not start. See: journalctl -u ${unit%.service}"
  exit 0
fi

if [ "$what" = worker ]; then
  echo "WatchMyMedia's worker is running. It finds your server and asks to join with a"
  echo "code, which an admin approves on the server, in Settings > Transcoding. To see it:"
  echo "  journalctl -u watchmymedia-worker"
  exit 0
fi

# The port a config kept from an earlier install sets, else the default.
port=$(sed -n 's/^port:[[:space:]]*\([0-9][0-9]*\).*/\1/p' /etc/watchmymedia/config.yaml 2>/dev/null | head -n 1)
port=${port:-27587}
address=$(hostname -I 2>/dev/null | cut -d' ' -f1) || true
echo "WatchMyMedia is running. To set it up, open http://localhost:$port on this machine"
if [ -n "$address" ]; then
  echo "or http://$address:$port from another on your network."
else
  echo "or port $port at this machine's address from another on your network."
fi
