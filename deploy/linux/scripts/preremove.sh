#!/bin/sh
# Before the files go: a removal stops and disables the package's services,
# the server's and the transcoding worker's, or the worker's alone, after
# its update path unit and any later try at an update update-worker set
# up, so that no update starts while it goes. The
# worker's package then has the worker leave its server, which revokes this
# machine's key. An update leaves them running until postinstall.sh
# restarts them.
# dpkg passes "remove" (or "upgrade"); rpm passes 0 for a removal, 1 for an
# update.
# build.py writes the package's name for @PACKAGE@.
set -e

case "$1" in
  remove | 0) ;;
  *) exit 0 ;;
esac

package=@PACKAGE@
if [ "$package" = watchmymedia ]; then
  units="watchmymedia.service watchmymedia-worker.service"
else
  # update-worker's timer is systemd's alone, and gone once stopped.
  if [ -d /run/systemd/system ]; then
    systemctl stop watchmymedia-worker-update-retry.timer >/dev/null 2>&1 || true
  fi
  units="watchmymedia-worker-update.path watchmymedia-worker.service"
fi
for unit in $units; do
  if [ -d /run/systemd/system ]; then
    systemctl stop "$unit" || true
  fi
  if command -v systemctl >/dev/null 2>&1; then
    systemctl disable "$unit" >/dev/null 2>&1 || true
  fi
done

# The worker, stopped, leaves its server: `watchmymedia worker leave` reads
# the machine's key and the server it follows from its folder, asks the
# server to remove it, and forgets the key either way. It runs as the
# worker, with its settings, for half a minute at most; a server it can't
# reach keeps the machine listed until an admin removes it there. A worker
# with no key of its own (a workers key in worker.env) has nothing to leave.
dir=/var/lib/watchmymedia-worker
if [ "$package" = watchmymedia-worker ] && [ -d /run/systemd/system ] && [ -e "$dir/key" ]; then
  if ! systemd-run --quiet --wait --pipe --collect -p "User=$package" -p "Group=$package" \
    -p "EnvironmentFile=-/etc/$package/worker.env" -p "Environment=WATCHMYMEDIA_WORKER_DIR=$dir" -p RuntimeMaxSec=30 \
    /usr/lib/watchmymedia/watchmymedia worker leave </dev/null; then
    echo "The worker could not tell its server it is leaving. Remove it on the server, in Settings > Transcoding."
  fi
fi
