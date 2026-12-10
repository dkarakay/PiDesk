# PiDesk — Phase 1: Evaluation of existing projects

_Evaluated 2026-12-08. Source snapshots are in `references/` (shallow clones)._

## Target constraints (verified on the device over `ssh pi`)

| Item | Value |
|---|---|
| Board | Raspberry Pi 3 Model B Rev 1.2, 4× Cortex-A53, NEON/VFPv4 |
| RAM | 920 MiB usable; **~700 MiB available** at idle on the current desktop |
| OS | Raspbian 13 (trixie), **armhf / 32-bit userland**, kernel 6.18 `rpi-v7` |
| Session | **labwc (Wayland)**; `wlr-randr` and `wlopm` already installed |
| Display | DSI-1, 800×480 @ 60 Hz, 154×86 mm |
| Backlight | `/sys/class/backlight/10-0045` (0–255, `bl_power`); user is in the `video` group, so it is writable without root |
| Runtimes | Python 3.13 installed. No Node and no Go. No browser installed. |
| apt candidates | `chromium` 156 (armhf), `firefox` 161, `cog` 0.18 (WPE WebKit), `golang-go` 1.24, **`nodejs` 20.19 (EOL since April 2026)** |

The biggest platform risk surfaced during research: **Node.js 24, 25 and 26 publish no official `linux-armv7l` builds.**
Node 22 ("Jod", EOL April 2027) is the last line with them (checked against `nodejs.org/dist/index.json`).
Every Node-based project below that requires Node ≥ 22.x or ≥ 24 is therefore on borrowed time on a 32-bit Pi.

Idle RAM already used by the desktop session: `wf-panel-pi` 46 MB, `xdg-desktop-portal-wlr` 44 MB, `pcmanfm --desktop` 29 MB,
`wayvnc` (rpi-connect) 26 MB, `squeekboard` 24 MB, `labwc` 23 MB, `wireplumber` 23 MB. A dedicated kiosk session could free ~150 MB.

## Summary matrix

