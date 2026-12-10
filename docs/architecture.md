# PiDesk — Phase 2: Architecture recommendation

_Draft, 2026-12-08. Based on `research/comparison.md` and on-device probing of the Pi._

## Decision

**Option 3: build a lightweight custom application, inspired by existing projects,** and run the
Wake-on-LAN service as a separate process.

PiDesk will be a **single static Go binary** (backend, cache, scheduler, hardware control) that serves a
**build-free static HTML/CSS/JS frontend** (native ES modules, Web Components, no bundler). The page is shown by a
**kiosk browser under labwc**, either Chromium or WPE `cog`, decided by measurement (see the Validation spike).
Wake-on-LAN runs as **its own systemd service** that the dashboard only calls over HTTP.

### Why not the other options

| Option | Why not |
|---|---|
| 1. Customize an established project | MagicMirror is the only one with the reach. It requires Node ≥22.22 and Node has no armv7 builds after 22 (EOL April 2027). That puts a hard expiry date on the stack, and its modules for Google Tasks, Spotify and photos are third-party with uneven quality. Glance is AGPL, and its layout collapses to a mobile view at 800 px. Home Screens refuses 32-bit outright. |
| 2. Extend through plugins | Same platform problems as option 1. We would inherit a runtime (Node, Electron or Next.js) far heavier than what we need for ~10 widgets on a 1 GB board. |
| 4. Combine components | Licences allow it for MIT code (Perch, UpSnap, MagicMirror, Home Screens, picframe) but not AGPL (Glance, immich-kiosk). The MIT pieces are written in TypeScript or Python and tied to their host runtimes. Lifting them would mean porting, not reuse. We **do** reuse designs and small algorithms (see "Borrowed ideas"). |
| 3. Custom (chosen) | We get exactly the integrations on the wish list, the smallest footprint, one deployable artifact, and no runtime that will lose armv7 support under us. |

### Why Go for the backend

| Criterion | Go | Python (3.13 on Pi) | Node | Native UI (SDL/Qt/Flutter) |
|---|---|---|---|---|
| RAM on the Pi | ~15–30 MB (Glance and UpSnap measured on this Pi) | ~40–70 MB with an async HTTP stack | ~70–100 MB (Perch server on x64: 101 MB) | Low, but the UI must be hand-drawn |
| armv7 future | First-class (`GOARCH=arm GOARM=7`), static binary | Fine | **Ends with Node 22 (April 2027)** | Fine, but needs a heavy toolchain |
| Deployment | `scp` one file + systemd unit | venv + pip wheels (piwheels) | Node install + node_modules | Cross-compile toolchain |
| Dependencies | stdlib covers HTTP, JSON, cache, WoL (UDP), embed | moderate | heavy | heavy |
| Dev on WSL | `go run` with hot reload; same binary on Pi | easy | easy | harder |
| Visual design | delegated to HTML/CSS | delegated to HTML/CSS | delegated to HTML/CSS | Weak: no CSS, animations are costly to build |

Python is a credible second choice (already on the Pi, no build). Go wins on memory, a single artifact,
static typing for long-lived integrations, and `go:embed`-ing the frontend so the version on the screen always matches the backend.

### Why HTML/CSS for the UI (and not a native app)

- The display is ambient. It needs good typography, smooth cross-fades and photo transitions, and that is what CSS does well. The cost is the browser's RAM.
- **Discipline to keep the browser cheap:**
  - no framework or virtual DOM
  - one long-lived page, so there are no page reloads
  - updates arrive as JSON over SSE (Server-Sent Events) and touch only the elements that changed
  - pre-scaled images: the backend resizes photos to exactly 800×480 JPEG
  - CSS transitions on `opacity` and `transform` only, with no blur filters or large shadows
  - system or self-hosted fonts, with no web-font CDNs (offline)
- If the browser turns out too heavy on the Pi, the fallback is the WPE WebKit browser `cog`, which is designed for embedded devices. A native renderer stays possible later because the backend's JSON contract does not care what draws it.

## System overview

