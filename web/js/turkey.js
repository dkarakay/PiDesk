// Türkiye page: Istanbul clock + weather, dollar / euro → lira (with a month
// sparkline), the next public holidays, and the Turkish headlines.
import { icon } from "./icons.js";

const $ = (id) => document.getElementById(id);
let f = null;
let ai = null, raw = null;

export function setupTurkey(cfg) {
  f = {
    hm: new Intl.DateTimeFormat("tr-TR", { timeZone: "Europe/Istanbul", hour: "2-digit", minute: "2-digit", hourCycle: "h23" }),
    wd: new Intl.DateTimeFormat("tr-TR", { timeZone: "UTC", weekday: "short" }),
    date: new Intl.DateTimeFormat("tr-TR", { timeZone: "UTC", day: "numeric", month: "long" }),
    num: new Intl.NumberFormat("tr-TR", { minimumFractionDigits: 2, maximumFractionDigits: 2 }),
  };
  const tick = () => { $("tr-time").textContent = f.hm.format(new Date()); };
  tick();
  setInterval(tick, 10000);
}

export function renderTurkey(env) {
  const t = env?.data;
  if (!f || !t) return;
  const scr = document.querySelector('[data-screen="turkey"]');
  for (const c of scr.querySelectorAll(".card")) c.classList.toggle("stale", !!env?.stale);

  const w = t.weather;
  if (w) {
    $("tr-wx-icon").innerHTML = icon(w.current.icon);
    $("tr-temp").textContent = `${Math.round(w.current.temp)}°`;
    $("tr-wx").textContent = w.current.text;
    $("tr-days").replaceChildren(...w.days.slice(0, 4).map((d, i) => {
      const el = document.createElement("div");
      el.className = "tr-day";
      el.innerHTML = `<span></span><svg class="icon" viewBox="0 0 64 64">${icon(d.icon)}</svg><b></b>`;
      el.querySelector("span").textContent = i === 0 ? "Bugün" : f.wd.format(new Date(d.date + "T12:00:00Z"));
      el.querySelector("b").textContent = `${Math.round(d.high)}° ${Math.round(d.low)}°`;
      return el;
    }));
  }

  const r = t.rates;
  if (r) {
    $("tr-usd").textContent = f.num.format(r.usd) + " ₺";
    $("tr-eur").textContent = f.num.format(r.eur) + " ₺";
    $("tr-eurusd").textContent = r.eurusd ? new Intl.NumberFormat("tr-TR", { minimumFractionDigits: 3, maximumFractionDigits: 3 }).format(r.eurusd) + " $" : "—";
    const ch = r.weekAgo ? (r.usd / r.weekAgo - 1) * 100 : 0;
    const em = $("tr-usd-ch");
    em.textContent = r.weekAgo ? `${ch >= 0 ? "▲" : "▼"} %${Math.abs(ch).toFixed(1)}` : "";
    em.className = ch >= 0 ? "up" : "down";
    spark(r.month || []);
    $("tr-src").textContent = "USD · son 30 gün";
  }

  const pl = t.place;
  if (pl) {
    const img = new Image();
    img.onload = () => { $("tr-ph").style.backgroundImage = `url("${pl.photo}")`; };
    img.src = pl.photo;
    $("tr-place").textContent = pl.name;
    $("tr-region").textContent = [pl.region, "Türkiye"].filter(Boolean).join(", ");
  }

  const today = new Date().toISOString().slice(0, 10);
  const hols = (t.holidays || []).filter((h) => h.date >= today);
  // Multi-day bayrams arrive as one entry per day: show each holiday once.
  const seen = new Set();
  const list = [];
  for (const h of hols) {
    const key = h.name.replace(/\s*\d+\.\s*Gün.*$/i, "").replace(/\s+Arifesi$/i, " Arifesi");
    if (seen.has(key)) continue;
    seen.add(key);
    list.push({ ...h, name: key });
  }
  const box = $("tr-hols");
  box.replaceChildren(...list.slice(0, 4).map((h) => {
    const days = Math.round((new Date(h.date + "T12:00:00Z") - new Date(today + "T12:00:00Z")) / 864e5);
    const el = document.createElement("div");
    el.className = "tr-h";
    el.append(Object.assign(document.createElement("b"), { textContent: h.name }),
              Object.assign(document.createElement("span"), { textContent: f.date.format(new Date(h.date + "T12:00:00Z")) + (h.tentative ? " (tahmini)" : "") }),
              Object.assign(document.createElement("em"), { textContent: days === 0 ? "bugün" : days === 1 ? "yarın" : `${days} gün` }));
    return el;
  }));
  // Only whole entries: drop the ones that do not fit.
  requestAnimationFrame(() => { while (box.children.length > 1 && box.scrollHeight > box.clientHeight + 1) box.lastChild.remove(); });
}

function spark(vals) {
  const svg = $("tr-spark");
  if (vals.length < 2) { svg.innerHTML = ""; return; }
  const lo = Math.min(...vals), hi = Math.max(...vals), span = hi - lo || 1;
  const pts = vals.map((v, i) => [(i / (vals.length - 1)) * 300, 56 - ((v - lo) / span) * 50]);
  const line = pts.map(([x, y], i) => `${i ? "L" : "M"}${x.toFixed(1)},${y.toFixed(1)}`).join("");
  svg.innerHTML = `<path class="area" d="${line}L300,60L0,60Z"/><path d="${line}"/>`;
}

// Turkish headlines: the briefing's Turkish stories (Türkiye, Fenerbahçe), or the feeds.
export function turkeyNewsFromBriefing(b) { ai = b || ai; drawNews(); }
export function turkeyNewsFromFeeds(env) { raw = env?.data || raw; drawNews(); }

function drawNews() {
  const pick = (name) => {
    const t = ai?.topics?.find((x) => x.topic.toLowerCase().startsWith(name));
    if (t?.items?.length) return t.items.map((it) => ({ h: it.headline, s: it.summary }));
    const r = raw?.topics?.find((x) => x.name.toLowerCase().startsWith(name));
    return (r?.items || []).map((it) => ({ h: it.title, s: it.source }));
  };
  const tr = pick("türkiye"), fb = pick("fenerbahçe").slice(0, 1).map((x) => ({ ...x, fb: true }));
  const list = $("tr-news");
  list.replaceChildren();
  for (const it of [...tr.slice(0, 4), ...fb, ...tr.slice(4)]) {
    const li = document.createElement("li");
    if (it.fb) li.className = "fb";
    li.append(Object.assign(document.createElement("div"), { className: "hl", textContent: it.h }),
              Object.assign(document.createElement("div"), { className: "sm", textContent: it.s }));
    list.append(li);
    if (list.scrollHeight > list.clientHeight + 1) { li.remove(); if (!it.fb && fb.length && !list.querySelector(".fb")) continue; break; }
  }
}
