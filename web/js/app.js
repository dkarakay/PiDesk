// PiDesk dashboard. No framework, no build step: plain ES module.
import { icon } from "./icons.js";
import { setupCalendar, renderCalendar, dayEvents, setTasks } from "./calendar.js";
import { setupWeather, renderWeatherScreen } from "./weather.js";
import { renderNews, newsShown, newsHidden, newsFromBriefing, newsStep, setupNewsTabs } from "./news.js";
import { renderFacts } from "./facts.js";
import { renderCountdown, renderHealth, openAlerts } from "./extras.js";
import { renderAlerts, renderScores, tickerRates, tickerNews, renderQuiz, quizShown, quizHidden, setupQuiz } from "./extras.js";
import { setupTurkey, renderTurkey, turkeyNewsFromBriefing, turkeyNewsFromFeeds } from "./turkey.js";
import { setupStocks, renderStocks } from "./stocks.js";
import { setupBriefing, renderBriefing, briefingWeather, briefingCalendar, briefingShown, briefingHidden } from "./briefing.js";
import { setupPhotos, renderPhotos, photosShown, photosHidden, photoWeather, startMini } from "./photos.js";

const $ = (id) => document.getElementById(id);
const root = document.documentElement;
const params = new URLSearchParams(location.search);

let cfg = null;          // client config from /api/state
let version = null;      // server version; a change means "redeployed → reload"
let configJSON = "";     // config as first received; a change also means reload
const providers = {};    // id -> envelope {data, fetchedAt, stale, error}
let displayState = null; // {mode: day|night|off, awake, brightness} from the server
// Manual light/dark choice from the ◐ button; dropped at the next automatic
// change (sunrise/sunset), so the screen never stays wrong for long.
let themeOverride = null; // {theme, autoTheme}

// ---------------------------------------------------------------- clocks --

const fmt = {};
function setupClocks() {
  const tz = cfg.timezone;
  fmt.hm = new Intl.DateTimeFormat("en-GB", { timeZone: tz, hour: "2-digit", minute: "2-digit", hourCycle: "h23" });
  fmt.sec = new Intl.DateTimeFormat("en-GB", { timeZone: tz, second: "2-digit" });
  fmt.date = new Intl.DateTimeFormat("en-US", { timeZone: tz, weekday: "long", month: "long", day: "numeric" });
  fmt.day = new Intl.DateTimeFormat("en-US", { timeZone: "UTC", weekday: "short" });

  $("clock-label").textContent = cfg.location;
  $("sec").hidden = !cfg.showSeconds;
  $("zones").replaceChildren(...cfg.clocks.map((c) => {
    const el = document.createElement("div");
    el.className = "zone";
    el.innerHTML = `<span></span><b></b><span class="off"></span>`;
    el.children[0].textContent = c.label;
    c.fmt = new Intl.DateTimeFormat("en-GB", { timeZone: c.timezone, hour: "2-digit", minute: "2-digit", hourCycle: "h23" });
    c.el = el;
    return el;
  }));
}

function tzOffsetMinutes(tz, d) {
  const part = new Intl.DateTimeFormat("en-US", { timeZone: tz, timeZoneName: "shortOffset" })
    .formatToParts(d).find((p) => p.type === "timeZoneName").value; // "GMT+3", "GMT-7", "GMT+5:30"
  const m = part.match(/GMT([+-])(\d+)(?::(\d+))?/);
  return m ? (m[1] === "-" ? -1 : 1) * (Number(m[2]) * 60 + Number(m[3] || 0)) : 0;
}

let lastMinute = "";
function tick() {
  const now = new Date();
  const hm = fmt.hm.format(now);
  $("dktime").textContent = hm;
  if (hm !== lastMinute) {
    lastMinute = hm;
    renderCalendar(providers.calendar, cfg);
  }
  $("hm").textContent = hm;
  $("ph-clock").textContent = hm;
  $("ph-date").textContent = fmt.date.format(now);
  if (cfg.showSeconds) $("sec").textContent = fmt.sec.format(now).padStart(2, "0");
  $("date").textContent = fmt.date.format(now);
  const here = tzOffsetMinutes(cfg.timezone, now);
  for (const c of cfg.clocks) {
    c.el.children[1].textContent = c.fmt.format(now);
    const diff = (tzOffsetMinutes(c.timezone, now) - here) / 60;
    c.el.children[2].textContent = diff === 0 ? "" : `${diff > 0 ? "+" : ""}${diff}h`;
  }
}

function startClock() {
  tick();
  // Align to the second (or minute) boundary so the display never lags.
  const step = cfg.showSeconds ? 1000 : 60000;
  setTimeout(() => { tick(); setInterval(tick, step); }, step - (Date.now() % step) + 5);
}

// --------------------------------------------------------------- weather --

const r = (n) => Math.round(n);

function renderWeather(env) {
  const card = $("weather");
  card.classList.toggle("stale", !!env?.stale);
  const w = env?.data;
  if (!w) {
    $("w-text").textContent = env?.error ? "Weather unavailable" : "Loading…";
    return;
  }
  const today = w.days[0];
  $("weather-label").textContent = `Weather · ${cfg.location}`;
  $("w-icon").innerHTML = icon(w.current.icon);
  $("w-temp").textContent = r(w.current.temp);
  $("w-unit").textContent = w.tempUnit;
  $("w-text").textContent = w.current.text;
  $("w-hilo").textContent = `H ${r(today.high)}° · L ${r(today.low)}°`;
  $("w-wind").textContent = `Wind ${r(w.current.wind)} ${w.windUnit}`;
  $("w-days").replaceChildren(...w.days.slice(1, 5).map((d) => {
    const el = document.createElement("div");
    // Dates are local calendar days; format them as UTC so no shift happens.
    el.innerHTML = `${fmt.day.format(new Date(d.date + "T12:00:00Z"))}<b>${r(d.high)}°</b><em>${r(d.low)}°</em>`;
    return el;
  }));
}

