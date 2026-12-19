#!/bin/sh
# Before the files go: a removal stops and disables the package's services,
# the server's and the transcoding worker's, or the worker's alone. An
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
else
  units=watchmymedia-worker.service
fi
for unit in $units; do
  if [ -d /run/systemd/system ]; then
    systemctl stop "$unit" || true
  fi
  if command -v systemctl >/dev/null 2>&1; then
    systemctl disable "$unit" >/dev/null 2>&1 || true
  fi
done
