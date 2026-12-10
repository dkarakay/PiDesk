// Full-screen weather: now, details, next 12 hours, 7 days.
import { icon } from "./icons.js";

const $ = (id) => document.getElementById(id);
const r = Math.round;
let f = null;

export function setupWeather(cfg) {
  const tz = cfg.timezone;
  f = {
    hour: new Intl.DateTimeFormat("en-GB", { timeZone: tz, hour: "2-digit", hourCycle: "h23" }),
    hm: new Intl.DateTimeFormat("en-GB", { timeZone: tz, hour: "2-digit", minute: "2-digit", hourCycle: "h23" }),
    day: new Intl.DateTimeFormat("en-US", { timeZone: "UTC", weekday: "short" }),
  };
}

function uvLabel(uv) {
  if (uv < 3) return "Low";
  if (uv < 6) return "Moderate";
  if (uv < 8) return "High";
  if (uv < 11) return "Very high";
  return "Extreme";
}

export function renderWeatherScreen(env, cfg) {
  if (!f) return;
  for (const c of document.querySelectorAll(".weather-card")) c.classList.toggle("stale", !!env?.stale);
  const w = env?.data;
  if (!w) {
    $("wx-cond").textContent = env?.error ? "Weather unavailable" : "Loading…";
    return;
  }
  const today = w.days[0];
  $("wx-label").textContent = `Now · ${cfg.location}`;
  $("wx-icon").innerHTML = icon(w.current.icon);
  $("wx-temp").textContent = r(w.current.temp);
  $("wx-unit").textContent = w.tempUnit;
  $("wx-cond").textContent = w.current.text;
  $("wx-hilo").textContent = `H ${r(today.high)}° · L ${r(today.low)}°`;

  const rows = [
    ["Feels like", `${r(w.current.feelsLike)}°`],
    ["Humidity", `${r(w.current.humidity)}%`],
    [`Wind ${w.windUnit}`, `${r(w.current.wind)}`],
    [`UV · ${uvLabel(today.uv)}`, `${r(today.uv)}`],
    ["Sunrise", f.hm.format(new Date(w.sunrise * 1000))],
    ["Sunset", f.hm.format(new Date(w.sunset * 1000))],
  ];
  $("wx-dl").replaceChildren(...rows.map(([k, v]) => {
    const cell = document.createElement("div");
    const dt = document.createElement("dt"); dt.textContent = k;
    const dd = document.createElement("dd"); dd.textContent = v;
    cell.append(dt, dd);
    return cell;
  }));

  const now = Date.now() / 1000;
  const hours = (w.hours || []).filter((h) => h.time + 3600 > now).slice(0, 12);
  $("wx-hours").replaceChildren(...hours.map((h, i) => {
    const d = document.createElement("div");
    d.className = "wx-h";
    const pp = h.precipProb >= 10 ? `${h.precipProb}%` : "";
    d.innerHTML = `<span class="hh">${i === 0 ? "Now" : f.hour.format(new Date(h.time * 1000))}</span>` +
      `<svg viewBox="0 0 64 64">${icon(h.icon)}</svg><b>${r(h.temp)}°</b>` +
      `<span class="pp${h.precipProb >= 40 ? " wet" : ""}">${pp}</span>`;
    return d;
  }));

  $("wx-days").replaceChildren(...w.days.slice(0, 7).map((d, i) => {
    const el = document.createElement("div");
    el.className = "wx-d" + (i === 0 ? " today" : "");
    const name = i === 0 ? "Today" : f.day.format(new Date(d.date + "T12:00:00Z"));
    el.innerHTML = `<span class="dn">${name}</span><svg viewBox="0 0 64 64">${icon(d.icon)}</svg>` +
      `<b>${r(d.high)}°</b><em>${r(d.low)}°</em>`;
    return el;
  }));
}
