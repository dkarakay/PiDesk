// Photos screen: Google Photos shared-album pictures, cross-faded.
// Landscape photos fill the screen; two portrait photos share it side by
// side; a portrait photo without a partner is shown whole on black.

const $ = (id) => document.getElementById(id);

let items = [];
let slides = []; // each: [photo] or [portrait, portrait]
let index = 0;
let timer = null;
let seconds = 10;
let front = "ph-a";
let local = false;

const portrait = (p) => p.w / p.h < 0.9;

export function setupPhotos(cfg) {
  seconds = cfg.photoSeconds || 10;
  local = !!cfg.localPhotos;
}

export function renderPhotos(env) {
  const list = env?.data?.items || [];
  // Keep our place if the list is only refreshed.
  if (!list.length || list.map((p) => p.id).join() === items.map((p) => p.id).join()) return;
  items = list;
  slides = [];
  let waiting = -1; // slide holding a portrait that still needs a partner
  for (const p of shuffle([...items])) { // random order, new on every load
    if (!portrait(p)) { slides.push([p]); continue; }
    if (waiting >= 0) { slides[waiting].push(p); waiting = -1; }
    else { slides.push([p]); waiting = slides.length - 1; }
  }
  index = 0;
}

function shuffle(a) {
  for (let i = a.length - 1; i > 0; i--) {
    const j = Math.floor(Math.random() * (i + 1));
    [a[i], a[j]] = [a[j], a[i]];
  }
  return a;
}

// TVs and browsers: full quality straight from Google, sized to the screen.
// The Pi: its own saved copies (1000×600, plenty for 800×480).
const big = () => document.documentElement.classList.contains("remote");

function remote(p) {
  if (big()) {
    const w = Math.min(2560, Math.round(screen.width * (devicePixelRatio || 1)));
    const h = Math.min(1600, Math.round(screen.height * (devicePixelRatio || 1)));
    return `${p.url}=w${Math.max(w, 1280)}-h${Math.max(h, 720)}`;
  }
  return `${p.url}=w1000-h600`; // small download, fast decode on the Pi
}

// Load one image; local copy first (SD card, works offline), Google as fallback.
function load(p, fit) {
  return new Promise((resolve) => {
    const img = new Image();
    img.className = fit ? "fit" : "";
    img.taken = p.taken || 0;
    img.onload = () => resolve(img);
    img.onerror = () => {
      if (local && img.src.includes("/photos/")) img.src = remote(p);
      else resolve(null);
    };
    img.src = local && p.id && !big() ? `/photos/${p.id}` : remote(p);
  });
}

let loading = false;
const takenFmt = new Intl.DateTimeFormat("en-US", { month: "short", day: "numeric", year: "numeric" });
async function showNext() {
  if (!slides.length || loading) return;
  loading = true;
  if (index >= slides.length) { shuffle(slides); index = 0; } // seen them all: a new order
  const slide = slides[index++];
  // A lone portrait is shown whole; everything else fills its space.
  const imgs = (await Promise.all(slide.map((p) => load(p, slide.length === 1 && portrait(p))))).filter(Boolean);
  loading = false;
  if (!imgs.length) return;
  const back = front === "ph-a" ? "ph-b" : "ph-a";
  // When each picture was taken, in its own top-right corner.
  const caps = [];
  imgs.forEach((img, i) => {
    if (!img.taken) return;
    const cap = Object.assign(document.createElement("div"), { className: "ph-taken", textContent: takenFmt.format(new Date(img.taken * 1000)) });
    if (imgs.length === 2 && i === 0) cap.style.right = "calc(50% + 14px)"; // the left one of two
    caps.push(cap);
  });
  $(back).replaceChildren(...imgs, ...caps);
  $(back).classList.add("on");
  $(front).classList.remove("on");
  front = back;
}

export function photosShown() {
  showNext();
  clearInterval(timer);
  timer = setInterval(showNext, seconds * 1000);
}

export function photosHidden() {
  clearInterval(timer);
}

// Weather line over the photo (called whenever the weather updates).
export function photoWeather(env, icon) {
  const w = env?.data;
  if (!w) return;
  $("ph-wx-icon").innerHTML = icon(w.current.icon);
  $("ph-wx").textContent = `${Math.round(w.current.temp)}° ${w.current.text}`;
}

// Small photo on the dashboard: a landscape picture, changed every 30 s
// while the dashboard is showing.
let miniFront = "mini-a";
let miniIndex = Math.floor(Math.random() * 1000);

function miniNext() {
  const dash = document.querySelector('[data-screen="dashboard"]');
  const pool = items.filter((p) => !portrait(p));
  if (!pool.length || (dash && !dash.classList.contains("active") && miniIndex !== -1)) return;
  const p = pool[Math.floor(Math.random() * pool.length)];
  let src = local && p.id && !big() ? `/photos/${p.id}` : remote(p);
  const img = new Image();
  img.onerror = () => { if (src !== remote(p)) img.src = src = remote(p); }; // not saved yet: from Google
  img.onload = () => {
    const back = miniFront === "mini-a" ? "mini-b" : "mini-a";
    $(back).style.backgroundImage = `url("${src}")`;
    $(back).classList.add("on");
    $(miniFront).classList.remove("on");
    miniFront = back;
  };
  img.src = src;
}

export function startMini(cfg) {
  if (!cfg.hasPhotos) return;
  $("mini-card").classList.add("has-photos");
  const first = () => { if (items.length) { miniNext(); } else setTimeout(first, 2000); };
  first();
  setInterval(miniNext, 30000);
}
