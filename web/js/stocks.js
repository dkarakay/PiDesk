// Stocks page: your portfolio (total, today, a chart of its value) from the
// sheet's "Stocks" tab, your holdings, and a few markets.
const $ = (id) => document.getElementById(id);
const RANGES = [["1M", 31], ["3M", 92], ["1Y", 370]];
let range = 0;
let last = null;
let page = 0; // holdings come in pages, biggest first
const PAGE_MS = 8000;

const usd = (v, d = 0) => "$" + v.toLocaleString("en-US", { minimumFractionDigits: d, maximumFractionDigits: d });
const pct = (v) => `${v >= 0 ? "+" : "−"}${Math.abs(v).toFixed(2)}%`;
const pct1 = (v) => (Math.abs(v) < 0.05 ? "0.0%" : `${v > 0 ? "+" : "−"}${Math.abs(v).toFixed(1)}%`);
const cls = (v) => (v > 0.005 ? "up" : v < -0.005 ? "down" : "");
const price = (r) => {
  const d = r.price >= 1000 ? 0 : 2;
  const n = r.price.toLocaleString("en-US", { minimumFractionDigits: d, maximumFractionDigits: d });
  return r.currency === "USD" ? "$" + n : r.currency === "TRY" ? n + " ₺" : n;
};
const el = (tag, className, text) => Object.assign(document.createElement(tag), className ? { className } : {}, text != null ? { textContent: text } : {});

export function setupStocks() {
  // Tap the chart: 1M → 3M → 1Y.
  $("st-chart-box").addEventListener("pointerup", () => { range = (range + 1) % RANGES.length; draw(); });
  // Tap the list for the next page; it also turns by itself while the screen shows.
  $("st-hold").addEventListener("pointerup", () => { page++; drawList(); });
  setInterval(() => {
    if (document.querySelector('[data-screen="stocks"]')?.classList.contains("active")) { page++; drawList(); }
  }, PAGE_MS);
}

export function renderStocks(env) {
  last = env?.data || last;
  draw();
}

function draw() {
  const s = last;
  if (!s) return;
  const t = s.total;
  $("st-note").textContent = t ? "" : s.note || "";
  $("st-note").hidden = !!t;
  $("st-sum").hidden = !t;
  $("st-chart-box").hidden = !t;
  if (t) {
    $("st-value").textContent = usd(t.value);
    const day = $("st-day");
    day.textContent = `${t.day >= 0 ? "+" : "−"}${usd(Math.abs(t.day))}  ${pct(t.dayPct)} today`;
    day.className = cls(t.day);
    const g = $("st-gain");
    g.textContent = t.cost ? `${t.gain >= 0 ? "+" : "−"}${usd(Math.abs(t.gain))}  ${pct(t.gainPct)} overall` : "";
    g.className = cls(t.gain || 0);
    chart(s.series || []);
  }

  drawList();
  $("st-hold").hidden = !(s.holdings || []).length;
  document.querySelector('[data-screen="stocks"]').classList.toggle("no-hold", !(s.holdings || []).length);

  // Today's movers among your holdings: 2 best, 2 worst (markets if you have none).
  const priced = (s.holdings || []).filter((h) => h.price);
  let tiles = s.markets || [];
  $("st-mk-label").textContent = "Markets";
  if (priced.length >= 4) {
    const by = [...priced].sort((a, b) => b.dayPct - a.dayPct);
    tiles = [by[0], by[1], by[by.length - 2], by[by.length - 1]];
    $("st-mk-label").textContent = "Today's movers";
  }
  $("st-mk").replaceChildren(...tiles.map((m) => {
    const d = el("div", "st-m");
    const name = m.shares ? m.symbol.replace(/\.IS$/, "") : m.name;
    d.append(el("span", "", name), el("b", "num", price(m)), el("em", cls(m.dayPct), pct(m.dayPct)));
    d.append(spark(m.spark || [], cls(m.dayPct)));
    return d;
  }));
}

// One line per stock: symbol, value, today, overall.
function holdRow(h) {
  const li = el("li");
  li.append(el("b", "", h.symbol.replace(/\.IS$/, "")),
    el("span", "num", h.value ? usd(h.value) : "—"),
    el("em", "num " + (Math.abs(h.dayPct) < 0.05 ? "" : cls(h.dayPct)), h.price ? pct1(h.dayPct) : ""),
    el("em", "num " + (h.hasCost ? cls(h.gainPct) : ""), h.hasCost ? pct1(h.gainPct) : ""));
  return li;
}

// One page of holdings: as many whole rows as fit, then the next ones.
let perPage = 0;
function drawList() {
  // Biggest overall gain first (stocks without a buy price last).
  const all = [...(last?.holdings || [])].sort((a, b) => (b.hasCost ? b.gainPct : -1e9) - (a.hasCost ? a.gainPct : -1e9));
  const list = $("st-list");
  if (!all.length) { list.replaceChildren(); return; }
  if (!perPage) { // measure once: fill until it overflows
    list.replaceChildren();
    for (const h of all) {
      list.append(holdRow(h));
      if (list.scrollHeight > list.clientHeight + 1) { list.lastChild.remove(); break; }
    }
    perPage = Math.max(1, list.children.length);
  }
  const pages = Math.ceil(all.length / perPage);
  page %= pages;
  list.replaceChildren(...all.slice(page * perPage, (page + 1) * perPage).map(holdRow));
  $("st-pg").textContent = pages > 1 ? `${page + 1} / ${pages}` : "";
}
addEventListener("resize", () => { perPage = 0; });

function spark(vals, c) {
  const ns = "http://www.w3.org/2000/svg";
  const svg = document.createElementNS(ns, "svg");
  svg.setAttribute("viewBox", "0 0 100 30");
  svg.setAttribute("preserveAspectRatio", "none");
  svg.setAttribute("class", "st-sp " + c);
  if (vals.length > 1) {
    const lo = Math.min(...vals), hi = Math.max(...vals), sp = hi - lo || 1;
    const d = vals.map((v, i) => `${i ? "L" : "M"}${((i / (vals.length - 1)) * 100).toFixed(1)},${(28 - ((v - lo) / sp) * 26).toFixed(1)}`).join("");
    const p = document.createElementNS(ns, "path");
    p.setAttribute("d", d);
    svg.append(p);
  }
  return svg;
}

function chart(series) {
  const [label, days] = RANGES[range];
  const from = Date.now() / 1000 - days * 86400;
  const pts = series.filter((p) => p.t >= from);
  $("st-range").textContent = label;
  const svg = $("st-chart");
  if (pts.length < 2) { svg.innerHTML = ""; $("st-rch").textContent = ""; return; }
  const vals = pts.map((p) => p.v);
  const lo = Math.min(...vals), hi = Math.max(...vals), sp = hi - lo || 1;
  const W = 600, H = 200;
  const line = pts.map((p, i) => `${i ? "L" : "M"}${((i / (pts.length - 1)) * W).toFixed(1)},${(H - 6 - ((p.v - lo) / sp) * (H - 16)).toFixed(1)}`).join("");
  const ch = vals[vals.length - 1] - vals[0];
  svg.setAttribute("class", "st-chart " + cls(ch));
  svg.innerHTML = `<path class="area" d="${line}L${W},${H}L0,${H}Z"/><path d="${line}"/>`;
  const r = $("st-rch");
  r.textContent = `${ch >= 0 ? "+" : "−"}${usd(Math.abs(ch))}  ${pct((ch / vals[0]) * 100)}`;
  r.className = cls(ch);
  $("st-hi").textContent = usd(hi);
  $("st-lo").textContent = usd(lo);
}