// ----------------------------------------------------------------- theme --

function sunTimes() {
  const w = providers.weather?.data;
  if (w?.sunrise && w?.sunset) return { rise: w.sunrise * 1000, set: w.sunset * 1000 };
  return null; // no data yet: fall back to fixed hours
}

function autoTheme() {
  if (displayState) return displayState.mode === "day" && !displayState.morning ? "light" : "dark"; // dark all morning: gentler
  const sun = sunTimes();
  const now = Date.now();
  if (sun) return now >= sun.rise && now < sun.set ? "light" : "dark";
  const h = Number(fmt.hm.format(new Date()).slice(0, 2));
  return h >= 7 && h < 18 ? "light" : "dark";
}

function toggleTheme() {
  const auto = autoTheme();
  const next = root.dataset.theme === "dark" ? "light" : "dark";
  themeOverride = next === auto ? null : { theme: next, autoTheme: auto };
  applyTheme();
}

function applyTheme() {
  if (themeOverride) {
    if (themeOverride.autoTheme === autoTheme()) return setTheme(themeOverride.theme, "manual");
    themeOverride = null; // sunrise/sunset happened: back to automatic
  }
  const mode = params.get("theme") || cfg.theme;
  if (mode === "light" || mode === "dark") return setTheme(mode, "fixed");
  if (mode === "demo") return; // handled by its own timer

  const now = Date.now();
  const sun = sunTimes();
  let day;
  if (displayState) {
    // The server decides (same sunrise/sunset that drives the backlight).
    return setTheme(displayState.mode === "day" && !displayState.morning ? "light" : "dark", `display:${displayState.mode}${displayState.morning ? " morning" : ""}`);
  } else if (sun) {
    day = now >= sun.rise && now < sun.set;
  } else {
    const h = Number(fmt.hm.format(new Date()).slice(0, 2));
    day = h >= 7 && h < 18;
  }
  setTheme(day ? "light" : "dark", sun ? "sun" : "fallback");
}

function setTheme(t, why) {
  if (root.dataset.theme !== t) root.dataset.theme = t;
  if (params.has("debug")) $("mode").textContent = `${t} · ${why} · v${version}`;
}

function startTheme() {
  // First paint: no animations at all (html lacks .ready). Afterwards: slow
  // cross-fade between day and night.
  if ((params.get("theme") || cfg.theme) === "demo") {
    let i = 0;
    setTheme("dark", "demo");
    setInterval(() => setTheme(++i % 2 ? "light" : "dark", "demo"), 15000);
  } else {
    applyTheme();
    setInterval(applyTheme, 30000);
  }
  requestAnimationFrame(() => requestAnimationFrame(() => root.classList.add("ready")));
}

// -------------------------------------------------------------- rotation --
// Screens from config take turns; a tap anywhere jumps to the next one.

let rotation = [];
let current = -1;
let rotateTimer = null;

