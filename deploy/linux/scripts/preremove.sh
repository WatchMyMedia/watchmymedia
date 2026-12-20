#!/bin/sh
# Before the files go: a removal stops and disables the package's services,
# the server's and the transcoding worker's, or the worker's alone, after
# any later try at an update update-worker set up, its update path unit and
# an update under way, so that no update starts while it goes or installs
# the worker again after it. An update the removal waited for has finished;
# one waiting for the removal's lock is stopped. The worker's package then
# has the worker leave its server, which revokes this machine's key. An
# update leaves them running until postinstall.sh restarts them.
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
  # dnf swap, or an install with --allowerasing, installs the worker's
  # package before it removes this one, whose removal then comes after the
  # worker started: its service, the same file, is the worker's package's
  # now, and stays on. update-worker is the worker's package's alone.
  if [ -e /usr/lib/watchmymedia/update-worker ]; then
    units=watchmymedia.service
  fi
else
  # update-worker's timer is systemd's alone, and gone once stopped.
  if [ -d /run/systemd/system ]; then
    systemctl stop watchmymedia-worker-update-retry.timer >/dev/null 2>&1 || true
  fi
  units="watchmymedia-worker-update.path watchmymedia-worker-update.service watchmymedia-worker.service"
fi
for unit in $units; do
  if [ -d /run/systemd/system ]; then
    systemctl stop "$unit" || true
  fi
  if command -v systemctl >/dev/null 2>&1; then
    systemctl disable "$unit" >/dev/null 2>&1 || true
  fi
done
# An update stopped before it was done sets up a later try, so the timer
# is stopped once more, after the update unit.
if [ "$package" = watchmymedia-worker ] && [ -d /run/systemd/system ]; then
  systemctl stop watchmymedia-worker-update-retry.timer >/dev/null 2>&1 || true
fi

# The worker, stopped, leaves its server (leave-worker, which says how it
# went and always succeeds). A worker with no key of its own (a workers key
# in worker.env) has nothing to leave.
if [ "$package" = watchmymedia-worker ] && [ -d /run/systemd/system ] && [ -e /var/lib/watchmymedia-worker/key ]; then
  /usr/lib/watchmymedia/leave-worker || true
fi
