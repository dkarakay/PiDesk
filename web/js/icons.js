// Weather icons as inline SVG (64×64, stroke = theme accent). Hand-drawn, no icon font.

const sun = `<g class="sun"><circle cx="24" cy="24" r="10"/><path d="M24 6v4M24 38v4M6 24h4M38 24h4M11 11l3 3M34 34l3 3M11 37l3-3M34 14l3-3"/></g>`;
const bigSun = `<g class="sun"><circle cx="32" cy="32" r="12"/><path d="M32 8v6M32 50v6M8 32h6M50 32h6M15 15l4 4M45 45l4 4M15 49l4-4M45 19l4-4"/></g>`;
const moon = `<path class="moon" d="M30 10a16 16 0 1 0 18 22A13 13 0 0 1 30 10z"/>`;
const smallMoon = `<path class="moon" d="M22 8a12 12 0 1 0 14 16A10 10 0 0 1 22 8z"/>`;
const cloud = (y = 0) => `<path class="cloud" transform="translate(0 ${y})" d="M20 46h28a9 9 0 0 0 0-18 13 13 0 0 0-25 3 8 8 0 0 0-3 15z"/>`;
const smallCloud = `<path class="cloud" d="M28 52h22a8 8 0 0 0 0-16 12 12 0 0 0-22 4 6 6 0 0 0 0 12z"/>`;

const icons = {
  "clear-day": bigSun,
  "clear-night": moon,
  "partly-day": sun + smallCloud,
  "partly-night": smallMoon + smallCloud,
  cloudy: cloud(),
  fog: `<path d="M12 24h40M8 32h48M14 40h36M20 48h24"/>`,
  rain: cloud(-6) + `<path class="drop" d="M24 46l-3 8M34 46l-3 8M44 46l-3 8"/>`,
  sleet: cloud(-6) + `<path class="drop" d="M24 46l-3 8M44 46l-3 8"/><circle cx="33" cy="51" r="1.5"/>`,
  snow: cloud(-6) + `<circle cx="22" cy="50" r="1.5"/><circle cx="32" cy="54" r="1.5"/><circle cx="42" cy="50" r="1.5"/>`,
  thunder: cloud(-6) + `<path class="drop" d="M34 42l-6 10h8l-6 10"/>`,
};

export function icon(name) {
  return icons[name] || icons.cloudy;
}
