# PiDesk

An ambient home display for a **Raspberry Pi 3B** and the official **7" 800×480 touchscreen**,
which also runs as a full-screen app on **Fire TV / Google TV** and in any browser.

One small Go program fetches and caches everything (weather, calendar, news, photos…) and serves a
build-free HTML/CSS/JS page. The Pi shows that page full-screen in Chromium. It runs comfortably on
1 GB of RAM and keeps working offline from its cache.

## What it shows

| Screen | What's on it |
|---|---|
| **Dashboard** | Clock (plus extra time zones), weather, today's events, a photo, Google Tasks, countdowns |
| **Today** | A Gemini-written news briefing, your day and tomorrow, the quiz of the day |
| **Weather** | Hourly and 7-day forecast, US weather alerts (NWS) |
| **News** | One page per category from RSS feeds / Google News searches, with pictures |
| **Photos** | Your Google Photos shared albums, shuffled, with the date each was taken |
| **Did you know?** | A daily fact, with a country / state locator map |
| **Türkiye** | Lira rates (USD, EUR, EUR/USD), Istanbul weather, Turkish holidays, a place of the day, Turkish news |
| **Calendar** | The coming days from your Google Calendars |
| **Stocks** | Your portfolio's value with a 1M / 3M / 1Y chart, your holdings, and markets (S&P 500, Nasdaq, BIST 100, gold) |

On TVs and browsers a **ticker** runs along the bottom: top headlines, exchange rates and sports scores
(Champions League, Premier League, Süper Lig, F1…, with your favorite teams first).

**On the Pi itself:**

- **Rotation:** it cycles through a few screens of your choice; swipe or tap ‹ › to see the others.
- **Night:** it dims in the evening and shows a dim clock overnight, or turns the screen off. A touch wakes it.
- **Presence:** it can turn the screen off while your phone is away from home.
- **☀ button:** screen brightness, in 5% steps. Night clock brightness (⋯ → Display → Night mode −/+) goes 1–10% in 1% steps.
- **Mornings:** from the end of the night until 10:00 the screen stays dim and dark-themed (8% by default; ⋯ → Display → Morning −/+, 1–20%). `morning_until` in `[display]` sets the time (`"00:00"` turns this off).
- **⋯ menu:** wake your PC (Wake-on-LAN), **Start LLM** (wakes the PC and starts the local LLM; shows starting → ready; tap again to stop — needs the PC helper, see `deploy/pc/pidesk-llm-helper.sh`), *Display → **Show Stocks*** (the Stocks page is hidden on every screen by default; this shows it for an hour, then it hides again; **Hide Stocks now** ends it early), **Stay on this page** (no automatic page changes, e.g. the clock during a meeting; per device), screen off; *Display*: brightness, night brightness (previewed), night mode,
  night clock, light / dark; *Developer*: exit to the desktop, open a terminal, restart the Pi, reload the page,
  fetch new data.
- **Watchdog:** if the page stops answering for 5 minutes, Chromium restarts by itself.
- **Pi alerts:** it warns about low power, heat and a full disk.

## What you need

- Raspberry Pi 3B or newer, with **Raspberry Pi OS (desktop)**, Bookworm or later. It must log in
  automatically to the desktop.
- The official 7" touchscreen. Other screens work too, without brightness control.
- A good power supply: 5 V **2.5 A** with a direct micro-USB cable. Adapter chains cause under-voltage
  and flaky Wi-Fi. If the Pi struggles, give the screen its own supply.
- A Linux, macOS or WSL computer with **Go 1.27+**, which builds the program and installs it on the Pi
  over ssh.

## Install

### 1. Prepare the Pi

1. Flash Raspberry Pi OS with the desktop, enable **ssh**, and set up Wi-Fi.
2. Give the Pi a **fixed address** in your router, so the TV app can find it later.
3. On your computer, add an ssh alias `pi` in `~/.ssh/config`, and set up key login:

   ```
   Host pi
     HostName 192.168.1.50
     User <your Pi user>
   ```

   ```sh
   ssh-copy-id pi
   ```

