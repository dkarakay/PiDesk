// PiDesk on a phone held upright: one scrolling page with the controls
// (wake the PC, start the LLM, night mode, Stocks, the Pi's screen) and
// compact cards. Same data and live updates as the full page.
import { icon as iconBody } from "./icons.js";
const icon = (name) => `<svg viewBox="0 0 64 64">${iconBody(name)}</svg>`;

const $ = (id) => document.getElementById(id);
const el = (tag, cls, text) => {
  const e = document.createElement(tag);
  if (cls) e.className = cls;
  if (text != null) e.textContent = text;
  return e;
};

let cfg = {};
let display = {};
const data = {};
let version = "";

// --------------------------------------------------------------- formats --
let F = {};
function formats() {
  const tz = cfg.timezone;
  F = {
    hm: new Intl.DateTimeFormat("en-GB", { timeZone: tz, hour: "2-digit", minute: "2-digit", hourCycle: "h23" }),
    hour: new Intl.DateTimeFormat("en-GB", { timeZone: tz, hour: "2-digit", hourCycle: "h23" }),
    date: new Intl.DateTimeFormat("en-US", { timeZone: tz, weekday: "long", month: "long", day: "numeric" }),
    wd: new Intl.DateTimeFormat("en-US", { timeZone: "UTC", weekday: "short" }),
    day: new Intl.DateTimeFormat("en-CA", { timeZone: tz }), // YYYY-MM-DD
    md: new Intl.DateTimeFormat("en-US", { timeZone: tz, weekday: "short", month: "short", day: "numeric" }),
  };
}
const today = (plus = 0) => F.day.format(new Date(Date.now() + plus * 86400000));

function tick() {
  const now = new Date();
  $("m-time").textContent = F.hm.format(now);
  $("m-date").textContent = F.date.format(now);
}

// --------------------------------------------------------------- theme --
function theme() {
  const w = data.weather;
  let dark = true;
  if (cfg.theme === "light") dark = false;
  else if (cfg.theme !== "dark") {
    const now = Date.now() / 1000;
    dark = w?.sunrise ? !(now >= w.sunrise && now < w.sunset) : true;
    if (display.mode === "day" && !display.morning) dark = false;
    if (display.morning) dark = true;
  }
  document.documentElement.dataset.theme = dark ? "dark" : "light";
}

// ------------------------------------------------------------- weather --
function weather() {
  const w = data.weather;
  const box = $("m-weather");
  if (!w?.current) { box.hidden = true; $("m-now").replaceChildren(); return; }
  box.hidden = false;
  const u = w.tempUnit === "fahrenheit" || w.tempUnit === "°F" ? "°" : "°";
  const now = el("div", "m-now-in");
  const ic = el("span", "m-ic");
  ic.innerHTML = icon(w.current.icon);
  now.append(ic, el("b", "num", Math.round(w.current.temp) + u));
  const d0 = w.days?.[0];
  now.append(el("small", "", `${w.current.text}${d0 ? ` · H${Math.round(d0.high)} L${Math.round(d0.low)}` : ""}`));
  $("m-now").replaceChildren(now);

  const nowS = Date.now() / 1000;
  $("m-hours").replaceChildren(...(w.hours || []).filter((h) => h.time > nowS - 3600).slice(0, 12).map((h, i) => {
    const c = el("div", "m-hour");
    const i2 = el("span", "m-ic");
    i2.innerHTML = icon(h.icon);
    c.append(el("small", "", i === 0 ? "Now" : F.hour.format(new Date(h.time * 1000))), i2, el("b", "num", Math.round(h.temp) + "°"));
    if (h.precipProb >= 20) c.append(el("small", "m-rain", h.precipProb + "%"));
    return c;
  }));
  $("m-days").replaceChildren(...(w.days || []).slice(0, 7).map((d, i) => {
    const r = el("div", "m-day");
    const i2 = el("span", "m-ic");
    i2.innerHTML = icon(d.icon);
    r.append(el("span", "m-dn", i === 0 ? "Today" : F.wd.format(new Date(d.date + "T12:00:00Z"))), i2,
      el("span", "m-rain", d.precipProb >= 20 ? d.precipProb + "%" : ""),
      el("span", "num m-lo", Math.round(d.low) + "°"), el("span", "num m-hi", Math.round(d.high) + "°"));
    return r;
  }));
}

function alerts() {
  const list = (data.alerts?.items || []).filter((a) => !a.ends || a.ends * 1000 > Date.now());
  $("m-alert").hidden = !list.length;
  if (list.length) $("m-alert").textContent = "⚠ " + list.map((a) => a.event).join(" · ");
}

