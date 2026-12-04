#!/bin/sh
program='/Library/Application Support/Skalet/bin/skalet'
attempt=0
while [ -x "$program" ] && [ "$attempt" -lt 45 ]; do
  if "$program" address >/dev/null 2>&1; then
    if "$program" open; then exit 0; fi
    break
  fi
  attempt=$((attempt + 1))
  /bin/sleep 1
done
/usr/bin/osascript -e 'display alert "Skalet could not open the workspace" message "The local service or browser did not respond. Open Skalet again to retry. The service log is in /Library/Application Support/Skalet/home/serve.log." as warning'
exit 1
