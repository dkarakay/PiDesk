#!/bin/sh
# PiDesk eval kiosk: full-screen Chromium on the running labwc session.
export XDG_RUNTIME_DIR=/run/user/$(id -u) WAYLAND_DISPLAY=wayland-0
THEME=${1:-auto}
exec chromium --kiosk --ozone-platform=wayland \
  --user-data-dir=$HOME/pidesk-eval/chromium-profile \
  --no-first-run --noerrdialogs --disable-infobars --password-store=basic \
  --disable-features=Translate,MediaRouter --check-for-update-interval=31536000 \
  --disk-cache-size=33554432 \
  "http://127.0.0.1:8080/dashboard.html?theme=$THEME"