// ------------------------------------------------------------ calendar --
function calendar() {
  const ev = data.calendar?.events;
  const box = $("m-cal");
  if (!cfg.hasCalendar || !ev) { box.hidden = true; return; }
  const nowS = Date.now() / 1000;
  const upcoming = ev.filter((e) => (e.end || e.start) > nowS).slice(0, 8);
  box.hidden = false;
  if (!upcoming.length) { $("m-cal-list").replaceChildren(el("li", "m-muted", "Nothing coming up")); return; }
  const t0 = today(), t1 = today(1);
  $("m-cal-list").replaceChildren(...upcoming.map((e) => {
    const li = el("li");
    const when = e.day === t0 ? "Today" : e.day === t1 ? "Tomorrow" : F.md.format(new Date(e.start * 1000));
    li.append(el("span", "m-when", when + (e.allDay ? "" : " " + F.hm.format(new Date(e.start * 1000)))), el("span", "", e.title));
    if (e.color) li.style.borderLeftColor = e.color;
    return li;
  }));
}

function tasks() {
  const items = data.tasks?.items || [];
  $("m-tasks").hidden = !items.length;
  $("m-tasks-list").replaceChildren(...items.slice(0, 8).map((t) => {
    const li = el("li");
    li.append(el("span", "m-when", t.due ? t.due.slice(5) : (t.listName || "")), el("span", "", t.title));
    return li;
  }));
}

// ------------------------------------------------------------ briefing --
const openTopics = new Set();
function briefing() {
  const b = data.briefing;
  const box = $("m-brief");
  if (!b?.topics?.length) { box.hidden = true; return; }
  box.hidden = false;
  $("m-over").textContent = b.overview || "";
  $("m-topics").replaceChildren(...b.topics.filter((t) => t.items?.length).map((t) => {
    const d = el("details", "m-topic");
    d.open = openTopics.has(t.topic);
    d.addEventListener("toggle", () => (d.open ? openTopics.add(t.topic) : openTopics.delete(t.topic)));
    const s = el("summary");
    s.append(el("b", "", t.topic), el("span", "m-muted", t.items[0].headline));
    d.append(s);
    for (const it of t.items) {
      const p = el("div", "m-story");
      p.append(el("b", "", it.headline), el("p", "", it.summary));
      d.append(p);
    }
    return d;
  }));
}

// -------------------------------------------------------------- scores --
function scores() {
  const leagues = data.scores?.leagues || [];
  $("m-scores").hidden = !leagues.length;
  const time = (s) => F.hm.format(new Date(s * 1000));
  $("m-score-list").replaceChildren(...leagues.map((l) => {
    const sec = el("div", "m-league");
    sec.append(el("h3", "", l.name));
    for (const g of l.games) {
      const r = el("div", "m-game" + (g.fav ? " fav" : "") + (g.state === "in" ? " live" : ""));
      if (g.text) r.append(el("span", "", g.text));
      else {
        const score = g.state === "pre" ? time(g.start) : `${g.awayScore ?? ""} – ${g.homeScore ?? ""}`;
        r.append(el("span", "m-team", g.away), el("b", "num", score), el("span", "m-team r", g.home));
      }
      r.append(el("small", "m-muted", g.state === "pre" ? "" : g.detail || ""));
      sec.append(r);
    }
    return sec;
  }));
}

// -------------------------------------------------------------- stocks --
function money(v, cur = "USD") {
  try { return new Intl.NumberFormat("en-US", { style: "currency", currency: cur, maximumFractionDigits: 0 }).format(v); } catch { return Math.round(v); }
}
const pct = (p) => (p >= 0 ? "+" : "") + p.toFixed(2) + "%";
function stocks() {
  const s = data.stocks;
  const hide = !!display.guest;
  if (hide || !s?.holdings?.length) { $("m-stock").hidden = true; return; }
  $("m-stock").hidden = false;
  const t = s.total;
  $("m-total").replaceChildren(el("b", "num", money(t.value)), el("span", "num " + (t.day >= 0 ? "up" : "down"), `${t.day >= 0 ? "+" : ""}${money(t.day)} (${pct(t.dayPct)}) today`));
  $("m-hold").replaceChildren(...s.holdings.map((h) => {
    const li = el("li", "m-h");
    li.append(el("b", "", h.symbol), el("span", "num", money(h.value, "USD")), el("span", "num " + (h.dayPct >= 0 ? "up" : "down"), pct(h.dayPct)));
    return li;
  }));
}