```
┌──────────────────────── Raspberry Pi 3B (armhf, labwc) ────────────────────────┐
│                                                                                │
│  systemd (user)            systemd (system)                                    │
│  ┌──────────────────┐      ┌──────────────────────────┐                        │
│  │ pidesk (Go)      │ HTTP │ pidesk-wol (Go, ~5 MB)   │──UDP:9──► Workstation  │
│  │  :8080 localhost │─────►│  :8091 LAN, token auth   │  magic packet          │
│  │  ├ scheduler     │      │  ├ POST /wake/{host}     │◄─TCP probe (RDP 3389)  │
│  │  ├ providers ────┼──┐   │  └ GET  /status          │                        │
│  │  ├ cache (disk)  │  │   └──────────────────────────┘                        │
│  │  ├ SSE /events   │  │   (still works when pidesk or the browser is down;    │
│  │  ├ display ctl ──┼──┼──► /sys/class/backlight/10-0045, wlopm)               │
│  │  └ embedded UI   │  │                                                       │
│  └────────▲─────────┘  └──► Open-Meteo, Google Calendar/Tasks, Spotify,        │
│           │ http://localhost:8080      LLM endpoint, workstation agent, lamp   │
│  ┌────────┴─────────┐                                                          │
│  │ kiosk browser    │  started from ~/.config/labwc/autostart                  │
│  │ (chromium|cog)   │  restarted by a watchdog if it dies                      │
│  └──────────────────┘                                                          │
└────────────────────────────────────────────────────────────────────────────────┘
          ▲ phone / laptop: http://sednapi.local:8080/settings  and  :8091 (WoL page)
```

### Components

**1. `pidesk` (Go, one binary)**
- `providers/`: one package per integration, implementing a small interface:
  ```go
  type Provider interface {
      ID() string                          // "weather", "gcal", "spotify"…
      Interval() time.Duration             // normal refresh period
      Fetch(ctx context.Context) (any, error)
  }
  // optional: Actioner { Act(ctx, name string, payload json.RawMessage) error }
  ```
- **Scheduler:**
  - runs each provider on its interval, with jitter, exponential backoff on errors, and singleflight
  - supports `Retry-After` and ETag/`If-Modified-Since` where the API allows
  - pauses non-essential providers at night when the screen is off
- **Cache:** last good result per provider, saved atomically to `~/.local/state/pidesk/<id>.json` together with `fetchedAt`, so a reboot without network still shows the last data. Every payload sent to the UI carries `{data, fetchedAt, stale, error}`. The `stale` flag comes from Perch.
- **API:**
  - `GET /api/state`: full snapshot
  - `GET /events`: SSE stream of provider updates
  - `POST /api/act/{provider}/{action}`: touch actions, e.g. Spotify pause or lamp toggle
  - `GET/PUT /api/config`: settings page
- **Display controller:**
  - schedule-driven brightness (day, evening, night) through sysfs
  - night-off through `bl_power`, or through `wlopm --off DSI-1` so that Chromium also stops rendering
  - wake on touch
  - an ambient "do not burn in" shift of a few pixels per hour
- **Mode rotator:** server-side playlist of scenes, e.g. Dashboard 60 s, then Photos 3 min, then Agenda 30 s. Rules can override it: "show Workstation scene while the PC is awake", "show Now Playing while music is playing", "photos only at night if the screen is on". The browser just follows `scene` events.
- **Config:**
  - one `config.toml`, hand-editable and validated at start
  - secrets in a separate `secrets.toml` (0600)
  - a simple `/settings` page for phone edits later

**2. Frontend (static, embedded via `go:embed`)**
- `index.html` plus one ES module per widget (`widgets/clock.js`, `widgets/weather.js`, …). Each widget is a Custom Element that receives `{data, stale, error, size}`, which is Perch's contract in vanilla form.
- A 12×6 grid on 800×480 (66×80 px cells), so layouts are declared in config, not in code.
- **Typography for distance:**
  - the clock at 120–160 px
  - primary values at ≥ 48 px
  - secondary text at ≥ 20 px
  - no text under 16 px
- High-contrast dark theme with a warm night palette. Fonts are self-hosted OFL fonts (e.g. Inter or Archivo plus a tabular-numeral mono).
- Vendored, no build step. Development is "edit and refresh"; in dev mode the Go server serves files from disk instead of from the embed.

**3. `pidesk-wol` (independent Go service, about 150 lines)**
- Runs as a **system** service, so it starts before the desktop and does not depend on the display or the main app.
- Sends the magic packet to the subnet broadcast on UDP 9 (and 7). It needs no root, following UpSnap's MIT `magicpacket.go`.
- Reports status by TCP-probing the workstation (e.g. RDP 3389 or SMB 445), so it needs no `CAP_NET_RAW`.
- Serves a tiny token-protected phone page and API on the LAN. That way you can wake the PC from your phone even if PiDesk is broken.
- **Alternative:** run **UpSnap** (measured at 29 MB on this Pi) instead. It brings multi-device support, schedules and a UI, at about 25 MB more RAM. Since there is one workstation, the dedicated service is the lighter fit. The dashboard talks to either through the same small client.

