import { chromium } from 'playwright';
const [url, out, wait='4000', scale='1'] = process.argv.slice(2); const s=+scale;
const b = await chromium.launch();
const p = await b.newPage({ viewport: { width: Math.round(800/s), height: Math.round(480/s) }, deviceScaleFactor: s });
try { await p.goto(url, { waitUntil: 'load', timeout: 30000 }); } catch (e) { console.error('goto:', e.message); }
await p.waitForTimeout(+wait);
await p.screenshot({ path: out });
const m = await p.evaluate(() => ({ sw: document.documentElement.scrollWidth, sh: document.documentElement.scrollHeight, title: document.title }));
console.log(out, JSON.stringify(m));
await b.close();
