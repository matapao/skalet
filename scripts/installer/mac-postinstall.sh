#!/bin/sh
set -eu
[ "$3" = / ] || { echo "Choose the running Mac's startup volume." >&2; exit 1; }
root='/Library/Application Support/Skalet Installer'
action=@ACTION@
if [ "$action" = uninstall ] && [ ! -x "$root/skalet" ]; then
  echo 'The package is already removed.'
  exit 0
fi
if [ -f "$root/owner" ]; then
  IFS= read -r person < "$root/owner"
else
  person=$(/usr/bin/stat -f '%Su' /dev/console)
fi
case "$person" in ''|root|loginwindow|_mbsetupuser) echo 'Log in as the person who owns this workspace, then open the installer.' >&2; exit 1;; esac
if [ "$action" = install ]; then
  "$root/skalet" system install --owner "$person" --keep-log
  /usr/bin/sudo -n -H -u "$person" /bin/sh "$root/remove-shortcut.sh" migrate
  umask 077
  printf '%s\n' "$person" > "$root/owner"
  if [ "$(/usr/bin/stat -f '%Su' /dev/console)" = "$person" ]; then
    /bin/launchctl asuser "$(/usr/bin/id -u "$person")" /usr/bin/sudo -n -H -u "$person" /usr/bin/open -n /Applications/Skalet.app || echo 'Open Skalet in Applications to launch the workspace.' >&2
  fi
else
  "$root/skalet" system uninstall --owner "$person" --keep-log
  /usr/bin/sudo -n -H -u "$person" /bin/sh "$root/remove-shortcut.sh"
  if /usr/bin/cmp -s "$root/mac-open.sh" /Applications/Skalet.app/Contents/MacOS/Skalet; then
    /bin/rm -rf /Applications/Skalet.app
  fi
  /bin/rm -f "$root/mac-open.sh" "$root/remove-shortcut.sh" "$root/owner" "$root/node" "$root/skalet" "$root/NODE-LICENSE" "$root/LICENSE"
  /bin/rmdir "$root" || true
  /usr/sbin/pkgutil --forget app.skalet.install
fi
