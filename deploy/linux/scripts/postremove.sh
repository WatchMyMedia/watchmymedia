#!/bin/sh
# After the files are gone. Removing the server keeps the library: the
# config and /var/lib/watchmymedia (the database, artwork and backups) stay.
#   apt remove   keeps both and the playback cache; the apt repository entry
#                is set aside so apt stops reading it, and comes back with the
#                next install
#   apt purge    also removes the config and the cache, and says the data is
#                still there
#   dnf remove   keeps a changed config as config.yaml.rpmsave (rpm removes an
#                unchanged one) and clears the cache, since rpm has no purge
# The transcoding worker's worker.env is a config file, kept as config.yaml
# is, and so is its folder, /var/lib/watchmymedia-worker, with the machine's
# key when it did not leave its server: only a purge removes it. Its plays'
# files there are a cache, and go with the server's (as does
# /var/cache/watchmymedia-worker, where earlier packages kept them). The
# worker's package does the same with the worker's files alone. They stay
# while the other package of the two, installed in this one's place, has
# the worker's service.
# dpkg passes "remove", "purge" or "upgrade"; rpm passes 0 for a removal and
# 1 for an update.
# build.py writes the package's name for @PACKAGE@.
set -e

package=@PACKAGE@
cache=/var/cache/watchmymedia
worker=/var/lib/watchmymedia-worker
earlier=/var/cache/watchmymedia-worker
entry=/etc/apt/sources.list.d/watchmymedia.sources

reload() {
  if [ -d /run/systemd/system ]; then
    systemctl daemon-reload || true
  fi
}
# The folders the package's services used: the server's cache only from the
# server's package, and the worker's only once no package has its service.
folders() {
  if [ "$package" = watchmymedia ]; then
    echo "$cache"
  fi
  if [ ! -e /usr/lib/systemd/system/watchmymedia-worker.service ]; then
    echo "$earlier"
    if [ "$1" = purge ]; then
      echo "$worker"
    else
      echo "$worker/jobs"
    fi
  fi
}

case "$1" in
  remove)
    reload
    # dpkg keeps config files on a removal, and this one would go on asking
    # downloads.watchmy.media for updates, with its key gone.
    if [ -e "$entry" ]; then
      mv -f "$entry" "$entry.dpkg-remove"
    fi
    ;;
  purge)
    if [ -e "$worker/key" ] && [ ! -e /usr/lib/systemd/system/watchmymedia-worker.service ]; then
      echo "This machine's worker key is removed. Remove the worker on its server too, in Settings > Transcoding."
    fi
    for folder in $(folders purge); do
      rm -rf "$folder"
    done
    rm -f "$entry.dpkg-remove"
    rmdir "/etc/$package" 2>/dev/null || true
    if [ "$package" = watchmymedia ] && [ -d /var/lib/watchmymedia ]; then
      echo "WatchMyMedia's settings file and playback cache are removed."
      echo "Your library's database, artwork and backups are still in /var/lib/watchmymedia."
      echo "To delete them too: sudo rm -r /var/lib/watchmymedia"
    fi
    ;;
  0)
    reload
    for folder in $(folders remove); do
      rm -rf "$folder"
    done
    ;;
esac