**4. Kiosk session**
- `~/.config/labwc/autostart` launches the browser full screen at `http://localhost:8080`, with cursor hidden and screen blanking disabled (PiDesk owns power).
- A small watchdog restarts the browser if it exits or stops answering `/api/heartbeat`.
- The desktop session stays, per your decision. The kiosk window sits on top of it, and other apps can still be launched.

## Integration plan and gotchas

| Feature | Approach | Notes and risks |
|---|---|---|
| Clock, date, time zones | Pure frontend (`Intl.DateTimeFormat`) | Zero network. The Pi gets time from NTP; show a warning if the clock is unsynchronized. |
| Weather + forecast | Open-Meteo (no key) | Refresh every 30 min, aligned to the hour (Glance-style). Icons are a self-hosted SVG set. |
| Google Calendar | Calendar API v3 with a read-only scope | **OAuth:** a "Desktop app" client. A one-time `pidesk auth google` on WSL or a phone does the loopback flow and stores a refresh token on the Pi. **Publish the OAuth consent screen to "In production"**; in "Testing" mode refresh tokens expire after 7 days. An unverified app is fine for personal use. Fallback with zero OAuth: the calendar's secret iCal URL. |
| Google Tasks | Tasks API, `tasks` or `tasks.readonly` scope | Same token as Calendar. Ticking tasks off from the touchscreen needs the read-write scope. "Reminders" from Google Assistant are now Tasks, so they come through the same API. |
| Local photo slideshow | `~/Pictures/pidesk` (Syncthing or rclone from the PC) | The backend pre-scales to 800×480 (cover crop, EXIF orientation) into a cache dir, prefetches the next image, and makes a portrait pair side by side (idea from picframe). Pure Go image decoding keeps memory predictable. |
| Google Photos | **Limited by Google.** The Library API read scopes were removed on 2025-03-31. | Only the **Picker API** remains: you choose photos on your phone and PiDesk downloads those. Recommended instead: sync an album to the local folder from the PC. Treat this feature as optional. |
| Wake-on-LAN | `pidesk-wol` (above) | Independent process; the dashboard calls it over HTTP. |
| Workstation status | `pidesk-wol` TCP probe (up/down), plus an optional agent on Windows | For CPU, GPU and temperature, use LibreHardwareMonitor's built-in web server (`/data.json`) or a ~50-line agent reading `nvidia-smi`. PiDesk polls it every 5 s only while the PC is up. |
| Self-hosted LLM | OpenAI-compatible `/v1/chat/completions` | Generates scheduled content, not chat: e.g. a morning briefing written from today's calendar, tasks and weather, cached for hours. The Pi never waits on it, and it is skipped silently if the endpoint is down. Perch's adapter list is a good reference. |
| Spotify now playing + controls | Web API `currently-playing` plus player endpoints, Authorization Code + PKCE | **Since February 2026, Development Mode apps require the app owner to have Spotify Premium** (max 5 users, reduced endpoint set). Confirm `/me/player` is still in the dev-mode endpoint set before building. Poll every 5 s only when a "playing" scene is active, otherwise every 60 s. |
| Alexa-compatible lamp | **Dropped** (Amazon-brand lamp, no local or public API) | Revisit only if you swap to a lamp with local control (Tuya, Kasa/Tapo, Govee LAN, Hue). |
| Brightness + night-off | sysfs backlight (writable through the `video` group, verified) plus `wlopm` | Schedule plus optional sunrise/sunset from Open-Meteo. Touch wakes the screen for N minutes. |
| Autostart | systemd user unit (`pidesk`), system unit (`pidesk-wol`), labwc autostart (browser) | `loginctl enable-linger` so user services start at boot. |

## Resource budget (target)

| Component | Target RSS |
|---|---|
| labwc + desktop session (kept) | ~220 MB today; trim autostart items only if needed |
| `pidesk` | ≤ 40 MB |
| `pidesk-wol` | ≤ 10 MB |
| Kiosk browser | **unknown, to be measured**: aim for ≤ 300 MB |
| Free for page cache, headroom and swap avoidance | ≥ 250 MB |

Idle CPU target: < 5 % average, with the browser showing a static scene and the clock ticking once per minute (or per second with a CSS-only seconds animation).

## Validation spike (first task of Phase 3)

Before writing features, prove the riskiest assumptions **on the device**:

1. **Kiosk renderer:** install `chromium` and `cog` (both in the trixie armhf repos) and load a static 800×480 mock page with a clock, a photo cross-fade and SSE updates. Measure RSS, CPU and frame smoothness over 30 minutes for each.
   - Chromium flags to try: `--kiosk --ozone-platform=wayland --disable-features=Translate,MediaRouter --renderer-process-limit=1 --disk-cache-size=…`
   - **This needs your approval, since it installs packages on the Pi.**
