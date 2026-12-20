#!/bin/sh
# After the files are in place. A first install enables and starts the
# package's service: the server, which then says where to open it, or the
# worker on its own, which asks to join its server and says where its code
# shows, with the path unit that keeps it at its server's version. An
# update restarts the services only if they were running. Where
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
  unit=watchmymedia.service what=server restart="$unit $worker" also=
else
  unit=$worker what=worker restart=$worker also=watchmymedia-worker-update.path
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

# The apt repository's entry, which both packages carry (a build without
# the key has neither it nor the key), put back on an install alone: an
# update leaves an entry someone deleted deleted, as dpkg does. What a removal set
# aside comes back, which the other package of the two, removed to make way
# for this one, may have done, and which may say Enabled: no; but not an
# older package's entry as it came, which named the key by its path alone,
# where this package's names it by fingerprint too. dpkg doesn't put back a
# config file it installed once and finds gone, as after one package's
# leftovers were purged while the other's were removed: the package's own
# copy, kept outside /etc, fills it in. Neither comes back where another
# apt source names the repository, as one a person wrote: apt refuses two
# entries for one repository whose Signed-By differ, and would read no
# list at all. For the same reason the entry dpkg itself unpacks, as on
# any first install, or updates, as from one naming the key by its path
# alone to this one, is set aside where it is the package's own, unchanged,
# as a removal sets it aside; one already set aside stays as it is. A
# stanza someone turned off (Enabled: no) names nothing.
entry=/etc/apt/sources.list.d/watchmymedia.sources
stock=/usr/share/watchmymedia/watchmymedia.sources
# The SHA-256 of the entry the packages carried before it named the key's
# fingerprints, unchanged.
older=32fe07fa5e12197d09a68df15c8dfd52978c8cf81470a75652bb830ac7782869
# read_on FILE: the lines apt reads in FILE, without comments or the stanzas
# of a .sources file that say Enabled: no (false, off).
read_on() {
  awk 'function flush() { if (!off) printf "%s", text; text = ""; off = 0 }
    /^[[:space:]]*#/ { next }
    /^[[:space:]]*$/ { flush(); next }
    { text = text $0 "\n" }
    tolower($0) ~ /^enabled[[:space:]]*:[[:space:]]*(no|false|off)[[:space:]]*$/ { off = 1 }
    END { flush() }' "$1"
}
if [ -e /usr/share/keyrings/watchmymedia-archive-keyring.gpg ]; then
  # The repository's address without its scheme, as the package's copy has it.
  named=$(sed -n 's|^URIs:[[:space:]]*[a-z]*://||p' "$stock" 2>/dev/null | head -n 1) || named=
  elsewhere=
  if [ -n "$named" ]; then
    for file in /etc/apt/sources.list /etc/apt/sources.list.d/*.list /etc/apt/sources.list.d/*.sources; do
      if [ -f "$file" ] && [ "$file" != "$entry" ] && read_on "$file" | grep -qF "$named"; then
        elsewhere=$file
        break
      fi
    done
  fi
  if [ "$action" = install ] && [ -e "$entry.dpkg-remove" ]; then
    if [ -e "$stock" ] && [ "$(sha256sum < "$entry.dpkg-remove" | cut -d' ' -f1)" = "$older" ]; then
      rm -f "$entry.dpkg-remove"
    elif [ -z "$elsewhere" ]; then
      mv -f "$entry.dpkg-remove" "$entry"
    fi
  fi
  if [ ! -e "$entry" ]; then
    if [ "$action" = install ] && [ -e "$stock" ]; then
      if [ -n "$elsewhere" ]; then
        echo "WatchMyMedia's apt repository is in $elsewhere, so $entry is not put back."
      elif cp "$stock" "$entry.new" && chmod 0644 "$entry.new" && mv -f "$entry.new" "$entry"; then
        echo "Added WatchMyMedia's apt repository again: $entry"
      else
        rm -f "$entry.new"
      fi
    fi
  elif [ -n "$elsewhere" ] && [ -e "$stock" ] && [ "$(sha256sum < "$entry")" = "$(sha256sum < "$stock")" ]; then
    if [ -e "$entry.dpkg-remove" ]; then
      rm -f "$entry"
    else
      mv -f "$entry" "$entry.dpkg-remove"
    fi
    echo "WatchMyMedia's apt repository is in $elsewhere, so $entry is set aside as $entry.dpkg-remove."
  fi
fi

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
# worker.env and repository entry as .rpmsave. Each package's settings are
# in its own folder, /etc/watchmymedia or /etc/watchmymedia-worker; only the
# repository's entry is the same file in both.
for file in "/etc/$package/config.yaml" "/etc/$package/worker.env" /etc/yum.repos.d/watchmymedia.repo; do
  if [ -e "$file" ] && [ -e "$file.rpmsave" ]; then
    mv -f "$file.rpmsave" "$file"
    echo "Kept your earlier $file."
  fi
done

if command -v systemctl >/dev/null 2>&1; then
  for each in $unit $also; do
    systemctl enable "$each" >/dev/null 2>&1 || true
  done
fi
if [ ! -d /run/systemd/system ]; then
  echo "WatchMyMedia is installed. systemd is not running here, so the $what was not started."
  exit 0
fi
systemctl daemon-reload || true
for each in $also; do
  systemctl start "$each" || true
done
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