| Project | Stars | Last release | License | Stack | armv7 / 32-bit | Runs at 800×480? | Covers our features | Verdict |
|---|---|---|---|---|---|---|---|---|
| [MagicMirror²](https://github.com/MagicMirrorOrg/MagicMirror) | 24.3k | v2.38.0 (2026-10-01), quarterly | MIT | Node (Express 5, socket.io, nunjucks) + optional Electron | Works in principle; needs Node ≥22.22.2 (only Node 22 has armv7) and Electron on 1 GB is tight | Yes, with a trimmed config | Clock, weather (13 providers), ICS calendar, RSS. Huge MMM-* ecosystem for the rest | Proven but heavy and drifting away from 32-bit |
| [Glance](https://github.com/glanceapp/glance) | 38.6k | v0.8.8 (2026-11-07), monthly | **AGPL-3.0** | Go single binary, server-rendered HTML | **Official armv7 binary; ran on the Pi: 15 MB RSS** | Poor: below 1190 px it switches to a one-column mobile layout | Clock, weather, calendar (no Google), server stats, monitor, custom-api | Excellent engine, wrong form factor; borrow ideas only (AGPL) |
| [UpSnap](https://github.com/seriousm4x/UpSnap) | 6.5k | 5.7.5 (2026-12-09), very active | MIT | Go + PocketBase (SQLite) + SvelteKit, single binary | **Official armv7 binary; ran on the Pi: 29 MB RSS** | Yes (responsive) | WoL, ping/port status, shutdown/sleep commands, schedules, REST API | Best-in-class WoL; candidate for the independent WoL service |
| [Perch](https://github.com/mayukh4/perch) | 10 | none (created 2026-08) | MIT | Node (Hono, ws) + React 19/Vite kiosk + console app | No native modules, but needs Node ≥22 and is only verified on a Pi 5 | **Yes, designed for 800×480** | Clock+2nd TZ, Open-Meteo weather, RSS, host stats, LLM "brain", backlight day/night | Best visual and conceptual reference; too young and Node-bound to adopt as a base |
| [Home Screens](https://github.com/home-screens/home-screens) | 119 | v1.16.0 (2026-11-30), weekly | MIT | Next.js 16 + React 19, Tailwind, ~700 npm packages | **Refuses 32-bit** (`scripts/lib/common.sh:70-77`); build needs a 3 GB heap | Configurable canvas; designed for 1080×1920 | Google Calendar, Google Photos (Picker), Todoist, 47 modules, screen rotation, wlopm power | Rich features, cannot run on this Pi |
| [homepage](https://github.com/gethomepage/homepage) (extra) | 34.0k | v2.9.1 (2026-12-02) | GPL-3.0 | Next.js 16, Node 24 | No armv7 images; Node 24 has no armv7 builds | 2 columns at 800 px | Service dashboards (168 integrations), not ambient | Not a fit (homelab link page) |
| [immich-kiosk](https://github.com/damongolding/immich-kiosk) (extra) | 1.8k | v0.48.1 (2026-11-30) | **AGPL-3.0** | Go + templ + HTMX | No armv7 binary (pure Go, would cross-compile) | Yes | Photo kiosk, **Immich server only** (no local folders) | Not a fit unless you run Immich |
| [picframe](https://github.com/helgeerbe/picframe) (extra) | 171 | 2026.04.22 | MIT | Python + pi3d (OpenGL ES) | Should work (Python, GL via SDL2); numpy/pi_heif wheels need piwheels | Yes, pixel-based sizing | Excellent local photo frame: shader transitions, EXIF, MQTT/HTTP control | Great photo engine, but a second full-screen GL app is hard to combine with a dashboard |

Star counts and dates come from the GitHub API on 2026-12-08. "Contributors" below means distinct authors in the last 50 commits.

## Measurements

| Project | Where | Process | RSS | Notes |
|---|---|---|---|---|
| Glance 0.8.8 | **Pi (armv7)** | `glance` | **15 MB** | page served in 5 ms; 0.8 % CPU idle |
| UpSnap 5.7.5 | **Pi (armv7)** | `upsnap serve` | **29 MB** | ~3 s of CPU in the first 30 s (pinging and migrations); `UPSNAP_PING_PRIVILEGED=false` |
| Glance 0.8.8 | WSL x64 | `glance` | 18–21 MB | |
| UpSnap 5.7.5 | WSL x64 | `upsnap serve` | 32 MB | |
| MagicMirror 2.38 | WSL x64 | `node ./serveronly` | 122–146 MB | a browser comes on top of this |
| Perch (prod build) | WSL x64 | `node dist/server/index.js` | 101 MB | build peak 380 MB, 2 s |
| Home Screens | WSL x64 | `next-server` (dev) | 1.1 GB | dev mode; prod would be lower but still Next.js |

Not yet measured: **kiosk browser RAM on the Pi.** No browser is installed there, and I didn't install packages on your Pi without asking.
This is the single most important number for the architecture (see `docs/architecture.md`, Validation spike).

## Screenshots (all exactly 800×480)

| File | What it shows |
|---|---|
| `screenshots/glance-pidesk-config.png` | Glance with a display-oriented config at native 800 px: mobile layout, only one column visible, bottom nav bar |
| `screenshots/glance-pidesk-config-scale0.625.png` | Same with `--force-device-scale-factor=0.625` emulated (1280×768 CSS px): desktop layout fits, but text is ~8 px and unreadable from a distance |
| `screenshots/glance-sample-config.png` | Glance's own sample config at 800 px: a single Hacker News column |
| `screenshots/pi-actual-desktop.png` | The **real Pi screen** captured on-device with `grim` (current desktop); every other screenshot was rendered in WSL headless Chromium at 800×480 |
| `screenshots/upsnap-dashboard.png` / `upsnap-login.png` | UpSnap device cards with power buttons; responsive and touch-friendly |
| `screenshots/magicmirror-default-config.png` | MagicMirror sample config at 800×480: `middle_center`/`bottom_bar` regions overlap the clock, calendar and weather |
| `screenshots/magicmirror-pidesk-config.png` | MagicMirror trimmed config (two clocks, current weather, forecast, ICS calendar): clean and readable. The second clock has no timezone label. |
| `screenshots/perch-default.png` / `perch-configured.png` | Perch empty state, then a 2×2 grid (clock+Istanbul+month, Denver weather, hosts, news): **the best-looking result at this resolution** |
| `screenshots/home-screens-display.png` / `home-screens-editor.png` / `home-screens-morning-template.png` | Home Screens onboarding, the editor (needs a desktop-size screen), and the "Morning Dashboard" landscape template scaled to 800×480 |

## Per-project notes

### MagicMirror² (MIT)

- **Health:** 24k stars and 4.6k forks; it has the largest ecosystem in this space. Releases are quarterly (v2.36 Apr, v2.37 Jul, v2.38 Oct 2026). The in-repo CHANGELOG stopped being updated at 2.33, and release notes now live on GitHub.
- **Architecture:** Node server (`js/server.js`) plus a browser/Electron client. Modules run in the browser (`Module.register`), with an optional `node_helper.js` back end talking over socket.io, and broadcast notifications between modules. Layout uses fixed CSS regions (`index.html:25-43`). `config/config.js` is a JS file, and env-var templating is supported.
- **Features:** clock, calendar (ICS only; Google works through the secret iCal URL), weather with 13 providers including key-less Open-Meteo, newsfeed, compliments, alert. Third-party MMM-* modules exist for Google Tasks, Spotify, photo slideshows and so on, but quality and maintenance vary widely.
- **armv7:** the official Pi installer is gone from the repo. `engines.node` is `>=22.22.2 <23 || >=24`, so on armv7 you are pinned to Node 22 until April 2027, and Debian's packaged Node 20 does not qualify. Electron on armv7 with 1 GB is possible but expensive. Server-only mode plus an external kiosk browser is the realistic setup.
- **800×480:** works after trimming; the sample config overlaps (screenshot). `zoom` only applies in Electron.
- **Reuse:** modules are coupled to the MM runtime (`Module`, `NodeHelper`, notification bus), so they are not reusable on their own. MIT lets us read and adapt any code.

### Glance (AGPL-3.0)

- **Health:** 38.6k stars, ~monthly releases, 325 open issues; mostly one maintainer.
- **Architecture:** a single static Go binary (9 direct modules), server-rendered `html/template`, a few KB of vanilla JS, no build step, hot-reloaded YAML. Good patterns to learn from:
  - per-widget cache TTLs (`withCacheDuration`, `withCacheOnTheHour` in `internal/glance/widget.go:258-273`), with weather refreshed on the hour and RSS using ETag/Last-Modified
  - singleflight request de-duplication (`singleflight.go`)
- **Extension:** `custom-api` (JSON + gjson + template), `extension` (your own HTTP server returns HTML), `html`/`iframe` widgets. A native widget is one Go file plus a template.
- **armv7:** official `glance-linux-armv7` release. **Verified on the Pi: 15 MB RSS, 5 ms page render.**
- **800×480:** the problem. `static/css/mobile.css` switches to a single-column, tabbed mobile UI below 1190 px. At 0.625 scale the desktop layout fits, but the type is too small to read across a room. The look is a "homelab reading dashboard" (feeds, links), not an ambient display. There is no Google Calendar, photos, Spotify or WoL.
- **License:** AGPL-3.0. Copying code would make PiDesk AGPL. Calling Glance over HTTP does not.

### UpSnap (MIT)

- **Health:** 6.5k stars, releases almost weekly (5.7.4 and 5.7.5 on consecutive days), 1 open issue, 11 authors recently.
- **Architecture:** Go on PocketBase v0.43 (embedded SQLite, auth, admin UI) with a SvelteKit static UI embedded in a single binary.
- **Features:** WoL (`backend/networking/magicpacket.go`, using `github.com/mdlayher/wol` over UDP to the computed broadcast address on ports 9 and 7, no root needed), ping (pro-bing; privileged by default, so it needs `CAP_NET_RAW` or `UPSNAP_PING_PRIVILEGED=false`), port checks, shutdown/sleep via a per-device command or the Sleep-On-LAN HTTP API, cron wake/shutdown, groups, users.
- **REST API:** `GET /api/upsnap/wake/{id}` and similar endpoints for sleep, reboot and shutdown (`backend/pb/pb.go:82-90`), authenticated with a PocketBase token. That means a dashboard can trigger WoL while UpSnap stays a separate process. This is exactly the isolation you asked for.
- **armv7:** official `linux_armv7` (and armv6) zips. **Verified on the Pi: 29 MB RSS.**
- **Install notes:** with default settings both test devices showed "offline", because privileged ping failed without `CAP_NET_RAW`. Either `setcap cap_net_raw=+ep ./upsnap` or set `UPSNAP_PING_PRIVILEGED=false`.
- **Assessment:** more than we need for one workstation (multi-user, SQLite, nmap scans), but mature and cheap. MIT means we can also lift the ~60-line magic-packet logic.

### Perch (MIT)

- **Health:** 10 stars, a single author, created 2026-08-22, last push 2026-08-27, no releases. Treat it as a reference design, not a dependency.
- **Architecture:** npm-workspaces monorepo. The server is Hono + ws on Node ≥22 (6 runtime deps, no native modules). There are two React 19/Vite apps: `apps/kiosk` (the screen) and `apps/console` (configuration from a phone or laptop). Config is JSON with zod schemas (`packages/shared/src/config.ts`), with secrets in a separate `secrets.json`. The kiosk runs Chromium under labwc (`install/perch-kiosk.sh`).
- **Widget contract (worth copying; MIT):** a folder with `widget.json` (manifest, default/min grid size, config schema that drives the settings UI), `Widget.tsx` (receives `{data, config, size, stale, error, act()}`), and an optional `server.ts` exporting `fetchData(ctx)` / `action()`. The 12×6 grid is designed for 800×480. The `stale` flag is a good pattern for offline resilience.
- **Features:** clock (second TZ, month view), Open-Meteo weather, RSS, hosts (with a remote `perch-agent.sh`), YouTube, Home Assistant, iframe, Stripe. The LLM "brain" has OpenAI-compatible, Ollama, Anthropic, webhook and exec adapters (`server/brain/index.ts`). Day/night palette plus backlight control through sysfs (`server/system.ts`), and a udev rule. There is no Google Calendar, Tasks, photos, Spotify or WoL, and **no automatic page rotation** (swipe only).
- **armv7:** nothing native, so it should run on Node 22 armv7. The README warns "a 3 will be slow". Only verified on a Pi 5.
- **800×480:** native; see `screenshots/perch-configured.png`. Typography (Archivo, JetBrains Mono, both OFL) and the "instrument" palettes are the best design reference here.

### Home Screens (MIT)

- **Health:** 119 stars, created 2026-03, very active (weekly releases, beta channel), 4 authors.
- **Architecture:** Next.js 16 App Router, React 19, Tailwind 4, Zustand, framer-motion. 27 runtime deps including `sharp` and `@googleapis/calendar`, about 700 packages in the lockfile. Config is `data/config.json` with migrations. There is a runtime plugin system (IIFE bundles + manifest, `window.__HS_SDK__`). A built-in module touches about 10 files.
- **Features (the closest to the wish list):**
  - Google Calendar via device-code OAuth using **their hosted OAuth app**; iCloud and ICS
  - Google Photos via the Picker API, plus Immich, OneDrive and Unsplash
  - Todoist, screen rotation with 7 transitions, scheduled profiles
  - display power and brightness through `wlopm`, hardware stats
  - Not included: Google Tasks, Spotify, WoL, LLM
- **armv7: blocked.** The installer exits with "32-bit Raspberry Pi OS detected. Home Screens requires 64-bit (aarch64)". There is no `@next/swc-linux-arm-gnueabihf` in the lockfile, `next build` needs `--max-old-space-size=3072`, and the dev server used 1.1 GB in WSL.
- **800×480:** the canvas is absolute-positioned in pixels, with a 1080×1920 default. A landscape template scaled to 800×480 renders correctly, but the editor itself needs a desktop-size screen.
- **Reuse:** its Google Calendar and Google Photos Picker integration code is a useful MIT reference.

### Additional projects considered

- **homepage (GPL-3.0):** a homelab service-link dashboard with 168 integrations. Next.js on Node 24, which has no armv7 builds, and no arm/v7 images. Not ambient, not a fit. Not run.
- **immich-kiosk (AGPL-3.0):** a polished photo kiosk (Go, templ, HTMX, CSS transitions), but it requires an Immich server. No armv7 binary (it is pure Go, so `GOARCH=arm` would work). Not run: there is no Immich server to point it at.
- **picframe (MIT):** the best dedicated Pi photo frame: GPU shader transitions, EXIF/IPTC overlays, HTTP on port 9000, and MQTT/Home Assistant control. It needs a GL context (pi3d via SDL2/EGL), so it was not run in headless WSL. On the Pi it would own the whole screen, so combining it with a browser dashboard means switching between two full-screen apps. Its photo-selection ideas (EXIF date and location, portrait pairing) are worth borrowing.
- **Also noted, not cloned:** DAKboard (proprietary SaaS), Dashy/Homer (homelab link pages), TRMNL BYOS (e-ink), flutter-pi (a Flutter embedder for Pi; armv7 supported, but a heavy toolchain for this scope).

## Installation log and compatibility issues

| Project | Result |
|---|---|
| Glance | x64 binary ran immediately (ports 8081/8082). armv7 binary ran on the Pi from `~/pidesk-eval` (since stopped). YouTube feeds in the sample config returned 503 (upstream throttling; harmless). |
| UpSnap | x64 binary on port 8090, test superuser and two devices created through the REST API. Status showed offline until unprivileged ping was set (see above). armv7 binary ran on the Pi. |
| MagicMirror | `npm run install-mm` installed 227 packages in 5 s on Node 25 without Electron. `npm run server` (8080) and a custom config via `MM_CONFIG_FILE` (8083) both worked. |
| Perch | `npm install` warned that npm 11's `allow-scripts` blocked esbuild postinstall scripts; harmless, because the platform binaries come from optional deps. Dev mode on ports 7878/5180/5181. The server caches config in memory, so hand edits need a restart. The production build worked on port 7879. |
| Home Screens | `npm install` OK (core-js, esbuild and unrs-resolver postinstalls blocked; harmless in dev). `next dev` on port 3000 OK. The template was applied through `PUT /api/config`. **Not installable on the Pi (32-bit).** |
| homepage, immich-kiosk, picframe | Analyzed statically, not run (see reasons above). |

## Key takeaways for the architecture

1. **No existing project fits as-is.** The one built for 800×480 (Perch) lacks most integrations and is Node-bound. The one with the most integrations (Home Screens) refuses 32-bit. The mature ones are either a mirror framework drifting toward newer Node (MagicMirror) or a desktop-width reading dashboard under AGPL (Glance).
2. **Go single binaries behave very well on this Pi** (15–29 MB RSS, official armv7 builds, trivial cross-compilation). Node's armv7 future ends with Node 22 (April 2027).
3. **The browser, not the backend, dominates the RAM budget.** The kiosk renderer choice (Chromium versus WPE `cog`) must be measured on the device before committing.
4. **WoL is a solved problem.** UpSnap (MIT, armv7, 29 MB) or a ~100-line standalone service both keep it independent of the display.
5. **Patterns worth borrowing:**
   - Perch's widget manifest + `stale` contract, 12×6 grid, and sysfs backlight day/night (MIT)
   - Glance's per-source TTL cache and singleflight (ideas only; AGPL)
   - MagicMirror's provider abstraction for weather (MIT)
   - Home Screens' Google Picker flow and screen-rotation transitions (MIT)
   - picframe's photo selection logic (MIT)
