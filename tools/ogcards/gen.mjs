import { chromium } from '../../web/node_modules/playwright/index.mjs';
import { execFileSync } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../..');
const outDir = path.join(root, 'internal/web/static/og');
const kinds = { oblasti: 'oblast', cities: 'city', towns: 'city', 'sofia-districts': 'district', 'plovdiv-districts': 'district', 'varna-districts': 'district' };
const langs = ['bg', 'en'];

const areas = [];
for (const [file, kind] of Object.entries(kinds)) {
  const coll = JSON.parse(fs.readFileSync(path.join(root, `data/boundaries/${file}.geojson`), 'utf8'));
  for (const f of coll.features) areas.push({ kind, props: f.properties, geometry: f.geometry });
}
const cat = Object.fromEntries(langs.map(l => [l, JSON.parse(fs.readFileSync(path.join(root, `internal/i18n/${l}.json`), 'utf8'))]));
const mascot = fs.readFileSync(path.join(root, 'internal/web/static/kanarche-mascot.svg'), 'utf8').replace(/<style>[\s\S]*?<\/style>/, '');

// Mirrors rowFrom (area.name.<slug> over name_en/name_bg) and oblastForm (seo.oblast.label.<slug> over the label with {name}).
function cardName(a, lang) {
  const c = cat[lang];
  const { slug, name_bg: bg, name_en: en } = a.props;
  let name = lang === 'bg' ? bg : (en || bg);
  if (c['area.name.' + slug]) name = c['area.name.' + slug];
  if (a.kind !== 'oblast') return name;
  const key = 'seo.oblast.label.' + slug;
  return c[key] ?? c['seo.oblast.label'].replaceAll('{name}', name);
}

const esc = s => s.replace(/&/g, '&amp;').replace(/</g, '&lt;');

// Equirectangular fit with a cos(lat) correction.
function outline(geometry, w, h) {
  const polys = geometry.type === 'Polygon' ? [geometry.coordinates] : geometry.coordinates;
  const pts = polys.flat(2);
  const k = Math.cos((pts.reduce((s, p) => s + p[1], 0) / pts.length) * Math.PI / 180);
  const xs = pts.map(p => p[0] * k), ys = pts.map(p => -p[1]);
  const [x0, x1, y0, y1] = [Math.min(...xs), Math.max(...xs), Math.min(...ys), Math.max(...ys)];
  const s = Math.min(w / (x1 - x0), h / (y1 - y0));
  const ox = (w - (x1 - x0) * s) / 2, oy = (h - (y1 - y0) * s) / 2;
  const d = polys.map(poly => poly.map(r => r.map((p, i) => (i ? 'L' : 'M') + ((p[0] * k - x0) * s + ox).toFixed(1) + ' ' + ((-p[1] - y0) * s + oy).toFixed(1)).join('') + 'Z').join('')).join('');
  return `<svg viewBox="0 0 ${w} ${h}" width="${w}" height="${h}"><path d="${d}" fill="#edf5ff" stroke="#0f62fe" stroke-width="4" stroke-linejoin="round" fill-rule="evenodd"/></svg>`;
}

// All oblast outlines in one frame, for the home card.
function countryOutline() {
  const polys = areas.filter(a => a.kind === 'oblast').flatMap(({ geometry: g }) => g.type === 'Polygon' ? [g.coordinates] : g.coordinates);
  const pts = polys.flat(2);
  const k = Math.cos(42.7 * Math.PI / 180);
  const xs = pts.map(p => p[0] * k), ys = pts.map(p => -p[1]);
  const x0 = Math.min(...xs), y0 = Math.min(...ys);
  const s = Math.min(500 / (Math.max(...xs) - x0), 490 / (Math.max(...ys) - y0));
  const oy = (490 - (Math.max(...ys) - y0) * s) / 2;
  return polys.map(poly => `<path d="${poly.map(r => r.map((p, i) => (i ? 'L' : 'M') + ((p[0] * k - x0) * s).toFixed(1) + ' ' + ((-p[1] - y0) * s + oy).toFixed(1)).join('') + 'Z').join('')}" stroke-width="2"/>`).join('');
}