Chromium comes with Raspberry Pi OS; nothing else needs installing.

### 2. Build and install

```sh
git clone <this repo> pidesk && cd pidesk
make deploy
```

`make deploy` runs the tests, cross-compiles for the Pi, and copies everything over ssh:

- the program and its systemd user service;
- the kiosk launcher, which starts at login;
- a **PiDesk** desktop icon;
- `~/.config/pidesk/config.toml` and `secrets.toml`, created **once** from the examples.

Restart the Pi, or run `~/.local/bin/pidesk-kiosk &`, to see it. Later runs of `make deploy` update the
program and keep your settings. An open screen reloads by itself.

**Restart button (optional):** *⋯ → Developer → Restart Pi* needs permission to reboot without a password.
Install [`deploy/50-pidesk-reboot.rules`](deploy/50-pidesk-reboot.rules) once (the file says how).

### 3. Settings

**`~/.config/pidesk/config.toml`** on the Pi holds your city, units, clocks, screens and their order,
brightness, night hours, Wi-Fi presence and Wake-on-LAN. Every option is explained in
[`deploy/config.example.toml`](deploy/config.example.toml). After editing, run:

```sh
systemctl --user restart pidesk
```

**`~/.config/pidesk/secrets.toml`** (private, mode 600) holds links that act like passwords. Never put
it in git. See [`deploy/secrets.example.toml`](deploy/secrets.example.toml).

- **Google Calendar:** each calendar's *secret address in iCal format*.
- **Google Photos:** shared album links.
- **Gemini API key** (free at aistudio.google.com/apikey). It's used for the news briefing, the daily
  fact and the quiz. Without a key those screens fall back to plain headlines.
- **Google Sheet** (optional): one sheet for settings you change often.

Helpers let you paste links without them landing in your shell history:

```sh
ssh -t pi .local/bin/pidesk-add-album        # album, Google Sheet or Logs links
ssh -t pi .local/bin/pidesk-set-gemini-key   # Gemini API key
```

### 4. The Google Sheet (optional)

Share the sheet as *Anyone with the link → Viewer*, add it with `pidesk-add-album`, and add any of these tabs:

| Tab | Columns | Template |
|---|---|---|
| **News** | Category · Search words or feed link · Language (`tr` for Turkish) · Skip words · Top words | [`deploy/sheet/News.tsv`](deploy/sheet/News.tsv): paste into cell A1 |
| **Countdowns** | Event · Date · Every year | [`deploy/sheet/Countdowns.csv`](deploy/sheet/Countdowns.csv) |
| **Albums** | Photo album links, in any cell | |
| **Logs** | Filled by PiDesk with everything it generated | [`deploy/sheet-script.gs`](deploy/sheet-script.gs) (Apps Script) |
| **Stocks** | Symbol · Shares · Buy price (made by the Apps Script on first use) | Yahoo Finance symbols: `AAPL`, `VOO`, `THYAO.IS` |

**Google Tasks** comes through the same Apps Script, [`deploy/sheet-script.gs`](deploy/sheet-script.gs). Its setup steps are at the top of the file. Open tasks show under *Coming up* and on *Today*, soonest due first. Tap a task's circle twice to mark it done.

The **Stocks** tab is read through the same script. Non-USD holdings (e.g. Borsa Istanbul) are counted in USD;
the buy price is in the stock's own currency and can be left empty. Tap the chart to switch 1M / 3M / 1Y.

In the **News** tab:

- Rows with the same **Category** share one page. "Sports" can combine football, F1 and tennis feeds,
  and they take turns.
- **Skip words** drop headlines that mention them, e.g. `Bollywood, Tollywood`.
- **Top words** move up to 3 headlines that mention them to the top of the category, e.g. `Şengün, Sengun` in NBA.
- A `tr` row in an English category adds Turkish stories just for that row (e.g. `yeni şarkı` in Music).
- A **Search words** cell becomes a Google News search.

