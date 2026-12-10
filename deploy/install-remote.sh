#!/bin/sh
# Runs ON THE PI during `make deploy`, after the files were copied.
set -e
cd "$HOME/.local/bin"
mv -f pidesk.new pidesk
chmod +x pidesk pidesk-kiosk

# First install only: start from the example config (later edits on the Pi are kept).
if [ ! -f "$HOME/.config/pidesk/config.toml" ]; then
  cp "$HOME/.config/pidesk/config.example.toml" "$HOME/.config/pidesk/config.toml"
  echo "created ~/.config/pidesk/config.toml"
fi

# Secrets file: private (600), created empty from the template once, never overwritten.
if [ ! -f "$HOME/.config/pidesk/secrets.toml" ]; then
  (umask 077; cp "$HOME/.config/pidesk/secrets.example.toml" "$HOME/.config/pidesk/secrets.toml")
  echo "created ~/.config/pidesk/secrets.toml (edit it to add your calendar links)"
fi
chmod 600 "$HOME/.config/pidesk/secrets.toml"

# Keep the log file small: trim to the last 2000 lines on each deploy.
LOG="$HOME/.local/state/pidesk/pidesk.log"
if [ -f "$LOG" ]; then tail -n 2000 "$LOG" > "$LOG.tmp" && mv -f "$LOG.tmp" "$LOG"; fi

systemctl --user daemon-reload
systemctl --user enable pidesk >/dev/null 2>&1
systemctl --user restart pidesk
sleep 2
systemctl --user is-active pidesk
"$HOME/.local/bin/pidesk" -version
