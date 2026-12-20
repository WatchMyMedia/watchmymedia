#!/bin/sh
# leave-worker: has this machine's transcoding worker leave the server it
# follows, as the package's removal does and as install-worker.sh does
# before it names another server. `watchmymedia worker leave` reads the
# machine's key and that server from the worker's folder, asks the server
# to remove the machine, which revokes its key, and forgets both here
# either way. It runs as the worker's account, with the worker's settings,
# for half a minute at most.
#
# Run it as root, with the worker stopped and systemd running. It says what
# happened in a line, and always succeeds: a server it can't reach keeps the
# machine listed until an admin removes it there.
set -u

account=watchmymedia-worker
dir=/var/lib/watchmymedia-worker

# The program's sentence names the server, whose name is the server's to
# choose: it reaches the terminal without control characters, C1's too, nor
# the marks and overrides that turn text's direction (U+061C, U+200E and
# U+200F, U+202A to U+202E, U+2066 to U+2069), which can make a line read as
# something else.
said=$(systemd-run --quiet --wait --pipe --collect -p "User=$account" -p "Group=$account" \
  -p "EnvironmentFile=-/etc/$account/worker.env" -p "Environment=WATCHMYMEDIA_WORKER_DIR=$dir" -p RuntimeMaxSec=30 \
  /usr/lib/watchmymedia/watchmymedia worker leave </dev/null 2>&1 >/dev/null) && left=yes || left=no
printf '%s\n' "$said" | LC_ALL=C awk '{ gsub(/\302[\200-\237]/, ""); gsub(/\330\234/, "")
  gsub(/\342\200[\216\217\252-\256]/, ""); gsub(/\342\201[\246-\251]/, ""); gsub(/[\001-\010\013-\037\177]/, "")
  if ($0 != "") print }'
if [ "$left" = no ]; then
  echo "The worker could not tell its server it is leaving. Remove it on the server, in Settings > Transcoding."
fi
exit 0