### 5. TV app (optional)

`tv-app/` is a tiny Android TV app (Fire TV, Google TV) that opens PiDesk full-screen. It needs the
Android build tools; no Gradle or Android Studio.

```sh
PIDESK_URL=http://192.168.1.50:8080 sh tv-app/build.sh
adb connect <tv-ip> && adb install -r tv-app/PiDesk.apk
```

First, enable Developer options and network debugging on the TV.

- **Keep `tv-app/pidesk.keystore`.** The first build creates it, and updates must be signed with the same key.
- Google TV may warn about an unknown app. Choose *Install anyway*.

Any browser on your network can open `http://<pi-address>:8080` too, and it gets the large TV layout.

### 6. Away from home (optional)

PiDesk listens on your home network only. To reach it from anywhere, put it behind a
**Cloudflare Tunnel** with **Cloudflare Access**. That's free; log in with an emailed one-time code.

1. Run `cloudflared` on the Pi as a service.
2. Point a hostname at `http://127.0.0.1:8080`.
3. If the Wi-Fi is weak, use `--protocol http2`.

## Development

```sh
make run      # http://127.0.0.1:8090: web/ is served from disk, so edit and refresh
make test     # go vet + tests
make deploy   # build for the Pi (armv7), install over ssh, restart
make logs     # follow the Pi's log
make status   # service and memory on the Pi
make shot     # screenshot of the real Pi screen -> .cache/pi-screen.png
```

On a phone held upright the address opens a phone page (`m.html`: controls, weather, calendar, tasks, Today, scores, stocks); its "Full view" link (`?full=1`) shows the normal page. Add `?remote=1` to the address for the TV layout, `?nightclock` for a preview of the night clock, and
`?alertdemo` for sample alerts.

### Project layout

```
cmd/pidesk/          the server: HTTP API, live updates (SSE), display and kiosk control
internal/hub/        runs the data sources on schedules, with backoff and an offline disk cache
internal/providers/  one package per source: weather, calendar, news, briefing, photos, facts,
                     turkey, scores, alerts, quiz, countdown, health
internal/display/    backlight schedule, night clock, wake on touch
internal/…           config, presence (phone on Wi-Fi), Wake-on-LAN, Google Sheet reader, system stats
web/                 the page: index.html, css/, js/, fonts/ (built into the program)
deploy/              Pi install files, example config and secrets, Google Sheet templates
tv-app/              the Fire TV / Google TV app
docs/                architecture notes and the original research (other projects, mockups, measurements)
```

### On the Pi

| What | Where |
|---|---|
| Program | `~/.local/bin/pidesk` (systemd user service `pidesk`) |
| Settings | `~/.config/pidesk/config.toml` and `secrets.toml` |
| Cache, photos, log | `~/.local/state/pidesk/` |
| Kiosk | `~/.local/bin/pidesk-kiosk`, started by `~/.config/autostart/pidesk-kiosk.desktop` |

**⋯ → Developer → Exit to desktop** goes back to the desktop until the next restart, or until you open the
**PiDesk** desktop icon.

## Data sources

All free, and none needs an account except Gemini:

- **Weather and forecasts:** [Open-Meteo](https://open-meteo.com).
- **Weather alerts:** [api.weather.gov](https://www.weather.gov/documentation/services-web-api).
- **News:** RSS feeds and Google News search.
- **Sports scores:** ESPN's public scoreboards.
- **Exchange rates:** [Frankfurter](https://frankfurter.dev).
- **Stock prices:** Yahoo Finance's public chart data.
- **Turkish holidays:** [Nager.Date](https://date.nager.at).
- **Places, maps and facts:** [Wikidata](https://www.wikidata.org) and Wikimedia Commons.
- **Briefing, facts and quiz:** Google Gemini.

Fonts: Archivo and JetBrains Mono (SIL Open Font License).
