// Weather alerts (a strip along the bottom of every screen) and the quiz of
// the day (on the Today page; the answer lights up after 20 s on screen or a tap).

const $ = (id) => document.getElementById(id);

export function renderAlerts(env) {
  const box = $("wx-alert");
  let list = (env?.data?.items || []).filter((a) => !a.ends || a.ends * 1000 > Date.now());
  if (new URLSearchParams(location.search).has("alertdemo")) { // preview: ?alertdemo
    list = [{ event: "Winter Weather Advisory", severity: "Moderate", ends: Date.now() / 1000 + 5 * 3600 }, { event: "Wind Advisory", severity: "Minor" }];
  }
  if (!list.length) { box.hidden = true; return; }
  const a = list[0];
  box.hidden = false;
  box.classList.toggle("severe", a.severity === "Extreme" || a.severity === "Severe");
  $("wx-alert-ev").textContent = a.event + (list.length > 1 ? ` +${list.length - 1}` : "");
  let txt = "";
  if (a.ends) {
    const d = new Date(a.ends * 1000);
    const same = d.toDateString() === new Date().toDateString();
    txt = "until " + d.toLocaleString([], same ? { hour: "numeric", minute: "2-digit" } : { weekday: "short", hour: "numeric", minute: "2-digit" });
  }
  $("wx-alert-txt").textContent = txt;
  flashAlerts(a.event + txt);
}

// Alerts sit small in the bottom-left corner (icon / name only) so they
// cover nothing; a tap shows the whole text for a while, and a new alert
// shows it on its own for 10 s.
const seenAlerts = new Set();
let alertTimer = null;
export function openAlerts(ms) {
  $("alerts").classList.add("open");
  clearTimeout(alertTimer);
  alertTimer = setTimeout(() => $("alerts").classList.remove("open"), ms);
}
function flashAlerts(key) {
  if (seenAlerts.has(key) || $("alerts").classList.contains("in-dock")) return; // TV: never on its own
  seenAlerts.add(key);
  openAlerts(10000);
}

let reveal = null;

export function renderQuiz(env) {
  const q = env?.data;
  const box = $("bf-quiz");
  if (!q?.question) { box.hidden = true; return; }
  box.hidden = false;
  $("qz-q").textContent = q.question;
  $("qz-o").replaceChildren(...q.options.map((o, i) => {
    const li = document.createElement("li");
    li.dataset.l = "ABCD"[i];
    li.textContent = o;
    if (i === q.answer) li.className = "ok";
    return li;
  }));
  $("qz-x").textContent = q.explain || "";
}

// Called when the Today page appears / goes away.
export function quizShown() {
  const box = $("bf-quiz");
  box.classList.remove("shown");
  clearTimeout(reveal);
  reveal = setTimeout(() => box.classList.add("shown"), 20000);
}
export function quizHidden() { clearTimeout(reveal); }

export function setupQuiz() {
  $("bf-quiz").addEventListener("click", () => $("bf-quiz").classList.add("shown"));
}

// Countdowns from the sheet's "Countdowns" tab: the nearest three.
export function renderCountdown(env) {
  const box = $("cd-list");
  const today = new Date();
  const t0 = Date.UTC(today.getFullYear(), today.getMonth(), today.getDate());
  const items = (env?.data?.items || []).map((c) => {
    const [y, m, d] = c.date.split("-").map(Number);
    return { ...c, days: Math.round((Date.UTC(y, m - 1, d) - t0) / 864e5) };
  }).filter((c) => c.days >= 0).slice(0, 3);
  box.replaceChildren(...items.map((c) => {
    const r = document.createElement("div");
    r.className = "cd";
    r.append(Object.assign(document.createElement("b"), { textContent: c.days === 0 ? "Today" : c.days === 1 ? "1 day" : `${c.days} days` }),
             Object.assign(document.createElement("span"), { textContent: c.name }));
    return r;
  }));
}

// Problems with the Pi or a data source: a small note above the weather strip.
export function renderHealth(env) {
  const box = $("pi-alert");
  let list = env?.data?.problems || [];
  if (new URLSearchParams(location.search).has("alertdemo")) list = [{ level: "warn", text: "Pi power is low (under-voltage)" }];
  if (!list.length) { box.hidden = true; return; }
  box.hidden = false;
  box.classList.toggle("bad", list.some((p) => p.level === "bad"));
  box.replaceChildren(Object.assign(document.createElement("i"), { textContent: "⚠" }),
    Object.assign(document.createElement("span"), { textContent: list.map((p) => p.text).join(" · ") }));
  // Lasting problems (the power supply) only once per page load; new ones flash again.
  flashAlerts(list.map((p) => p.text.replace(/\d+/g, "")).join("|"));
}

