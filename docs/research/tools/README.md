# docs/research/tools/ — scripts used while evaluating the Pi

- `screenshot-800x480.mjs` — renders a URL at exactly 800×480 with Playwright (WSL).
  Needs `npm i playwright && npx playwright install chromium` in a scratch folder.
  Usage: `node screenshot-800x480.mjs <url> <out.png> [waitMs] [scale]`
- `pi-eval/kiosk.sh` — launches full-screen Chromium on the Pi's labwc session (`kiosk.sh auto|dark|light|demo`).
- `pi-eval/measure.sh` — Chromium memory (PSS), CPU and SoC temperature on the Pi (`measure.sh 60`).

Screenshot of the real Pi screen (run from WSL):
`ssh pi 'XDG_RUNTIME_DIR=/run/user/1000 WAYLAND_DISPLAY=wayland-0 grim /tmp/s.png' && scp pi:/tmp/s.png .`