2. **Power control:** check that `wlopm --off DSI-1` plus `bl_power` turn the panel fully off, that touch wakes it, and that the browser stops repainting meanwhile.
3. **Toolchain:** cross-compile a hello-world Go server for `GOARCH=arm GOARM=7` in WSL, `scp` it, and run it as a systemd user unit that survives a reboot.

The results will be appended to this document. If the browser is over budget, the decision point is: switch to `cog`, use a kiosk-only session, or (last resort) render natively.

### Validation results — Chromium on the real Pi (2026-12-09)

Setup: `chromium` 156 (armhf) from apt, `--kiosk --ozone-platform=wayland`, on top of the normal labwc desktop.
The page was the static mockup (`research/mockups/dashboard.html`) served by `python3 -m http.server`.

| Scenario | Chromium PSS | CPU (one core) | Available RAM | SoC temp |
|---|---|---|---|---|
| Demo mode (theme flip every 15 s), watched over Pi Connect | 291 MB | 26.7 % | 529 MB | 52.6 °C |
| Auto day/night, idle, ticking seconds, no viewer | 326 MB | 9.3 % | 512 MB | 50.5 °C |

- **Verdict:** Chromium fits the budget. `cog` is not needed. The user confirmed the colour cross-fade looks smooth on the panel.
- The Pi 3's GPU (VC4) only supports GLES 2.0. Chromium logs `eglCreateContext ES 3.0 failed` and falls back. This is harmless.
- The first launch took more than 20 s before the page appeared. Autostart should show a dark splash and start the browser early.
- labwc draws the mouse cursor even though the page sets `cursor: none`. Hide it at the compositor level in the kiosk setup.
- The ticking seconds account for most of the idle CPU. Make seconds optional (off by default at night).
- On-device screenshots: `grim`, with `XDG_RUNTIME_DIR=/run/user/1000 WAYLAND_DISPLAY=wayland-0`. See `docs/screenshots/pi-real-kiosk-*.png`.

## Proposed repository layout

```
pi-desk/
├── cmd/pidesk/          main.go — app server
├── cmd/pidesk-wol/      main.go — independent WoL service
├── internal/
│   ├── providers/       weather/ gcal/ gtasks/ photos/ spotify/ llm/ workstation/ lamp/
│   ├── scheduler/       intervals, backoff, singleflight, cache
│   ├── display/         backlight, wlopm, schedule
│   ├── scenes/          rotation rules
│   └── config/
├── web/                 index.html, styles/, widgets/*.js, fonts/, icons/  (go:embed)
├── deploy/              systemd units, labwc autostart, install.sh, Makefile targets
├── docs/                comparison.md, architecture.md, screenshots/
└── references/          third-party clones (not part of the build)
```

Dev loop on WSL: `go run ./cmd/pidesk --dev` serves `web/` from disk with fixture data. The 800×480 Playwright screenshot
script from Phase 1 becomes a visual check, and `make deploy` cross-compiles, copies the binary and restarts the services over `ssh pi`.

## Borrowed ideas (with licence)

- **Perch (MIT):**
  - widget contract `{data, stale, error, size}`
  - 12×6 grid for 800×480
  - day/night palette with sysfs backlight
  - LLM adapter shapes
  - console-on-phone configuration
- **UpSnap (MIT):** magic-packet construction and broadcast computation.
- **Glance (AGPL, ideas only, no code):** per-source TTLs, refresh aligned to the hour, singleflight, ETag-aware feed fetching.
- **MagicMirror (MIT):** weather provider abstraction, notification-style scene rules.
- **Home Screens (MIT):** Google Photos Picker flow, screen rotation with transitions, wlopm power handling.
- **picframe (MIT):** photo selection (portrait pairing, EXIF date overlays).

## Decisions from you (2026-12-08)

1. **Lamp:** an Amazon-brand (Alexa-only) smart lamp. Amazon offers no local or public API for these, so **lamp control is dropped** unless a workable path turns up later. You're fine with that.
2. **Spotify:** you have Premium, so the dev-mode app requirement is met. Now-playing plus playback controls stay in scope.
3. **Weather:** Tucson, AZ, in **°F / mph**. **Clocks:** Tucson (`America/Phoenix`, no DST) plus Istanbul (`Europe/Istanbul`).
4. **Session:** **keep the desktop.** PiDesk runs as a full-screen kiosk window on top of the normal labwc desktop, so you can still run other things on the Pi later. If RAM turns out tight, we only disable the clearly unneeded autostart items (e.g. `squeekboard`, `pcmanfm --desktop`) instead of removing the desktop.

## Still open

- Approval for the Validation spike: install `chromium` and `cog` on the Pi, and Go in WSL under `~/.local/go`.