const dots = (list, r) => list.map(([x, y]) => `<circle cx="${x}" cy="${y}" r="${r}"/>`).join('');
const solid = 'style="fill:#0f62fe;stroke:none"';
const art = {
  home: countryOutline(),
  pm25: `<circle cx="250" cy="245" r="200"/><g ${solid}>${dots([[190,130],[300,150],[140,230],[245,215],[350,250],[190,320],[290,340],[250,110],[120,300],[370,180],[235,290],[320,295]], 14)}</g>`,
  pm10: `<circle cx="250" cy="245" r="200"/><g ${solid}>${dots([[190,150],[320,185],[165,295],[300,335]], 50)}</g>`,
  air: `<path d="M60 450V290L160 210L260 290V450Z"/><path d="M300 450L318 180H372L390 450Z"/><path d="M30 450H470" fill="none"/>${dots([[350,135]], 28)}${dots([[395,90]], 38)}${dots([[450,45]], 30)}`,
  ranking: [460, 390, 310, 240, 170].map((w, i) => `<rect x="20" y="${45 + i * 84}" width="${w}" height="60" rx="8"/>`).join(''),
  uv: `${dots([[250,245]], 105)}<path fill="none" stroke-width="18" d="${Array.from({ length: 8 }, (_, i) => { const a = i * Math.PI / 4, c = Math.cos(a), s = Math.sin(a); return `M${(250 + 140 * c).toFixed(0)} ${(245 + 140 * s).toFixed(0)}L${(250 + 205 * c).toFixed(0)} ${(245 + 205 * s).toFixed(0)}`; }).join('')}"/>`,
  pollen: `<path fill="none" stroke-width="10" d="M200 470V230M200 390C140 390 110 350 105 310C160 310 195 340 200 390"/>${[0,60,120,180,240,300].map(a => `<ellipse cx="200" cy="105" rx="45" ry="68" transform="rotate(${a} 200 175)"/>`).join('')}${dots([[200,175]], 38)}<g ${solid}>${dots([[345,120],[410,165],[360,215],[440,95],[420,255],[465,200]], 13)}</g>`,
  bathing: `${dots([[370,110]], 70)}<path d="M20 270q58 -46 115 0t115 0t115 0t115 0V450H20Z"/>${[340, 400].map(y => `<path fill="none" d="M20 ${y}q58 -46 115 0t115 0t115 0t115 0"/>`).join('')}`,
  // Microcontroller board wired to a sensor module, the parts in the build guide.
  build: `<rect x="40" y="100" width="190" height="330" rx="14"/><rect x="85" y="140" width="100" height="120" rx="6"/><rect x="105" y="385" width="60" height="45" rx="4"/><path d="${[130,170,210,250,290,330].map(y => `M15 ${y}H40M230 ${y}H255`).join('')}"/><path fill="none" d="M255 250C310 250 300 190 350 190M255 290C325 290 300 230 350 230M255 330C340 330 310 270 350 270"/><rect x="350" y="150" width="130" height="165" rx="10"/><rect x="385" y="175" width="60" height="55" rx="6"/>${dots([[380,280],[450,280]], 12)}`,
};

// Card name and the catalogue key of its heading. Mirrors pageCards in internal/web/render.go.
const pages = [
  ['home', 'seo.home.title'], ['pm25', 'pm25.h1'], ['pm10', 'pm10.h1'], ['air', 'air_pollution.h1'],
  ['ranking', 'ranking.h1'], ['uv', 'uv.h1'], ['pollen', 'pollen_page.h1'], ['bathing', 'bathing.h1'], ['build', 'build.h1'],
];

