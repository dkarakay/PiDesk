// Facts screen: on this day, a country, a US state, and (with a Gemini key)
// a "did you know" fact. A new set arrives every few hours.

const $ = (id) => document.getElementById(id);
const big = new Intl.NumberFormat("en-US", { notation: "compact", maximumFractionDigits: 1 });
const whole = new Intl.NumberFormat("en-US");

function rows(id, pairs) {
  $(id).replaceChildren(...pairs.filter(([, v]) => v).flatMap(([k, v]) => {
    const dt = document.createElement("dt"); dt.textContent = k;
    const dd = document.createElement("dd"); dd.textContent = v;
    return [dt, dd];
  }));
}

function bg(id, url) {
  $(id).style.backgroundImage = url ? `url("${url}")` : "";
  $(id).style.display = url ? "" : "none";
}

const cap = (s) => s ? s[0].toUpperCase() + s.slice(1) : s;

// Shrink a text's font until all of it fits its box (19px down to 13px).
function fit(el, max = document.documentElement.classList.contains("tv") ? 23 : 19, min = 13) {
  for (let px = max; px >= min; px--) {
    el.style.fontSize = px + "px";
    if (el.scrollHeight <= el.clientHeight + 1) return;
  }
}

export function renderFacts(env) {
  const f = env?.data;
  const scr = document.querySelector('[data-screen="facts"]');
  for (const c of scr.querySelectorAll(".card")) c.classList.toggle("stale", !!env?.stale);
  if (!f) {
    $("fx-otd-text").textContent = env?.error ? "Facts unavailable right now" : "Loading…";
    scr.classList.add("no-ai");
    return;
  }
  const e = f.onThisDay;
  $("fx-otd-label").textContent = e ? `On this day · ${e.year}` : "On this day";
  $("fx-otd-text").textContent = e ? e.text : "—";
  bg("fx-otd-img", e?.image);

  scr.classList.toggle("no-ai", !f.ai);
  if (f.ai) {
    $("fx-ai-label").textContent = `Did you know? · ${cap(f.ai.topic)}`;
    $("fx-ai-title").textContent = f.ai.title;
    $("fx-ai-text").textContent = f.ai.text;
  }
  requestAnimationFrame(() => { fit($("fx-otd-text")); if (f.ai) fit($("fx-ai-text")); });

  const c = f.country;
  $("fx-country").style.visibility = c ? "" : "hidden";
  if (c) {
    $("fx-c-name").textContent = c.name;
    $("fx-c-name").classList.toggle("long", c.name.length > 11);
    bg("fx-c-flag", c.flag);
    bg("fx-c-map", c.map);
    rows("fx-c-dl", [
      ["Capital", c.capital],
      ["People", c.population ? big.format(c.population) : ""],
      ["Area", c.areaKm2 ? `${whole.format(Math.round(c.areaKm2 * 0.386102))} sq mi` : ""],
      ["Region", c.continent],
      ["Language", (c.languages || "").split(", ").slice(0, 3).join(", ")],
      ["Currency", c.currency],
    ]);
  }

  const s = f.state;
  $("fx-state").style.visibility = s ? "" : "hidden";
  if (s) {
    $("fx-s-name").textContent = s.name;
    $("fx-s-name").classList.toggle("long", s.name.length > 11);
    $("fx-s-nick").textContent = s.nickname || "";
    bg("fx-s-img", s.image);
    bg("fx-s-map", s.map);
    rows("fx-s-dl", [
      ["Capital", s.capital],
      ["Statehood", s.admitted ? String(s.admitted) : ""],
      ["People", s.population ? big.format(s.population) : ""],
    ]);
    // The state's fact only if it fits whole; otherwise leave it out.
    const sf = $("fx-s-fact");
    sf.textContent = s.fact || "";
    sf.style.display = "";
    requestAnimationFrame(() => {
      const body = sf.parentElement;
      if (body.scrollHeight > body.clientHeight + 1) sf.style.display = "none";
    });
  }
}
