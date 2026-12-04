#!/bin/sh
# Called as the workspace owner. Remove only the shortcut created by this package.
set -eu
app="$HOME/Applications/Open Skalet.app"
program="$app/Contents/MacOS/open-skalet"
if [ ! -f "$program" ] || [ -L "$program" ]; then exit 0; fi
redirect='exec /usr/bin/open /Applications/Skalet.app'
if printf '%s\n' '#!/bin/sh' "exec '/Library/Application Support/Skalet Installer/skalet' open" | /usr/bin/cmp -s - "$program" ||
   printf '%s\n' '#!/bin/sh' "$redirect" | /usr/bin/cmp -s - "$program"; then
  if [ "${1:-}" = migrate ]; then
    printf '%s\n' '#!/bin/sh' "$redirect" > "$program"
    exit 0
  fi
  /bin/rm -f "$program" "$app/Contents/Info.plist"
  /bin/rmdir "$app/Contents/MacOS" "$app/Contents" "$app" 2>/dev/null || true
fi
