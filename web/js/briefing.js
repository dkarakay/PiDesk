// Today's briefing. Left: "Your day" (weather + today's and tomorrow's events,
// all worked out on the Pi). Right: one story from each news category, as
// rewritten by Gemini; each visit moves on to the next story in every category.
import { icon } from "./icons.js";
import { dayEvents, taskRow } from "./calendar.js";
import { thumb } from "./news.js";

const $ = (id) => document.getElementById(id);
const PAGE_MS = 15000;

let f = null;
let data = null;
let round = 0;     // which story of each category (0 = top story)
let start = 0;     // first category shown (when not all fit at once)
let timer = null;

export function setupBriefing(cfg) {
  f = {
    date: new Intl.DateTimeFormat("en-US", { timeZone: cfg.timezone, weekday: "long", month: "short", day: "numeric" }),
    hm: new Intl.DateTimeFormat("en-GB", { timeZone: cfg.timezone, hour: "2-digit", minute: "2-digit", hourCycle: "h23" }),
  };
}

export function renderBriefing(env) {
  if (!f) return;
  $("bf-card").classList.toggle("stale", !!env?.stale);
  data = env?.data || data;
  draw(false);
}

export function briefingData() {
  return data;
}

function draw(animate) {
  $("bf-date").textContent = f.date.format(new Date()); // "Wednesday, Dec 9": one line
  const list = $("bf-list");
  if (!data) {
    $("bf-over").textContent = "";
    list.replaceChildren(Object.assign(document.createElement("li"), { className: "bf-empty", textContent: "Writing today's briefing…" }));
    return;
  }
  $("bf-upd").textContent = data.newsAt ? `as of ${f.hm.format(new Date(data.newsAt * 1000))}` : "";
  $("bf-over").textContent = data.overview || "";
  $("bf-over").hidden = start !== 0; // the overview on the first page; then more room for stories
  // Today leaves out sad stories (deaths, violence, disasters): they stay on the News screen.
  const topics = (data.topics || []).map((t) => ({ ...t, items: (t.items || []).filter((it) => !it.grim) }))
    .filter((t) => t.items.length);
  if (!topics.length) return;
  start %= topics.length;

  // One story per category, as many categories as fit; the rest come next page.
  list.replaceChildren();
  let shown = 0;
  // The Pi's small screen: 3 stories a page, a little larger (TV / web: as many as fit).
  const perPage = document.documentElement.classList.contains("remote") ? topics.length : Math.min(3, topics.length);
  for (let k = 0; k < perPage; k++) {
    const t = topics[(start + k) % topics.length];
    const it = t.items[round % t.items.length];
    const li = document.createElement("li");
    const tx = document.createElement("div");
    tx.className = "tx";
    tx.append(Object.assign(document.createElement("div"), { className: "tp", textContent: t.topic.replace(/\s*\[Turkish\]\s*$/i, "") }),
              Object.assign(document.createElement("div"), { className: "hl", textContent: it.headline }),
              Object.assign(document.createElement("div"), { className: "sm", textContent: it.summary }));
    if (it.image) li.append(thumb(it.image, "th"));
    li.append(tx);
    list.append(li);
    if (list.scrollHeight > list.clientHeight + 1) { li.remove(); break; }
    shown++;
  }
  nextStart = (start + Math.max(shown, 1)) % topics.length;
  if (animate) {
    list.classList.remove("swap");
    void list.offsetWidth;
    list.classList.add("swap");
  }
}
let nextStart = 0;

export function briefingShown() {
  start = 0;
  draw(false);
  clearInterval(timer);
  timer = setInterval(() => {
    start = nextStart;
    if (start === 0) round++; // went through every category: next stories
    draw(true);
  }, PAGE_MS);
}

export function briefingHidden() {
  clearInterval(timer);
  round++; // next visit: the next story of every category
}

export function briefingWeather(env) {
  const w = env?.data;
  if (!w) return;
  const d = w.days[0];
  $("bf-wx-icon").innerHTML = icon(w.current.icon);
  $("bf-wx-temp").textContent = `${Math.round(w.current.temp)}°`;
  $("bf-wx").textContent = `${w.current.text} · H ${Math.round(d.high)}° L ${Math.round(d.low)}°` +
    (d.precipProb >= 30 ? ` · rain ${d.precipProb}%` : "");
}

function evRows(id, evs, emptyText) {
  const box = $(id);
  if (evs === null) { box.replaceChildren(); return; }
  if (!evs.length) {
    box.replaceChildren(Object.assign(document.createElement("div"), { className: "bf-none", textContent: emptyText }));
    return;
  }
  box.replaceChildren(...evs.slice(0, 6).map((e) => {
    if (e.task) return taskRow(e.task, "bf-ev", e.today);
    const r = document.createElement("div");
    r.className = "bf-ev" + (e.past ? " past" : "");
    const t = Object.assign(document.createElement("span"), { className: "t" + (e.time === "All day" ? " allday" : ""), textContent: e.time });
    const n = document.createElement("span");
    n.className = "n";
    if (e.color) n.append(Object.assign(document.createElement("i"), { className: "cal", style: `background:${e.color}` }));
    n.append(e.title);
    r.append(t, n);
    return r;
  }));
}

export function briefingCalendar(env) {
  const has = !!env?.data;
  $("bf-tmr-label").style.display = has ? "" : "none";
  evRows("bf-today", has ? dayEvents(env, 0) : [], has ? "Nothing scheduled" : "No calendar connected");
  evRows("bf-tmr", has ? dayEvents(env, 1) : null, "Nothing scheduled");
}