function startRotation() {
  const only = params.get("screen"); // ?screen=calendar pins one screen (handy for testing)
  rotation = cfg.screens.filter((s) => {
    if (only) return s.name === only;
    if (s.name === "calendar" && !cfg.hasCalendar) return false;
    if (s.name === "photos" && !cfg.hasPhotos) return false;
    if (s.name === "briefing" && !cfg.hasBriefing) return false;
    return document.querySelector(`[data-screen="${s.name}"]`);
  });
  // The Pi's own screen rotates through fewer screens; the rest stay a ‹ › away.
  if (!REMOTE && !only && cfg.piScreens?.length) {
    rotation = rotation.map((s) => ({ ...s, seconds: cfg.piScreens.includes(s.name) ? s.seconds : 0 }));
  }
  if (!rotation.length) rotation = [{ name: "dashboard", seconds: 60 }];
  $("dots").replaceChildren(...rotation.map(() => document.createElement("i")));
  // Long-press menus and drag-and-drop make no sense on a wall display.
  document.addEventListener("contextmenu", (e) => e.preventDefault());
  document.addEventListener("dragstart", (e) => e.preventDefault());
  document.addEventListener("selectstart", (e) => e.preventDefault());
  // Tap = next screen; swipe left = next, swipe right = previous.
  let downX = null;
  document.addEventListener("pointerdown", (e) => { downX = e.clientX; touched(); idleSoon(); });
  document.addEventListener("pointerup", (e) => {
    if (asleep()) { wake(); setIdle(false); downX = null; return; } // first touch at night only wakes the screen
    if (idle) { setIdle(false); downX = null; return; }  // first touch on the clock opens PiDesk
    if (e.target.closest("#sleepbtn")) return;        // its own handler turns the screen off
    if (!$("tools").hidden && !e.target.closest(".tools, #morebtn")) { closeTools(); downX = null; return; }
    if (e.target.closest("#brpop")) { downX = null; return; }
    if (!$("brpop").hidden && !e.target.closest("#brightbtn")) { $("brpop").hidden = true; downX = null; return; }
    if (displayState?.awake) wake();                   // keep it on while being used
    if (e.target.closest("#alerts")) { openAlerts(8000); downX = null; return; }
    if (e.target.closest(".dock, .tools, #news-tabs")) return;
    const dx = downX === null ? 0 : e.clientX - downX;
    downX = null;
    show(dx > 60 ? current - 1 : current + 1, true);
  });
  $("refresh").addEventListener("pointerup", () => { if (!asleep()) refreshNow(); });
  $("themebtn").addEventListener("pointerup", (e) => { if (!asleep()) toggleTheme(); });
  // Night (Pi screen): start it now (going to bed early); switch clock / screen off.
  // Pi only: close the full-screen display (the normal desktop shows) until a
  // restart or the PiDesk icon on the desktop.
  $("closebtn").hidden = REMOTE;
  $("termbtn").hidden = REMOTE; // both act on the Pi itself
  $("closebtn").addEventListener("pointerup", () => {
    if (asleep()) return;
    fetch("/api/kiosk/close", { method: "POST" }).catch(() => {});
  });
  // Restart Pi: tap, then tap again within 4 s.
  $("rebootbtn").hidden = REMOTE;
  let rebootArmed = null;
  $("rebootbtn").addEventListener("pointerup", async () => {
    if (asleep()) return;
    const label = $("rebootlabel");
    if (!rebootArmed) {
      label.textContent = "Tap again to restart";
      rebootArmed = setTimeout(() => { rebootArmed = null; label.textContent = "Restart Pi"; }, 4000);
      openTools();
      return;
    }
    clearTimeout(rebootArmed); rebootArmed = null;
    label.textContent = "Restarting…";
    try {
      const res = await fetch("/api/system/reboot", { method: "POST" });
      if (!res.ok) label.textContent = "Not allowed (see README)";
    } catch { /* it went down: fine */ }
    setTimeout(() => { label.textContent = "Restart Pi"; }, 5000);
  });
  $("termbtn").addEventListener("pointerup", () => {
    if (asleep()) return;
    fetch("/api/kiosk/terminal", { method: "POST" }).catch(() => {});
  });
  $("nightnow").addEventListener("pointerup", () => {
    if (asleep()) return;
    closeTools();
    fetch("/api/display/nightnow", { method: "POST" }).catch(() => {});
  });
  // Display panel (⋯ → Display): brightness − / +, night mode, night clock, theme.
  $("displaybtn").addEventListener("pointerup", () => toolsView("display"));
  $("devbtn").addEventListener("pointerup", () => toolsView("dev"));
  $("backbtn").addEventListener("pointerup", () => toolsView(""));
  $("devback").addEventListener("pointerup", () => toolsView(""));
  // Brightness: the small ☀ button opens − / + (steps of 5); closes itself.
  let brTimer = null, brSend = null, brWant = null;
  const brClose = () => { $("brpop").hidden = true; clearTimeout(brTimer); };
  const brOpen = () => { closeTools(); $("brpop").hidden = false; clearTimeout(brTimer); brTimer = setTimeout(brClose, 6000); };
  $("brightbtn").addEventListener("pointerup", () => { if (!asleep()) ($("brpop").hidden ? brOpen() : brClose()); });
  const bright = (d) => {
    if (asleep()) return;
    const n = displayState?.night || { from: "23:30", until: "07:00", clock: true, brightness: 100 };
    const cur = brWant ?? n.brightness ?? 100;
    brWant = Math.max(10, Math.min(100, Math.round((cur + d) / 5) * 5));
    for (const v of document.querySelectorAll(".brval")) v.textContent = brWant + "%";
    if ($("tools").hidden) brOpen(); else openTools(); // keep whichever is open, open
    clearTimeout(brSend); // several taps in a row: one change
    brSend = setTimeout(() => { setNight({ ...(displayState?.night || n), brightness: brWant }); brWant = null; }, 250);
  };
  // Night brightness (the night clock): each tap shows it for 5 s, then saves it.
  // Night clock (1–10 %) and morning (1–20 %) brightness: steps of 1, each
  // shown on the screen for a few seconds, then saved.
  let nbSend = null;
  const nbWant = {};
  for (const b of document.querySelectorAll(".br.nb")) b.addEventListener("pointerup", (e) => {
    e.stopPropagation();
    if (asleep()) return;
    const k = b.dataset.k, top = Number(b.dataset.max);
    const n = displayState?.night || { from: "23:30", until: "07:00", clock: true };
    nbWant[k] = Math.max(1, Math.min(top, Math.min(top, nbWant[k] ?? n[k] ?? 5) + Number(b.dataset.d)));
    $(b.dataset.v).textContent = nbWant[k] + "%";
    openTools();
    fetch("/api/display/preview", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ percent: nbWant[k] }) }).catch(() => {});
    clearTimeout(nbSend);
    nbSend = setTimeout(() => { setNight({ ...(displayState?.night || n), ...nbWant }); for (const x in nbWant) delete nbWant[x]; }, 400);
  });
  for (const b of document.querySelectorAll(".br:not(.nb)")) b.addEventListener("pointerup", (e) => { e.stopPropagation(); bright(Number(b.dataset.d)); });
  // Reload page: only this screen starts over (no new data is fetched).
  $("reloadbtn").addEventListener("pointerup", () => { if (!asleep()) setTimeout(() => location.reload(), 200); });
  $("nightstyle").addEventListener("pointerup", () => {
    if (asleep()) return;
    const n = displayState?.night || { from: "23:30", until: "07:00", clock: true };
    setNight({ ...n, clock: !n.clock });
  });
  // On the news screen the arrows first go through the topics.
  const arrow = (d) => {
    if (asleep()) return;
    if (rotation[current]?.name === "news" && newsStep(d)) { show(current, true); return; }
    show(current + d, true);
  };
  $("prevbtn").addEventListener("pointerup", () => arrow(-1));
  $("nextbtn").addEventListener("pointerup", () => arrow(1));
  $("homebtn").addEventListener("pointerup", () => {
    if (asleep()) return;
    const home = rotation.findIndex((s) => s.name === "dashboard");
    show(home < 0 ? 0 : home, true);
  });
  setupNewsTabs();
  // Keyboard / TV remote: ◀ ▶ (and ▲ ▼) switch screens, OK / Enter = next,
  // Home or Backspace = main page.
  // Keyboard / TV remote: ◀ ▶ switch screens; ▲ ▼ highlight a button on the
  // right (‹ › ⌂ ⋯, or the ⋯ menu's items when it is open) and OK presses it;
  // with nothing highlighted OK goes to the next screen. Back / Esc closes the
  // menu or the highlight. Media keys are left alone (they control the
  // content playing behind).
  document.addEventListener("keydown", (e) => {
    if (asleep()) { wake(); return; }
    const k = e.key;
    if (k === "ArrowRight") { closeTools(); keyFocus(null); arrow(1); }
    else if (k === "ArrowLeft") { closeTools(); keyFocus(null); arrow(-1); }
    else if (k === "ArrowDown") moveFocus(1);
    else if (k === "ArrowUp") moveFocus(-1);
    else if (k === "Enter" || k === " ") {
      if (focused) press(focused);
      else arrow(1);
    }
    else if (k === "Escape" || k === "Backspace" || k === "GoBack" || k === "BrowserBack") { if (!pideskBack()) return; }
    else if (k === "Home" || k === "h") press($("homebtn"));
    else if (k === "ContextMenu" || k === "m") pideskMenu();
    else return;
    e.preventDefault();
  });
  $("morebtn").addEventListener("pointerup", () => { if (!asleep()) ($("tools").hidden ? openTools() : closeTools()); });
  // Most buttons close the menu; the panel switches, brightness and the toggles keep it open.
  for (const b of $("tools").querySelectorAll("button:not(#pcbtn):not(#llmbtn):not(#displaybtn):not(#devbtn):not(.back):not(#nightstyle):not(#themebtn):not(#rebootbtn):not(.br)")) b.addEventListener("pointerup", () => setTimeout(closeTools, 300));
  for (const id of ["nightstyle", "themebtn"]) $(id).addEventListener("pointerup", () => openTools());
  setupPC();
  setupLLM();
  $("sleepbtn").addEventListener("pointerup", () => {
    if (!asleep()) fetch("/api/display/sleep", { method: "POST" }).catch(() => {});
  });
  $("statsbtn").addEventListener("pointerup", () => { if (!asleep()) setStats(!statsOn); });
  $("guestbtn").addEventListener("pointerup", () => { if (!asleep()) fetch("/api/display/guest", { method: "POST" }).catch(() => {}); });
  $("pinbtn").addEventListener("pointerup", () => { if (!asleep()) setPinned(!pinned); });
  setPinned(pinned);
  show(0);
}