const html = (text, drawing, lang) => `<html><body style="margin:0"><style>
body{width:1200px;height:630px;background:#f7f8fa;font-family:"IBM Plex Sans","Helvetica Neue",Arial,sans-serif;color:#161616;position:relative;overflow:hidden}
.card{position:absolute;inset:40px;background:#fff;border:2px solid #c6c6c6;border-radius:8px}
.l{position:absolute;left:80px;top:80px;width:540px;height:400px;display:flex;align-items:center}
.n{width:540px;font-size:96px;font-weight:700;line-height:1.1;letter-spacing:-1px}
.o{position:absolute;right:70px;top:70px;width:500px;height:490px}
.b{position:absolute;left:80px;bottom:70px;display:flex;align-items:center;gap:14px;font-size:38px;font-weight:700;color:#0f62fe}
.b svg{width:64px;height:64px}
</style><div class="card"></div>
<div class="l"><div class="n" id="n">${esc(text)}</div></div><div class="o">${drawing}</div>
<div class="b">${mascot}<span>${esc(cat[lang]['brand.wordmark'])}</span></div></body></html>`;

// Shrinks the text until it fits the line limit inside the box without breaking a word.
const fit = ({ max, min, lineHeight, lines }) => {
  const n = document.getElementById('n');
  n.style.lineHeight = lineHeight;
  for (let px = max; px >= min; px -= 2) {
    n.style.fontSize = px + 'px';
    if (n.scrollWidth <= n.clientWidth && n.offsetHeight <= px * lineHeight * lines + 1) return px;
  }
  return 0;
};
const areaFit = { max: 96, min: 40, lineHeight: 1.1, lines: 2 };
const pageFit = { max: 80, min: 48, lineHeight: 1.12, lines: 4 };

const cards = [];
for (const lang of langs) {
  for (const a of areas) {
    cards.push({ lang, name: a.props.slug, text: cardName(a, lang), drawing: outline(a.geometry, 500, 490), fit: areaFit });
  }
  for (const [name, key] of pages) {
    if (!cat[lang][key]) throw new Error(`${lang}: no ${key}`);
    // Presentation attributes, not CSS, so the area outlines stay untouched.
    const drawing = `<svg viewBox="0 0 500 490" width="500" height="490" overflow="visible" fill="#edf5ff" stroke="#0f62fe" stroke-width="4" stroke-linejoin="round" stroke-linecap="round">${art[name]}</svg>`;
    cards.push({ lang, name: 'page-' + name, text: cat[lang][key], drawing, fit: pageFit });
  }
}

const b = await chromium.launch();
const pg = await b.newPage({ viewport: { width: 1200, height: 630 } });
const cdp = await pg.context().newCDPSession(pg);
await cdp.send('DOM.enable');
await cdp.send('CSS.enable');
let total = 0, count = 0;
const fonts = new Set();
for (const card of cards) {
  const { lang, name } = card;
  await pg.setContent(html(card.text, card.drawing, lang));
  const px = await pg.evaluate(fit, card.fit);
  if (!px) throw new Error(`${lang}/${name}: text does not fit`);
  const doc = await cdp.send('DOM.getDocument');
  const { nodeId } = await cdp.send('DOM.querySelector', { nodeId: doc.root.nodeId, selector: '#n' });
  for (const f of (await cdp.send('CSS.getPlatformFontsForNode', { nodeId })).fonts) fonts.add(f.familyName);
  const raw = await pg.screenshot();
  const png = execFileSync('pngquant', ['--quality', '60-90', '--colors', '32', '-'], { input: raw, maxBuffer: 1 << 24 });
  const dir = path.join(outDir, lang);
  fs.mkdirSync(dir, { recursive: true });
  fs.writeFileSync(path.join(dir, name + '.png'), png);
  total += png.length;
  count++;
  if (px < card.fit.max) console.log(`${lang}/${name}: ${px}px`);
}
await b.close();
console.log(`${count} cards, ${total} bytes, fonts: ${[...fonts].join(', ')}`);
