// Calendar views: "Today" + "Coming up" cards on the dashboard, and the week screen.

const $ = (id) => document.getElementById(id);
let f = null; // formatters, set up once with the display's time zone

export function setupCalendar(cfg) {
  const tz = cfg.timezone;
  f = {
    key: new Intl.DateTimeFormat("en-CA", { timeZone: tz, year: "numeric", month: "2-digit", day: "2-digit" }),
    hm: new Intl.DateTimeFormat("en-GB", { timeZone: tz, hour: "2-digit", minute: "2-digit", hourCycle: "h23" }),
    // day keys are calendar dates: format them as UTC so they never shift
    weekday: new Intl.DateTimeFormat("en-US", { timeZone: "UTC", weekday: "long" }),
    wdShort: new Intl.DateTimeFormat("en-US", { timeZone: "UTC", weekday: "short" }),
    md: new Intl.DateTimeFormat("en-US", { timeZone: "UTC", month: "short", day: "numeric" }),
  };
}

const dayKey = (d) => f.key.format(d); // "2026-12-09"
const keyDate = (k) => new Date(k + "T12:00:00Z");
const addDays = (k, n) => { const d = keyDate(k); d.setUTCDate(d.getUTCDate() + n); return d.toISOString().slice(0, 10); };
const on = (e, k) => e.day <= k && k <= e.endDay;

function dayName(k, today) {
  if (k === today) return "Today";
  if (k === addDays(today, 1)) return "Tomorrow";
  return f.weekday.format(keyDate(k));
}

function el(tag, cls, text) {
  const e = document.createElement(tag);
  if (cls) e.className = cls;
  if (text != null) e.textContent = text;
  return e;
}

// One event row: time column + title (with calendar colour dot).
function row(e, k, now) {
  const r = el("div", "ev");
  let t;
  if (e.allDay) t = el("span", "t allday", "All day");
  else if (e.day < k) t = el("span", "t", "…" + f.hm.format(new Date(e.end * 1000))); // continues from earlier
  else t = el("span", "t", f.hm.format(new Date(e.start * 1000)));
  const n = el("span", "n");
  if (e.color) {
    const dot = el("i", "cal");
    dot.style.background = e.color;
    n.append(dot);
  }
  n.append(e.title);
  r.append(t, n);
  if (!e.allDay && now >= e.end * 1000) r.classList.add("past");
  else if (!e.allDay && now >= e.start * 1000) r.classList.add("now");
  return r;
}

function placeholder(text) {
  return el("p", "placeholder", text);
}

export function renderCalendar(env, cfg) {
  if (!f) return;
  const cards = ["today-card", "next-card", "week-card"].map($);
  for (const c of cards) c.classList.toggle("stale", !!env?.stale);

  if (!cfg.hasCalendar) {
    $("today").replaceChildren(placeholder("Add your Google Calendar link to secrets.toml"));
    $("next").replaceChildren();
    $("week").replaceChildren(placeholder("No calendar connected yet."));
    return;
  }
  const a = env?.data;
  if (!a) {
    const msg = env?.error ? "Calendar unavailable" : "Loading…";
    for (const id of ["today", "next", "week"]) $(id).replaceChildren(placeholder(msg));
    return;
  }

  const now = Date.now();
  const today = dayKey(new Date(now));
  const events = a.events;

  // --- Today: hide finished events when the card would overflow.
  const MAX_TODAY = 4;
  let todays = events.filter((e) => on(e, today));
  if (todays.length > MAX_TODAY) todays = todays.filter((e) => e.allDay || now < e.end * 1000);
  const todayRows = todays.slice(0, MAX_TODAY).map((e) => row(e, today, now));
  if (todays.length > MAX_TODAY) todayRows.push(el("div", "more", `+${todays.length - MAX_TODAY} more`));
  $("today").replaceChildren(...(todayRows.length ? todayRows : [placeholder("Nothing scheduled today")]));

  // --- Coming up: the next days that have events, with day headers.
  // Add rows until the card is full (measured), so nothing is half cut off.
  const box = $("next");
  box.replaceChildren();
  let added = 0;
  outer: for (let i = 1; i <= 14; i++) {
    const k = addDays(today, i);
    const evs = events.filter((e) => on(e, k) && e.day === k); // only events starting that day
    if (!evs.length) continue;
    const head = el("div", "next-day", i === 1 ? "Tomorrow" : f.wdShort.format(keyDate(k)) + " " + f.md.format(keyDate(k)));
    box.append(head);
    for (const [j, e] of evs.entries()) {
      const r = row(e, k, now);
      box.append(r);
      if (box.scrollHeight > box.clientHeight + 1) {
        r.remove();
        if (j === 0) head.remove(); // a header with no rows under it
        break outer;
      }
      added++;
    }
  }
  if (!added) box.replaceChildren(placeholder("Nothing in the next two weeks"));

  // --- Week screen: 7 days from today.
  $("week-now").textContent = f.md.format(keyDate(today)) + " – " + f.md.format(keyDate(addDays(today, 6)));
  const days = [];
  for (let i = 0; i < 7; i++) {
    const k = addDays(today, i);
    const d = el("div", "wd" + (i === 0 ? " today" : ""));
    const h = el("div", "wd-h");
    h.append(el("b", null, dayName(k, today)), el("span", null, f.md.format(keyDate(k))));
    d.append(h);
    const evs = events.filter((e) => on(e, k));
    if (evs.length) for (const e of evs.slice(0, 5)) d.append(row(e, k, now));
    else d.append(el("div", "free", "Free"));
    if (evs.length > 5) d.append(el("div", "more", `+${evs.length - 5} more`));
    days.push(d);
  }
  $("week").replaceChildren(...days);
}

// One line about today for the briefing screen: "3 events · next 12:00 MRI Meeting".
export function todayLine(env) {
  const a = env?.data;
  if (!a || !f) return "";
  const now = Date.now();
  const today = dayKey(new Date(now));
  const todays = a.events.filter((e) => on(e, today));
  if (!todays.length) return "Nothing on the calendar today";
  const next = todays.find((e) => !e.allDay && e.start * 1000 > now);
  const n = `${todays.length} event${todays.length > 1 ? "s" : ""} today`;
  return next ? `${n} · next ${f.hm.format(new Date(next.start * 1000))} ${next.title}` : `${n} · nothing else coming up`;
}

// Events of today (+0) or tomorrow (+1) for the briefing's "Your day" column.
export function dayEvents(env, plus) {
  const a = env?.data;
  if (!a || !f) return null;
  const k = addDays(dayKey(new Date()), plus);
  const now = Date.now();
  return a.events.filter((e) => on(e, k)).map((e) => ({
    time: e.allDay ? "All day" : (e.day < k ? "…" + f.hm.format(new Date(e.end * 1000)) : f.hm.format(new Date(e.start * 1000))),
    title: e.title, color: e.color, past: !e.allDay && now >= e.end * 1000,
  }));
}