// ------------------------------------------------------------ test overlay --

// Tools panel (⋯): closes itself after a while, or on any tap elsewhere.
let toolsTimer = null;
// --- keyboard / remote highlight ---------------------------------------

let focused = null;
let focusTimer = null;

function focusables() {
  if (!$("tools").hidden) return [...$("tools").querySelectorAll("button")].filter((b) => !b.hidden && b.offsetParent !== null); // only the visible panel
  const alerts = [...$("alerts").children].some((c) => !c.hidden) ? ["alerts"] : [];
  return ["prevbtn", "nextbtn", ...alerts, "homebtn", "morebtn"].map($);
}

function keyFocus(el) {
  focused?.classList.remove("kfocus");
  focused = el;
  el?.classList.add("kfocus");
  clearTimeout(focusTimer);
  if (el) focusTimer = setTimeout(() => keyFocus(null), 10000); // fades after 10 s
}

function moveFocus(d) {
  const list = focusables();
  let i = list.indexOf(focused);
  if (i < 0) i = d > 0 ? -1 : list.length; // first ▼ = top button, first ▲ = bottom (⋯)
  keyFocus(list[(i + d + list.length) % list.length]);
  if (!$("tools").hidden) { clearTimeout(toolsTimer); toolsTimer = setTimeout(closeTools, 15000); }
}

function press(el) {
  el.dispatchEvent(new Event("pointerup", { bubbles: true }));
  if (el.id === "morebtn" || el.id === "displaybtn" || el.id === "devbtn" || el.classList.contains("back")) {
    setTimeout(() => { if (!$("tools").hidden) keyFocus(focusables()[0]); }, 50);
  } else if ($("tools").contains(el)) {
    setTimeout(() => { if ($("tools").hidden) keyFocus($("morebtn")); }, 400);
  } else {
    keyFocus(el);
  }
}

