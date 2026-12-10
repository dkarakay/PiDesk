// News screen: one topic at a time; while the screen is showing, the topic
// changes every TOPIC_MS, and the next visit continues where it left off.

const $ = (id) => document.getElementById(id);
const TOPIC_MS = 15000;

let data = null;
let ai = null; // Gemini-rewritten topics from the briefing, preferred when present
let topicIndex = 0;
let timer = null;

function ago(unix) {
  if (!unix) return "";
  const m = Math.max(0, Math.round((Date.now() / 1000 - unix) / 60));
  if (m < 60) return `${m}m`;
  const h = Math.round(m / 60);
  return h < 48 ? `${h}h` : `${Math.round(h / 24)}d`;
}

// Topics as {name, items: [{title, meta}]}: the briefing's clear headlines and
// summaries when available, else the raw feed headlines with source and age.
// When Gemini gave fewer than 3 stories for a topic, the feed's other
// headlines top it up to 3, minus the ones about a story already shown.
function topics() {
  const raw = (data?.topics || []).filter((t) => t.items.length).map((t) => ({
    name: t.name, items: t.items.map((it) => ({ title: it.title, meta: [it.source, ago(it.published)].filter(Boolean).join(" · "), image: it.image })),
  }));
  if (!ai?.topics?.length) return raw;
  // Every category from the feeds, in their order; Gemini's rewrite where it has one.
  const aiFor = (name) => ai.topics.find((t) => t.items?.length && t.topic.replace(/\s*\[Turkish\]\s*$/i, "").toLowerCase() === name.toLowerCase());
  const names = [...raw.map((r) => r.name), ...ai.topics.filter((t) => t.items?.length).map((t) => t.topic.replace(/\s*\[Turkish\]\s*$/i, ""))]
    .filter((n, i, all) => all.findIndex((m) => m.toLowerCase() === n.toLowerCase()) === i);
  return names.map((name) => {
    const t = aiFor(name);
    const more = raw.find((r) => r.name.toLowerCase() === name.toLowerCase())?.items || [];
    if (!t) return { name, items: more };
    const items = t.items.map((it) => ({ title: it.headline, meta: it.summary, image: it.image }));
    for (const it of more) { // top up to 3 stories; fewer good ones beat filler
      if (items.length >= 3) break;
      if (!items.some((x) => sameStory(x.title, it.title))) items.push(it);
    }
    return { name, items };
  });
}

const words = (s) => new Set(s.toLowerCase().normalize("NFKD").replace(/[^\p{L}\p{N} ]/gu, " ").split(/\s+/).filter((w) => w.length > 3));
// Two headlines about the same story share several longer words.
function sameStory(a, b) {
  const A = words(a), B = words(b);
  let n = 0;
  for (const w of A) if (B.has(w)) n++;
  return n >= 2 || (n >= 1 && Math.min(A.size, B.size) <= 3);
}

export function newsFromBriefing(b) {
  ai = b || ai;
  draw(false);
}

function draw(animate) {
  const list = $("news-list");
  const ts = topics();
  if (!ts.length) {
    $("news-topic").textContent = "News";
    $("news-tabs").replaceChildren();
    list.replaceChildren(Object.assign(document.createElement("li"), { className: "news-empty", textContent: data ? "No headlines right now" : "Loading…" }));
    return;
  }
  topicIndex %= ts.length;
  const t = ts[topicIndex];
  $("news-topic").textContent = t.name;
  // Only the current category, with the one before and after it (tap to go there).
  const n = ts.length;
  const tab = (i, cls, text) => {
    const s = document.createElement("span");
    s.className = cls;
    s.dataset.i = i;
    s.textContent = text;
    return s;
  };
  const parts = [];
  if (n > 1) parts.push(tab((topicIndex - 1 + n) % n, "nb", "‹ " + ts[(topicIndex - 1 + n) % n].name));
  parts.push(tab(topicIndex, "on", t.name));
  if (n > 2) parts.push(tab((topicIndex + 1) % n, "nb", ts[(topicIndex + 1) % n].name + " ›"));
  parts.push(tab(topicIndex, "pos", `${topicIndex + 1}/${n}`));
  $("news-tabs").replaceChildren(...parts);

  // Add headlines until the card is full, so none is cut in half.
  list.replaceChildren();
  const max = document.documentElement.classList.contains("remote") ? t.items.length : 3; // the Pi: 3, larger
  for (const it of t.items.slice(0, max)) {
    const li = document.createElement("li");
    const h = document.createElement("div");
    h.className = "h";
    h.textContent = it.title;
    const m = document.createElement("div");
    m.className = "m";
    m.textContent = it.meta;
    const txt = document.createElement("div");
    txt.className = "tx";
    txt.append(h, m);
    if (it.image) li.append(thumb(it.image, "th"));
    li.append(txt);
    list.append(li);
    if (list.scrollHeight > list.clientHeight + 1) { li.remove(); break; }
  }
  if (animate) {
    list.classList.remove("swap");
    void list.offsetWidth; // restart the animation
    list.classList.add("swap");
  }
}

export function renderNews(env) {
  $("news-card").classList.toggle("stale", !!env?.stale);
  data = env?.data || data;
  draw(false);
}

// Dock arrows on the news screen: go to the next/previous topic. Returns false
// at the last/first topic, so the arrow moves on to the next screen.
export function newsStep(d) {
  const n = topics().length;
  if (!n) return false;
  topicIndex %= n;
  const j = topicIndex + d;
  if (j < 0 || j >= n) return false;
  topicIndex = j;
  draw(true);
  restartTimer();
  return true;
}

// Tapping a topic name jumps to it.
export function setupNewsTabs() {
  $("news-tabs").addEventListener("pointerup", (e) => {
    const span = e.target.closest("span");
    if (!span) return;
    topicIndex = +span.dataset.i;
    draw(true);
    restartTimer();
  });
}

// Called by the rotation when the news screen appears / disappears.
export function newsShown() {
  draw(false);
  restartTimer();
}

function restartTimer() {
  clearInterval(timer);
  timer = setInterval(() => { topicIndex++; draw(true); }, TOPIC_MS);
}

export function newsHidden() {
  clearInterval(timer);
  topicIndex++; // next visit starts with the next topic
}

// A story's picture; it quietly disappears if it does not load.
export function thumb(url, cls) {
  const d = document.createElement("div");
  d.className = cls;
  const img = new Image();
  img.onload = () => { d.style.backgroundImage = `url("${url.replace(/"/g, "%22")}")`; d.classList.add("ok"); };
  img.onerror = () => d.remove();
  img.src = url;
  return d;
}