// The ticker (TV and web only): one line scrolling to the left along the
// bottom of every screen, like news TV. Top headline of each news category,
// lira / euro rates, and sports scores (favorites and live games first).
const tick = { news: [], rates: null, leagues: [] };

export function renderScores(env) { tick.leagues = env?.data?.leagues || []; buildTicker(); }
export function tickerRates(env) { tick.rates = env?.data?.rates || null; buildTicker(); }
export function tickerNews(briefing) {
  tick.news = (briefing?.topics || []).filter((t) => t.items?.length)
    .map((t) => ({ topic: t.topic, texts: t.items.map((it) => it.headline) }));
  buildTicker();
}

let built = "";
let pass = 0; // each trip round the ticker shows the next story of each category
function buildTicker() {
  if (!document.documentElement.classList.contains("remote")) return;
  const box = $("scores");
  const track = $("sc-track");
  const key = JSON.stringify(tick);
  if (key === built) return; // nothing new: don't restart the scroll
  built = key;
  const time = (s) => new Date(s * 1000).toLocaleTimeString([], { hour: "numeric", minute: "2-digit" });
  const day = (s) => {
    const d = new Date(s * 1000);
    return d.toDateString() === new Date().toDateString() ? time(s) : d.toLocaleDateString([], { weekday: "short" }) + " " + time(s);
  };
  const span = (cls, text) => Object.assign(document.createElement("span"), { className: cls, textContent: text });
  const label = (text) => Object.assign(document.createElement("b"), { textContent: text });
  const run = (k) => {
    const el = document.createElement("div");
    el.className = "sc-run";
    const r = tick.rates;
    if (r?.usd) {
      el.append(label("Markets"));
      const up = r.weekAgo ? (r.usd >= r.weekAgo ? " ▲" : " ▼") : "";
      el.append(span("sc-g", `USD/TRY ${r.usd.toFixed(2)}${up}`), span("sc-g", `EUR/TRY ${r.eur.toFixed(2)}`));
      if (r.eurusd) el.append(span("sc-g", `EUR/USD ${r.eurusd.toFixed(3)}`));
    }
    const news = tick.news;
    const half = Math.ceil(news.length / 2);
    const headlines = (list) => {
      for (const n of list) {
        el.append(label(n.topic), span("sc-g sc-hl", n.texts[k % n.texts.length]));
      }
    };
    headlines(news.slice(0, half));
    for (const l of tick.leagues) {
      el.append(label(l.name));
      for (const g of l.games) {
        const s = span("sc-g" + (g.fav ? " fav" : "") + (g.state === "in" ? " live" : ""), "");
        if (g.text || !g.away) { // a race
          s.textContent = g.home + (g.text ? " · " + g.text : g.state === "pre" ? " · " + day(g.start) : "");
        } else {
          s.append(g.home + (g.state === "pre" ? " vs " : ` ${g.homeScore}–${g.awayScore} `) + g.away);
          const note = g.state === "pre" ? day(g.start) : g.state === "in" ? g.detail : "";
          if (note) s.append(Object.assign(document.createElement("small"), { textContent: note }));
        }
        el.append(s);
      }
    }
    headlines(news.slice(half));
    return el;
  };
  const first = run(pass);
  const root = document.documentElement.style;
  if (!first.childElementCount) { box.hidden = true; track.replaceChildren(); root.setProperty("--tk", "0px"); return; }
  box.hidden = false;
  root.setProperty("--tk", "32px"); // the screens give up this much height
  // Two runs side by side; the track slides by the first one's width. When
  // it gets there, the second run is exactly where the first started: drop
  // the first, add the next pass after it, and start over — no jump.
  track.replaceChildren(first, run(pass + 1));
  next = () => { pass++; track.append(run(pass + 1)); track.firstChild.remove(); measure(); };
  measure();
}
let next = () => {};
function measure() {
  const track = $("sc-track");
  requestAnimationFrame(() => {
    const w = track.firstChild?.offsetWidth || 0;
    track.style.setProperty("--sc-w", w + "px");
    track.style.setProperty("--sc-dur", Math.max(30, w / 75) + "s"); // ~75 px a second
    track.style.animation = "none";
    void track.offsetWidth; // restart from 0
    track.style.animation = "";
  });
}
$("sc-track")?.addEventListener("animationiteration", () => next()); // modules run after the page is parsed
