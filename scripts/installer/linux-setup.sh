#!/bin/sh
set -eu
root=/usr/lib/skalet-installer
record="$root/owner"
case "$1" in
  open)
    if [ ! -f "$record" ]; then
      /usr/bin/pkexec "$root/setup" provision
    fi
    tries=0
    until "$root/skalet" address >/dev/null 2>&1 || [ "$tries" -ge 15 ]; do
      tries=$((tries + 1))
      sleep 1
    done
    exec "$root/skalet" open
    ;;
  provision|configure|remove)
    [ "$(/usr/bin/id -u)" = 0 ] || { echo 'Installing the service needs administrator privileges.' >&2; exit 1; }
    exec 9<"$root/setup"
    /usr/bin/flock -x 9
    if [ -f "$record" ]; then
      if [ "$1" = provision ] && [ -e /etc/systemd/system/skalet.service ]; then exit 0; fi
      IFS= read -r person < "$record"
    else
      uid=${PKEXEC_UID:-${SUDO_UID:-0}}
      if [ "$uid" = 0 ]; then
        case "$1" in
          configure) echo 'Choose Open Skalet from your applications to finish setting up your workspace.'; exit 0;;
          remove) exit 0;;
          *) echo 'Open Skalet as the person who owns this workspace.' >&2; exit 1;;
        esac
      fi
      person=$(/usr/bin/id -un "$uid")
    fi
    if [ "$1" = remove ]; then
      "$root/skalet" system uninstall --owner "$person" --keep-log
      rm -f "$record"
    else
      "$root/skalet" system install --owner "$person" --keep-log
      umask 077
      printf '%s\n' "$person" > "$record"
      chmod 0644 "$record"
      cat "$root/finished.txt"
    fi
    ;;
  *) exit 2;;
esac