// Back on the remote (called by the TV app): true if it closed something.
function pideskBack() {
  if ($("tools").dataset.view) { toolsView(""); keyFocus(focusables()[0]); return true; }
  if (!$("tools").hidden) { closeTools(); keyFocus($("morebtn")); return true; }
  if (focused) { keyFocus(null); return true; }
  return false;
}
// ☰ on the remote: open / close the ⋯ menu.
function pideskMenu() {
  press($("morebtn"));
}
window.pideskBack = pideskBack;
window.pideskMenu = pideskMenu;

function openTools() {
  $("tools").hidden = false;
  clearTimeout(toolsTimer);
  toolsTimer = setTimeout(closeTools, 8000);
}
// The ⋯ menu shows one list at a time: "" (main), "display" or "dev".
function toolsView(v) {
  $("tools").dataset.view = v;
  openTools();
}
function closeTools() {
  if ($("tools").contains(focused)) keyFocus(null);
  $("tools").hidden = true;
  $("tools").dataset.view = "";
  clearTimeout(toolsTimer);
}

// Power/CPU details, toggled by the ⚡ button. The choice is remembered;
// display.show_stats in config.toml sets the default.
let statsOn = false;
const statsKey = () => (REMOTE ? "pidesk.stats.remote" : "pidesk.stats2"); // TV / PC remember their own choice
let statsTimer = null;

function setStats(on) {
  statsOn = on;
  localStorage.setItem(statsKey(), on ? "1" : "0");
  $("statsbtn").classList.toggle("on", on);
  $("stats").hidden = !on;
  clearInterval(statsTimer);
  if (on) statsTimer = startStats();
}

function startStats() {
  const el = $("stats");
  const up = (s) => { const h = Math.floor(s / 3600), m = Math.floor(s / 60) % 60; return h ? `${h}h${m}m` : `${m}m`; };
  const poll = async () => {
    try {
      const s = await (await fetch("/api/sys", { cache: "no-store" })).json();
      const flags = parseInt(s.throttled || "0", 16);
      const pw = s.underVoltNow ? '<b class="bad">LOW NOW</b>' : '<b class="ok">ok</b>';
      el.innerHTML =
        `power ${pw}  low-sec ${s.underVoltHits}  flags ${s.throttled || "?"}${flags & 0x4 ? " throttled" : ""}\n` +
        `cpu ${s.cpuPercent.toFixed(0)}% ${s.freqMHz}MHz  ${s.tempC.toFixed(1)}°C  load ${s.load1}  ` +
        `mem ${s.memUsedMB}/${s.memTotalMB}MB  up ${up(s.uptimeSec)}`;
    } catch { el.textContent = "stats: no data"; }
  };
  poll();
  return setInterval(poll, 2000);
}

// ------------------------------------------------------- the PC's LLM --
// Start / stop the local LLM on the PC (it wakes the PC first). A helper on
// the PC does the work; the button shows how far it got.

const LLM_LABELS = {
  off: "Start LLM", waking: "Waking PC…", starting: "LLM starting…",
  ready: "LLM ready · tap to stop", stopping: "Stopping LLM…",
};
let llmState = "off";
let llmTimer = null;

async function llmStatus() {
  clearTimeout(llmTimer);
  try {
    const st = await (await fetch("/api/llm")).json();
    llmState = st.state;
    $("llmlabel").textContent = st.error && st.state === "off" ? `${st.error} · retry` : (LLM_LABELS[st.state] || "Start LLM");
    $("llmbtn").classList.toggle("pc-on", st.state === "ready");
    $("llmbtn").classList.toggle("busy", ["waking", "starting", "stopping"].includes(st.state));
  } catch {}
  // While the menu is open, follow along.
  if (!$("tools").hidden) llmTimer = setTimeout(llmStatus, 3000);
}

function setupLLM() {
  if (!cfg.llm) return;
  $("llmbtn").hidden = false;
  $("morebtn").addEventListener("pointerup", () => { if (!$("tools").hidden) llmStatus(); });
  $("llmbtn").addEventListener("pointerup", async () => {
    if (asleep() || !["off", "ready"].includes(llmState)) return;
    const cmd = llmState === "ready" ? "stop" : "start";
    if (cmd === "stop" && !confirm("Stop the LLM? (frees the GPU)")) return;
    clearTimeout(toolsTimer);
    toolsTimer = setTimeout(closeTools, 60000); // a minute to watch it start
    $("llmlabel").textContent = cmd === "start" ? "Asking…" : "Stopping LLM…";
    await fetch(`/api/llm/${cmd}`, { method: "POST" }).catch(() => {});
    llmStatus();
  });
}

// ------------------------------------------------------------ wake the PC --

let pcBusy = false;

async function pcStatus() {
  try {
    const st = await (await fetch("/api/pc")).json();
    if (!pcBusy) {
      $("pclabel").textContent = st.known ? (st.online ? `${st.name} is on` : `Wake ${st.name}`) : `Wake ${st.name}`;
      $("pcbtn").classList.toggle("pc-on", !!st.online);
    }
    return st;
  } catch { return null; }
}