// ------------------------------------------------------------ controls --
function controls() {
  $("m-night-l").textContent = display.nightNow ? "Night mode: on" : "Night mode now";
  $("m-night").classList.toggle("on", !!display.nightNow);
  stocks();
  theme();
}

const LLM = { off: "Start LLM", waking: "Waking PC…", starting: "LLM starting…", ready: "LLM ready · stop", stopping: "Stopping…" };
let llmState = "off";
let llmTimer = null;
async function llm() {
  clearTimeout(llmTimer);
  try {
    const st = await (await fetch("/api/llm")).json();
    llmState = st.state;
    $("m-llm-l").textContent = st.error && st.state === "off" ? "Retry LLM" : LLM[st.state] || "Start LLM";
    $("m-llm").classList.toggle("on", st.state === "ready");
    $("m-llm").classList.toggle("busy", ["waking", "starting", "stopping"].includes(st.state));
    $("m-chat").hidden = st.state !== "ready";
    llmTimer = setTimeout(llm, ["waking", "starting", "stopping"].includes(st.state) ? 3000 : 20000);
  } catch { llmTimer = setTimeout(llm, 20000); }
}

async function pc() {
  try {
    const st = await (await fetch("/api/pc")).json();
    $("m-pc-l").textContent = st.online ? `${st.name} is on` : `Wake ${st.name}`;
    $("m-pc").classList.toggle("on", !!st.online);
  } catch {}
}

function wire() {
  const post = (u) => fetch(u, { method: "POST" }).catch(() => {});
  if (cfg.pc) {
    $("m-pc").hidden = false;
    pc();
    setInterval(pc, 30000);
    $("m-pc").onclick = async () => {
      if (!confirm(`Wake ${cfg.pc}?`)) return;
      $("m-pc-l").textContent = "Waking…";
      await post("/api/pc/wake");
      for (let i = 0; i < 24; i++) { await new Promise((r) => setTimeout(r, 5000)); await pc(); if ($("m-pc").classList.contains("on")) break; }
    };
  }
  if (cfg.llm) {
    $("m-llm").hidden = false;
    llm();
    $("m-llm").onclick = async () => {
      if (!["off", "ready"].includes(llmState)) return;
      const cmd = llmState === "ready" ? "stop" : "start";
      if (cmd === "stop" && !confirm("Stop the LLM? (frees the GPU)")) return;
      $("m-llm-l").textContent = cmd === "start" ? "Asking…" : "Stopping…";
      await post(`/api/llm/${cmd}`);
      llm();
    };
  }
  $("m-night").onclick = () => post("/api/display/nightnow");
  $("m-sleep").onclick = () => { if (confirm("Turn the Pi's screen off? (a touch wakes it)")) post("/api/display/sleep"); };
}

// ---------------------------------------------------------------- data --
const render = {
  weather: () => { weather(); theme(); }, alerts, calendar, tasks, briefing, scores, stocks,
};
function update(id, env) {
  data[id] = env?.data;
  render[id]?.();
  const t = env?.fetchedAt ? new Date(env.fetchedAt) : null;
  if (t && !isNaN(t)) $("m-upd").textContent = "updated " + F.hm.format(t);
}

async function load() {
  const s = await (await fetch("/api/state", { cache: "no-store" })).json();
  return s;
}

async function main() {
  let s;
  for (;;) {
    try { s = await load(); break; } catch { await new Promise((r) => setTimeout(r, 3000)); }
  }
  cfg = s.config;
  version = s.version;
  display = s.display || {};
  formats();
  tick();
  setInterval(tick, 1000);
  for (const [id, env] of Object.entries(s.providers)) update(id, env);
  controls();
  wire();
  const es = new EventSource("/events");
  es.addEventListener("display", (e) => { display = JSON.parse(e.data); controls(); });
  es.addEventListener("update", (e) => { const u = JSON.parse(e.data); update(u.id, u.envelope); });
  let opened = false;
  es.addEventListener("open", async () => {
    if (!opened) { opened = true; return; }
    try {
      const n = await load();
      if (n.version !== version) return location.reload();
      for (const [id, env] of Object.entries(n.providers)) update(id, env);
      display = n.display || {};
      controls();
    } catch {}
  });
  // Back from the background (phone unlocked): refresh the LLM / PC status.
  document.addEventListener("visibilitychange", () => { if (!document.hidden) { if (cfg.llm) llm(); if (cfg.pc) pc(); } });
}
main();
