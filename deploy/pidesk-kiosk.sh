#!/bin/sh
# Full-screen Chromium showing PiDesk on the labwc desktop.
# Started from ~/.config/autostart/pidesk-kiosk.desktop; restarts Chromium if it ever exits.
URL="http://127.0.0.1:8080/"
PROFILE="$HOME/.local/state/pidesk/chromium"
# "Close display" in the ⋯ menu creates this file: Chromium then stays closed
# (the normal desktop shows) until the file is gone — after a restart, or the
# PiDesk icon on the desktop.
PAUSE="$HOME/.local/state/pidesk/kiosk-closed"
rm -f "$PAUSE"

# Wait for the PiDesk server (up to ~2 minutes after boot).
i=0
until curl -fs -o /dev/null "${URL}api/health" || [ $i -ge 120 ]; do sleep 1; i=$((i+1)); done

while true; do
  while [ -e "$PAUSE" ]; do sleep 2; done
  # Remove a stale crash marker so Chromium never shows "restore pages?"
  # (also after the watchdog restarted it).
  sed -i 's/"exit_type":"Crashed"/"exit_type":"Normal"/' "$PROFILE/Default/Preferences" 2>/dev/null
  chromium --kiosk --ozone-platform=wayland \
    --user-data-dir="$PROFILE" \
    --no-first-run --noerrdialogs --disable-infobars --password-store=basic \
    --disable-features=Translate,MediaRouter --check-for-update-interval=31536000 \
    --disk-cache-size=33554432 --disable-pinch --overscroll-history-navigation=0 \
    "$URL"
  sleep 3
done