function setupPC() {
  if (!cfg.pc) return;
  $("pcbtn").hidden = false;
  $("pclabel").textContent = `Wake ${cfg.pc}`;
  $("morebtn").addEventListener("pointerup", () => { if (!$("tools").hidden) pcStatus(); });
  $("pcbtn").addEventListener("pointerup", async () => {
    if (asleep() || pcBusy) return;
    // Over the internet (not the Pi or the home network), ask first.
    const away = !/^(localhost|127\.|192\.168\.|10\.|172\.(1[6-9]|2\d|3[01])\.)/.test(location.hostname);
    if (away && !confirm(`Wake ${cfg.pc}?`)) return;
    const btn = $("pcbtn");
    pcBusy = true;
    btn.classList.add("busy");
    $("pclabel").textContent = "Waking…";
    clearTimeout(toolsTimer); // keep the menu open while it wakes
    const ok = await fetch("/api/pc/wake", { method: "POST" }).then((r) => r.ok).catch(() => false);
    if (!ok) { $("pclabel").textContent = "Could not send"; done(); return; }
    // Check every 5 s for up to 2 minutes whether it came up.
    for (let i = 0; i < 24 && !$("tools").hidden; i++) {
      await new Promise((r) => setTimeout(r, 5000));
      const st = await (await fetch("/api/pc").catch(() => null))?.json?.().catch(() => null);
      if (st?.online) { $("pclabel").textContent = `${st.name} is on ✓`; btn.classList.add("pc-on"); break; }
      if (st && !st.known) { $("pclabel").textContent = "Sent ✓"; break; }
    }
    done();
    function done() {
      pcBusy = false;
      btn.classList.remove("busy");
      toolsTimer = setTimeout(closeTools, 4000);
    }
  });
}

// ------------------------------------------------------------- night mode --

// Opened on a PC, phone or TV instead of the Pi's own 800×480 screen: scale
// the page up to fill the window, and leave the Pi's screen alone (no
// screen-off at night, touches don't switch the Pi's backlight on).
// ?remote=1 / ?remote=0 forces either way.
const REMOTE = (() => {
  const q = new URLSearchParams(location.search).get("remote");
  if (q !== null) return q !== "0";
  return !(innerWidth === 800 && innerHeight === 480);
})();

// The canvas is 480–576 px tall (576 on a TV: text ~15% smaller than a plain
// zoom of the Pi's page, so more fits) and as wide as the window's shape.
// TVs report a small (e.g. 960×540) screen with doubled pixels, so they are
// recognised by name (Fire TV models start with "AFT") or ?tv=1.
const TV = new URLSearchParams(location.search).has("tv") || /\bAFT|Android TV|SMART-TV|SmartTV|BRAVIA|GoogleTV|CrKey|\bonn\b|Streaming Device|Chromecast/i.test(navigator.userAgent);

function fitWindow() {
  const H = TV ? 620 : Math.round(Math.max(480, Math.min(576, innerHeight / 1.8)));
  const W = Math.max(800, Math.round(H * innerWidth / innerHeight));
  const k = Math.min(innerWidth / W, innerHeight / H);
  const x = (innerWidth - W * k) / 2, y = (innerHeight - H * k) / 2;
  root.style.setProperty("--W", W + "px");
  root.style.setProperty("--H", H + "px");
  document.body.style.transform = `translate(${x}px, ${y}px) scale(${k})`;
}
if (REMOTE) {
  document.documentElement.classList.add("remote");
  // TV / web: alerts are small icons in the dock (lots of room there), not over the page.
  $("dock").insertBefore($("alerts"), $("homebtn"));
  $("alerts").classList.add("in-dock");
  if (TV) document.documentElement.classList.add("tv");
  fitWindow();
  addEventListener("resize", fitWindow);
  // Browsers allow full screen only after a tap/click: the first one goes
  // full screen (Esc / back leaves it).
  addEventListener("pointerup", () => {
    if (!document.fullscreenElement) document.documentElement.requestFullscreen?.().catch(() => {});
  }, { once: true });
}

const asleep = () => !REMOTE && (displayState?.mode === "off" || displayState?.mode === "clock");

function wake() {
  if (REMOTE) return;
  fetch("/api/display/wake", { method: "POST" }).catch(() => {});
}

// On the Pi every touch tells the server, whatever this page believes the
// screen is doing: someone is here (ends "away" and a dark screen). At most
// every 3 s.
let lastTouch = 0;
function touched() {
  if (REMOTE || Date.now() - lastTouch < 3000) return;
  lastTouch = Date.now();
  wake();
}

// Watchdog check-in (the server restarts Chromium if these stop).
if (!REMOTE) {
  const alive = () => fetch("/api/kiosk/alive", { method: "POST" }).catch(() => {});
  alive();
  setInterval(alive, 60000);
}

function applyDisplay(st) {
  if (params.has("nightclock")) st = { ...st, mode: "clock" }; // preview: ?nightclock&remote=0
  const wasAsleep = asleep();
  const guestChanged = !!st?.guest !== !!displayState?.guest;
  displayState = st;
  $("guestlabel").textContent = st?.guest ? "Show Stocks (1 hour)" : "Hide Stocks now";
  $("guestbtn").classList.toggle("on", !st?.guest);
  if (guestChanged && current >= 0 && !asleep()) show(current); // leave a page that is now hidden
  applyTheme();
  document.body.classList.toggle("asleep", asleep());
  nightLabels(st?.night);
  showClock();
  if (asleep()) {
    clearTimeout(rotateTimer); // nothing to rotate in the dark
  } else if (wasAsleep && rotation.length) {
    show(pinned ? current : 0); // woke up: start from the dashboard (or the page it stays on)
  }
}

