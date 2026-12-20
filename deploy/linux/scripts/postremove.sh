#!/bin/sh
# After the files are gone. Removing the server keeps the library: the
# config and /var/lib/watchmymedia (the database, artwork and backups) stay.
#   apt remove   keeps both and the playback cache; the apt repository entry
#                is set aside so apt stops reading it, and comes back with the
#                next install
#   apt purge    also removes the config and the cache, and says the data is
#                still there; the entry set aside goes too, unless the other
#                package's settings are still there
#   dnf remove   keeps a changed config as config.yaml.rpmsave (rpm removes an
#                unchanged one) and clears the cache, since rpm has no purge
# The transcoding worker's worker.env is a config file, kept as config.yaml
# is. Its folder, /var/lib/watchmymedia-worker, goes with any removal, on
# both families alike, since rpm has no purge: the machine's key (gone
# already where the worker left its server), the server it followed, and
# its plays' files (as does /var/cache/watchmymedia-worker, where earlier
# packages kept them). It stays while the other package of the two,
# installed in this one's place, has the worker's service. The worker's
# package also takes its update unit's own folder,
# /var/lib/watchmymedia-worker-update.
# dpkg passes "remove", "purge" or "upgrade"; rpm passes 0 for a removal and
# 1 for an update.
# build.py writes the package's name for @PACKAGE@.
set -e

package=@PACKAGE@
cache=/var/cache/watchmymedia
worker=/var/lib/watchmymedia-worker
earlier=/var/cache/watchmymedia-worker
updates=/var/lib/watchmymedia-worker-update
entry=/etc/apt/sources.list.d/watchmymedia.sources

reload() {
  if [ -d /run/systemd/system ]; then
    systemctl daemon-reload || true
  fi
}
# The worker's folders, once no package has its service. A key still there
# is one the server wasn't told of.
forget_worker() {
  if [ ! -e /usr/lib/systemd/system/watchmymedia-worker.service ]; then
    if [ -e "$worker/key" ]; then
      echo "This machine's worker key is removed. Remove the worker on its server too, in Settings > Transcoding."
    fi
    rm -rf "$worker" "$earlier"
  fi
  if [ "$package" = watchmymedia-worker ]; then
    rm -rf "$updates"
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
    forget_worker
    ;;
  purge)
    if [ "$package" = watchmymedia ]; then
      rm -rf "$cache"
    fi
    forget_worker
    # The entry set aside stays while the other package of the two, removed
    # with its settings kept, may be installed again: dpkg doesn't put back
    # a config file it installed once and finds gone, so that package takes
    # this one back.
    if [ "$package" = watchmymedia ]; then other=watchmymedia-worker; else other=watchmymedia; fi
    # shellcheck disable=SC2016 # dpkg-query's own field
    case $(dpkg-query -W -f='${db:Status-Status}' "$other" 2>/dev/null) in
      '' | not-installed) rm -f "$entry.dpkg-remove" ;;
    esac
    rmdir "/etc/$package" 2>/dev/null || true
    if [ "$package" = watchmymedia ] && [ -d /var/lib/watchmymedia ]; then
      echo "WatchMyMedia's settings file and playback cache are removed."
      echo "Your library's database, artwork and backups are still in /var/lib/watchmymedia."
      echo "To delete them too: sudo rm -r /var/lib/watchmymedia"
    fi
    ;;
  0)
    reload
    if [ "$package" = watchmymedia ]; then
      rm -rf "$cache"
    fi
    forget_worker
    ;;
esac
