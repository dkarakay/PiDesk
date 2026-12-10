# PiDesk

A lightweight ambient smart display for a Raspberry Pi 3B with the official 7" 800×480 touchscreen.

A single Go binary fetches and caches data and serves a build-free HTML/CSS/JS dashboard. Chromium shows it full-screen on the
Pi's labwc desktop. Design and decisions: `docs/architecture.md`; research: `docs/comparison.md`.

## Layout

```
cmd/pidesk/              server entry point: HTTP, /api/state, /events (SSE)
internal/config/         config.toml loading + validation
internal/hub/            provider scheduler, backoff, offline disk cache, live updates
internal/providers/      one package per integration: weather (Open-Meteo), calendar (iCal links)
web/                     the dashboard (index.html, css/, js/, fonts/) — embedded into the binary
deploy/                  config example, systemd user unit, kiosk launcher + autostart, Pi install script
tools/                   800×480 screenshot script, Pi measurement scripts
design/mockups/          the original static design mockup
```

## Everyday workflow (on WSL)

```sh
make run      # http://127.0.0.1:8090 — web/ is served from disk: edit, then refresh the browser
make test     # go vet + tests
make deploy   # build for the Pi (armv7), copy over ssh, restart; the screen reloads itself
make shot     # screenshot of the real Pi screen -> pi-screen.png
make logs     # follow the Pi's server log
```

Go lives in `~/.local/go`. Add `export PATH=$HOME/.local/go/bin:$PATH` to `~/.zshrc` to use `go` directly; the Makefile finds it either way.

## On the Pi

| What | Where |
|---|---|
| Server binary | `~/.local/bin/pidesk` (systemd user service `pidesk`) |
| Config (edit this) | `~/.config/pidesk/config.toml`, then `systemctl --user restart pidesk` |
| Secrets (calendar links…) | `~/.config/pidesk/secrets.toml` (mode 600, never in git); see `deploy/secrets.example.toml` |
| Offline cache | `~/.local/state/pidesk/` |
| Kiosk launcher | `~/.local/bin/pidesk-kiosk`, started at login by `~/.config/autostart/pidesk-kiosk.desktop` |

To stop the kiosk for a desktop session: `pkill -f pidesk-kiosk; pkill chromium`.
To disable it at login: delete `~/.config/autostart/pidesk-kiosk.desktop`.