// Screens that need to know when they appear/disappear.
const hooks = {
  news: { shown: newsShown, hidden: newsHidden },
  photos: { shown: photosShown, hidden: photosHidden },
  briefing: { shown: () => { briefingShown(); quizShown(); }, hidden: () => { briefingHidden(); quizHidden(); } },
};

// A screen picked by touch stays at least this long (seconds) before rotation
// resumes. Screens with seconds = 0 are on demand: reached with ‹ ›, and left
// after this long without a touch.
const PICKED_SECONDS = 60;

// Next screen that takes part in the automatic rotation.
function nextAuto(from) {
  for (let k = 1; k <= rotation.length; k++) {
    const j = (from + k) % rotation.length;
    if (rotation[j].seconds > 0 && !hiddenNow(rotation[j].name)) return j;
  }
  return from;
}

// Guest mode (⋯ menu, on every screen at once) skips private pages.
const GUEST_HIDES = ["stocks"];
const hiddenNow = (name) => !!displayState?.guest && GUEST_HIDES.includes(name);

function show(i, picked = false) {
  const prev = rotation[current]?.name;
  const dir = i === current - 1 ? -1 : 1;
  for (let k = 0; k < rotation.length && hiddenNow(rotation[(i + rotation.length) % rotation.length].name); k++) i += dir;
  current = (i + rotation.length) % rotation.length;
  const s = rotation[current];
  if (prev !== s.name) {
    hooks[prev]?.hidden();
    hooks[s.name]?.shown();
  }
  for (const el of document.querySelectorAll(".screen")) el.classList.toggle("active", el.dataset.screen === s.name);
  document.body.dataset.screen = s.name;
  [...$("dots").children].forEach((d, j) => { d.classList.toggle("on", j === current); d.hidden = hiddenNow(rotation[j].name); });
  clearTimeout(rotateTimer);
  if (rotation.length > 1 && !asleep() && !pinned && !idle) {
    const secs = picked || !s.seconds ? Math.max(s.seconds, PICKED_SECONDS) : s.seconds;
    rotateTimer = setTimeout(() => show(nextAuto(current)), secs * 1000);
  }
}

// "Stay on this page" (⋯ menu): no automatic page changes until turned off,
// e.g. the clock during a meeting. Taps and swipes still change the page.
// Remembered on this device.
let pinned = localStorage.getItem("pidesk.pinned") === "1";
function setPinned(on) {
  pinned = on;
  localStorage.setItem("pidesk.pinned", on ? "1" : "0");
  $("pinbtn").classList.toggle("on", on);
  $("pinlabel").textContent = on ? "Staying on this page" : "Stay on this page";
  $("dots").classList.toggle("pinned", on);
  if (rotation.length && current >= 0) show(current);
}

// Refresh button: ask the server to fetch everything now, then reload the page
// (which also picks up any config/secrets change).
async function refreshNow() {
  const btn = $("refresh");
  if (btn.classList.contains("spin")) return;
  btn.classList.add("spin");
  try { await fetch("/api/refresh", { method: "POST" }); } catch { /* reload anyway */ }
  setTimeout(() => location.reload(), 4000); // give the fetches a moment to land
}

// ------------------------------------------------------------------ data --

const renderers = {
  weather: (env) => { renderWeather(env); renderWeatherScreen(env, cfg); photoWeather(env, icon); briefingWeather(env); },
  calendar: (env) => { renderCalendar(env, cfg); briefingCalendar(env); },
  news: (env) => { renderNews(env); turkeyNewsFromFeeds(env); },
  photos: renderPhotos,
  facts: renderFacts,
  briefing: (env) => { renderBriefing(env); newsFromBriefing(env?.data); turkeyNewsFromBriefing(env?.data); tickerNews(env?.data); },
  turkey: (env) => { renderTurkey(env); tickerRates(env); },
  stocks: (env) => renderStocks(env),
  alerts: renderAlerts,
  scores: renderScores,
  tasks: (env) => { setTasks(env, redrawDays); redrawDays(); },
  countdown: renderCountdown,
  health: renderHealth,
  quiz: renderQuiz,
};

// Tasks sit among the calendar's events: redraw both when either changes.
function redrawDays() { renderCalendar(providers.calendar, cfg); briefingCalendar(providers.calendar); }

function update(id, env) {
  providers[id] = env;
  renderers[id]?.(env);
  if (id === "weather") applyTheme();
}

async function loadState() {
  const res = await fetch("/api/state", { cache: "no-store" });
  if (!res.ok) throw new Error(`state: HTTP ${res.status}`);
  return res.json();
}

function connectEvents() {
  const es = new EventSource("/events");
  es.addEventListener("display", (e) => applyDisplay(JSON.parse(e.data)));
  es.addEventListener("update", (e) => {
    const u = JSON.parse(e.data);
    update(u.id, u.envelope);
  });
  // After a reconnect (server restart / redeploy), resync and reload if the
  // server is a new version.
  let opened = false;
  es.addEventListener("open", async () => {
    if (!opened) { opened = true; return; }
    try {
      const s = await loadState();
      // New program version, or settings changed (e.g. a calendar was added): start fresh.
      if (s.version !== version || JSON.stringify(s.config) !== configJSON) return location.reload();
      for (const [id, env] of Object.entries(s.providers)) update(id, env);
      applyDisplay(s.display);
    } catch { /* EventSource will retry */ }
  });
}

async function main() {
  let s;
  for (let attempt = 0; ; attempt++) {
    try { s = await loadState(); break; }
    catch { await new Promise((ok) => setTimeout(ok, Math.min(1000 * 2 ** attempt, 10000))); }
  }
  configJSON = JSON.stringify(s.config); // snapshot before the page decorates cfg
  cfg = s.config;
  version = s.version;
  setupClocks();
  setupCalendar(cfg);
  setupWeather(cfg);
  setupPhotos(cfg);
  setupBriefing(cfg);
  setupTurkey(cfg);
  setupStocks();
  setupQuiz();
  displayState = s.display?.mode ? s.display : null;
  for (const [id, env] of Object.entries(s.providers)) update(id, env);
  if (!providers.weather) renderWeather(null);
  if (!providers.news) renderNews(null);
  renderCalendar(providers.calendar, cfg);
  startClock();
  startTheme();
  startRotation();
  startMini(cfg);
  const saved = localStorage.getItem(statsKey());
  setStats(saved === null ? !!cfg.showStats && !REMOTE : saved === "1"); // TV / PC: off unless turned on there
  if (displayState) applyDisplay(displayState);
  connectEvents();
}

main();

// ------------------------------------------------------------ night clock --
// At night the Pi shows only a big, dim, warm clock (and the next thing on
// the calendar). A touch brings the normal screen back for a few minutes.

// By day the Pi's screen shows the same clock (in normal colors, with
// seconds) whenever nobody has touched it for IDLE_MS; a touch opens PiDesk.
const IDLE_MS = 3 * 60 * 1000;
let idle = !REMOTE; // the Pi starts on the clock
let idleTimer = null;
function setIdle(on) {
  if (REMOTE || on === idle) return;
  idle = on;
  if (on) closeTools();
  showClock();
  if (!on) { idleSoon(); if (rotation.length) show(pinned ? current : 0); }
  else clearTimeout(rotateTimer);
}
function idleSoon() {
  clearTimeout(idleTimer);
  if (!REMOTE) idleTimer = setTimeout(() => { if (!pinned) setIdle(true); else idleSoon(); }, IDLE_MS);
}
function showClock() {
  const night = !REMOTE && displayState?.mode === "clock";
  const day = !REMOTE && idle && !asleep();
  $("nightclock").hidden = !(night || day);
  $("nightclock").classList.toggle("day", day && !night);
  document.body.classList.toggle("idle", day);
  nightClock();
}

let ncTimer = null;
function nightClock() {
  clearTimeout(ncTimer);
  if ($("nightclock").hidden) return;
  const day = $("nightclock").classList.contains("day");
  const now = new Date();
  ncTimer = setTimeout(nightClock, day ? 1000 - now.getMilliseconds() + 5 : 20000); // first: the clock keeps ticking even if the line below fails
  $("nc-time").textContent = new Intl.DateTimeFormat("en-GB", { timeZone: cfg.timezone, hour: "2-digit", minute: "2-digit", hourCycle: "h23" }).format(now);
  if (day) {
    $("nc-sec").textContent = new Intl.DateTimeFormat("en-GB", { timeZone: cfg.timezone, second: "2-digit" }).format(now).padStart(2, "0");
    const date = new Intl.DateTimeFormat("en-US", { timeZone: cfg.timezone, weekday: "long", month: "long", day: "numeric" }).format(now);
    if ($("nc-date").textContent !== date) $("nc-date").textContent = date;
    if (now.getSeconds() % 20 && $("nc-line").textContent) return; // the line below: every 20 s
  }
  const parts = [];
  const w = providers.weather?.data;
  if (w) parts.push(`${Math.round(w.current.temp)}°`);
  // The next timed event: later today, or tomorrow when it is still evening.
  const hour = Number(new Intl.DateTimeFormat("en-GB", { timeZone: cfg.timezone, hour: "2-digit", hourCycle: "h23" }).format(now));
  const timed = (d) => (dayEvents(providers.calendar, d) || []).find((e) => !e.task && e.time && !e.past && e.time !== "All day" && !e.time.startsWith("…"));
  try {
    let d = 0, ev = timed(0);
    if (!ev && hour >= 12) { d = 1; ev = timed(1); }
    if (ev) parts.push(`${d ? "Tomorrow" : "Today"} ${ev.time} · ${ev.title}`);
  } catch { /* the time matters more than the event line */ }
  $("nc-line").textContent = parts.join("  ·  ");
}

// ------------------------------------------------------ night (⋯ menu) --
function nightLabels(n) {
  $("nightnowlabel").textContent = displayState?.nightNow ? "Night mode: on" : "Night mode: off";
  $("nightnow").classList.toggle("on", !!displayState?.nightNow);
  if (!n) return;
  $("nightstylelabel").textContent = n.clock ? "At night: clock" : "At night: screen off";
  if (n.brightness) for (const v of document.querySelectorAll(".brval")) v.textContent = `${n.brightness}%`;
  if (n.clockBrightness) $("nbval").textContent = `${n.clockBrightness}%`;
  if (n.morningBrightness) $("mbval").textContent = `${n.morningBrightness}%`;
}

async function setNight(n) {
  clearTimeout(toolsTimer); // keep the menu open while choosing
  const r = await fetch("/api/display/night", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(n) }).catch(() => null);
  if (r?.ok) {
    const saved = await r.json();
    displayState = { ...(displayState || {}), night: saved };
    nightLabels(saved);
  }
}
