#!/usr/bin/env node
// Regenerates the Getting started screenshots on /about from https://kanarche.eu.
// Read-only browsing of production. Needs `npm ci` in web/ and its Chromium.
//
//   node tools/about-screenshots.mjs [--base https://kanarche.eu] [--only layers,areas]
//
// Output: internal/web/static/about/start-<step>-<lang>-<theme>.webp, 560x460.
// Annotations are injected DOM (ring plus numbered badge), so a rerun redraws them.
import { mkdir, writeFile } from 'node:fs/promises'
import { dirname, resolve } from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'

const here = dirname(fileURLToPath(import.meta.url))
const { chromium } = await import(pathToFileURL(resolve(here, '../web/node_modules/@playwright/test/index.mjs')).href)

const args = process.argv.slice(2)
const opt = (name, dflt) => (args.includes(name) ? args[args.indexOf(name) + 1] : dflt)
const BASE = opt('--base', 'https://kanarche.eu')
const ONLY = opt('--only', '')
const OUT = resolve(here, '../internal/web/static/about')
const W = 560
const H = 460
const MAX_BYTES = 60 * 1024

const LANGS = { bg: { prefix: '', locale: 'bg-BG', uv: 'UV индекс', pollen: 'Прашец', sea: 'Води за къпане', fires: 'Пожари (топлинни сигнали)', gas: 'Озон', warnings: 'Предупреждения за времето' }, en: { prefix: '/en', locale: 'en-GB', uv: 'UV index', pollen: 'Pollen', sea: 'Bathing water', fires: 'Fires (heat signals)', gas: 'Ozone', warnings: 'Weather warnings' } }
const THEMES = ['light', 'dark']

// Draws a ring around the box and a numbered badge on its top-left corner.
// Inline style is set through CSSOM: the site CSP has no 'unsafe-inline' for style attributes.
async function annotate(page, boxes) {
  await page.evaluate((list) => {
    list.forEach((b, i) => {
      const ring = document.createElement('div')
      Object.assign(ring.style, {
        position: 'fixed', left: b.x - 4 + 'px', top: b.y - 4 + 'px',
        width: b.w + 8 + 'px', height: b.h + 8 + 'px', boxSizing: 'border-box',
        border: '3px solid #ff5a1f', borderRadius: '10px', zIndex: '2147483647',
        boxShadow: '0 0 0 2px #fff', pointerEvents: 'none',
      })
      const badge = document.createElement('div')
      badge.textContent = String(b.n ?? i + 1)
      Object.assign(badge.style, {
        position: 'absolute', left: '-14px', top: '-14px', width: '24px', height: '24px',
        borderRadius: '50%', background: '#ff5a1f', color: '#fff', font: '700 14px/24px system-ui, sans-serif',
        textAlign: 'center', boxShadow: '0 0 0 2px #fff',
      })
      ring.append(badge)
      document.body.append(ring)
    })
  }, boxes)
}

const box = async (page, sel) => {
  const r = await page.locator(sel).first().boundingBox()
  return { x: r.x, y: r.y, w: r.width, h: r.height }
}

async function settleMap(page) {
  await page.waitForLoadState('networkidle')
  await page.locator('canvas.maplibregl-canvas').first().waitFor()
  // Tiles and hexes keep painting after the network goes quiet.
  await page.waitForTimeout(3000)
}

// The central beach in Varna, with sites of other classes around it.
const SEA_VIEW = { lat: 43.2022, lng: 27.925, zoom: 12 }

async function layerOn(page, label) {
  await page.locator('.map__layers .colmenu__btn').click()
  await page.locator('.map__layers').getByLabel(label, { exact: true }).check()
  await page.keyboard.press('Escape')
  await page.waitForLoadState('networkidle')
  await page.waitForTimeout(3000)
}

const STEPS = {
  async layers(page, { prefix }) {
    await page.setViewportSize({ width: 1280, height: 800 })
    await page.goto(`${BASE}${prefix}/`)
    await settleMap(page)
    await page.locator('.map__layers .colmenu__btn').click()
    await page.locator('.map__layers .colmenu__panel').waitFor()
    await page.waitForTimeout(500)
    const map = await box(page, '#map')
    const panel = await box(page, '.map__layers .colmenu__panel')
    const btn = await box(page, '.map__layers .colmenu__btn')
    await annotate(page, [{ ...btn, n: 1 }, { ...panel, n: 2 }])
    // The menu now lists enough layers (down to Pollen) to overflow 460px, so capture taller and let toWebp scale down.
    const height = Math.ceil(panel.y + panel.h + 12 - (map.y - 8))
    return { x: map.x - 16, y: map.y - 8, width: Math.round((height * W) / H), height }
  },
  async uv(page, { prefix, uv }) {
    await page.setViewportSize({ width: 1280, height: 800 })
    await page.goto(`${BASE}${prefix}/`)
    await settleMap(page)
    await page.locator('.map__layers .colmenu__btn').click()
    const item = page.locator('.map__layers').getByLabel(uv, { exact: true })
    await item.check()
    await page.waitForLoadState('networkidle')
    await page.waitForTimeout(3000)
    const map = await box(page, '#map')
    const panel = await box(page, '.map__layers .colmenu__panel')
    const tick = await box(page, `.map__layers label:has-text("${uv}")`)
    await annotate(page, [{ ...tick, n: 1 }])
    const height = Math.ceil(panel.y + panel.h + 12 - (map.y - 8))
    return { x: map.x - 16, y: map.y - 8, width: Math.round((height * W) / H), height }
  },
  async ranking(page, { prefix }) {
    // Wide enough for the days-over column, which narrow screens hide; toWebp scales the clip down.
    const width = 760
    const height = Math.round((width * H) / W)
    await page.setViewportSize({ width, height: 900 })
    await page.goto(`${BASE}${prefix}/ranking`)
    await page.waitForLoadState('networkidle')
    const head = await box(page, 'h1')
    const table = await box(page, 'table.ranking')
    await annotate(page, [{ ...table, h: Math.min(table.h, head.y - 8 + height - table.y - 12), n: 1 }])
    return { x: 0, y: head.y - 8, width, height }
  },
  async window(page, { prefix }) {
    await page.setViewportSize({ width: 1280, height: 800 })
    await page.goto(`${BASE}${prefix}/`)
    await settleMap(page)
    await page.locator('.map-window__btn').click()
    await page.locator('.map-window__panel').waitFor()
    await page.waitForTimeout(500)
    const map = await box(page, '#map')
    const panel = await box(page, '.map-window__panel')
    const btn = await box(page, '.map-window__btn')
    await annotate(page, [{ ...btn, n: 1 }, { ...panel, n: 2 }])
    return { x: map.x - 16, y: map.y + map.h - H + 8, width: W, height: H }
  },
  async areas(page, { prefix }) {
    await page.setViewportSize({ width: W, height: 900 })
    await page.goto(`${BASE}${prefix}/area/plovdiv`)
    await page.waitForLoadState('networkidle')
    await page.waitForTimeout(1500)
    const sum = await box(page, '.area-summary')
    await annotate(page, [{ ...sum, n: 1 }])
    return { x: 0, y: sum.y - 150, width: W, height: H }
  },
  async embed(page, { prefix }) {
    await page.setViewportSize({ width: W, height: H })
    await page.goto(`${BASE}${prefix}/embed?area=plovdiv-oblast`)
    await settleMap(page)
    await annotate(page, [{ x: 4, y: 4, w: W - 8, h: H - 8, n: 1 }])
    return { x: 0, y: 0, width: W, height: H }
  },
  // Wide enough for the arrow strip and the readout cards under the map to share one shot.
  async below(page, { prefix }) {
    await page.setViewportSize({ width: 700, height: 900 })
    await page.goto(`${BASE}${prefix}/`)
    await settleMap(page)
    await page.locator('.scroll-cue').evaluate((el) => window.scrollBy(0, el.getBoundingClientRect().top - 60))
    await page.waitForTimeout(800)
    const cue = await box(page, '.scroll-cue')
    await annotate(page, [{ ...cue, n: 1 }])
    return { x: 0, y: cue.y - 40, width: 700, height: Math.round((700 * H) / W) }
  },
  async pollen(page, { prefix, pollen }) {
    await page.setViewportSize({ width: 1280, height: 800 })
    await page.goto(`${BASE}${prefix}/`)
    await settleMap(page)
    await layerOn(page, pollen)
    const legend = page.locator('.scale--onmap')
    if ((await legend.getAttribute('open')) === null) await legend.locator('> .scale__toggle').click()
    await page.waitForTimeout(1500)
    const map = await box(page, '#map')
    await annotate(page, [{ ...(await box(page, '.scale--onmap')), n: 1 }])
    const height = 560
    return { x: map.x, y: map.y + map.h - height, width: Math.round((height * W) / H), height }
  },
  async sea(page, { prefix, sea }) {
    await page.setViewportSize({ width: 1280, height: 800 })
    // The saved view a returning visitor has puts the site in the middle of the map.
    await page.addInitScript((v) => localStorage.setItem('kanarche:map-view', v), JSON.stringify(SEA_VIEW))
    await page.goto(`${BASE}${prefix}/#layers=none`)
    await settleMap(page)
    await layerOn(page, sea)
    const map = await box(page, '#map')
    await page.mouse.click(map.x + map.w / 2, map.y + map.h / 2)
    await page.locator('.map-sea .sea-panel').waitFor()
    await page.waitForTimeout(1000)
    const panel = await box(page, '.map-sea .sea-panel')
    const height = Math.max(H, Math.ceil(panel.h + 32))
    const width = Math.round((height * W) / H)
    return { x: panel.x + panel.w + 16 - width, y: Math.max(map.y, panel.y - 16), width, height }
  },
  // Needs at least one live signal: the map is centred on the first one in Bulgaria.
  async fires(page, { prefix, fires }) {
    const { fires: signals } = await (await fetch(`${BASE}/api/v1/fires`)).json()
    const at = signals.find((f) => f.lat > 41.2 && f.lat < 44.2 && f.lon > 22.4 && f.lon < 28.6)
    if (!at) throw new Error('no fire signal in Bulgaria right now')
    await page.setViewportSize({ width: 1280, height: 800 })
    await page.addInitScript((v) => localStorage.setItem('kanarche:map-view', v), JSON.stringify({ lat: at.lat, lng: at.lon, zoom: 11 }))
    await page.goto(`${BASE}${prefix}/#layers=none`)
    await settleMap(page)
    await layerOn(page, fires)
    const map = await box(page, '#map')
    const mid = { x: map.x + map.w / 2, y: map.y + map.h / 2 }
    await page.mouse.click(mid.x, mid.y)
    await page.locator('.fire-card').waitFor()
    await page.waitForTimeout(1000)
    const card = await box(page, '.fire-card')
    await annotate(page, [{ ...card, n: 2 }, { x: mid.x - 16, y: mid.y - 16, w: 32, h: 32, n: 1 }])
    const left = Math.min(card.x, mid.x - 20) - 24
    const width = Math.max(W, Math.ceil(Math.max(card.x + card.w, mid.x + 20) + 24 - left))
    const height = Math.round((width * H) / W)
    return { x: left, y: Math.max(map.y, Math.min(card.y - 24, mid.y - height / 2)), width, height }
  },
  // Needs fresh official data: without it the map has no diamonds. Warning triangles would cover them.
  async gases(page, { prefix, gas, warnings }) {
    await page.setViewportSize({ width: 1280, height: 800 })
    await page.goto(`${BASE}${prefix}/`)
    await settleMap(page)
    await page.locator('.map__layers .colmenu__btn').click()
    await page.locator('.map__layers').getByLabel(warnings, { exact: true }).uncheck()
    await page.keyboard.press('Escape')
    await page.locator('#metric-menu').click()
    await page.getByRole('radio', { name: gas }).first().check()
    await page.keyboard.press('Escape')
    await page.waitForTimeout(4000)
    const map = await box(page, '#map')
    await annotate(page, [{ ...(await box(page, '#metric-menu')), n: 1 }])
    const height = 640
    return { x: map.x - 16, y: map.y - 8, width: Math.round((height * W) / H), height }
  },
  async table(page, { prefix }) {
    await page.setViewportSize({ width: W, height: 900 })
    await page.goto(`${BASE}${prefix}/areas`)
    await page.waitForLoadState('networkidle')
    const controls = await box(page, '.table-controls')
    return { x: 0, y: controls.y - 16, width: W, height: H }
  },
}

// Chromium encodes the WebP itself, so no image dependency is needed.
async function toWebp(page, png) {
  for (const q of [0.82, 0.74, 0.66, 0.58, 0.5]) {
    const b64 = await page.evaluate(async ({ data, quality }) => {
      const bmp = await createImageBitmap(await (await fetch(`data:image/png;base64,${data}`)).blob())
      const c = new OffscreenCanvas(560, 460)
      c.getContext('2d').drawImage(bmp, 0, 0, 560, 460)
      const blob = await c.convertToBlob({ type: 'image/webp', quality })
      const buf = new Uint8Array(await blob.arrayBuffer())
      let s = ''
      for (const v of buf) s += String.fromCharCode(v)
      return btoa(s)
    }, { data: png.toString('base64'), quality: q })
    const out = Buffer.from(b64, 'base64')
    if (out.length <= MAX_BYTES) return out
  }
  throw new Error('image stays above the size budget at the lowest quality')
}

await mkdir(OUT, { recursive: true })
const browser = await chromium.launch()
const encoder = await (await browser.newContext()).newPage()
await encoder.goto('about:blank')
const only = ONLY ? ONLY.split(',') : Object.keys(STEPS)

for (const [lang, cfg] of Object.entries(LANGS)) {
  for (const theme of THEMES) {
    for (const step of only) {
      const ctx = await browser.newContext({ locale: cfg.locale, colorScheme: theme, viewport: { width: 1280, height: 800 } })
      const page = await ctx.newPage()
      const clip = await STEPS[step](page, cfg)
      const png = await page.screenshot({ clip })
      const webp = await toWebp(encoder, png)
      const file = `start-${step}-${lang}-${theme}.webp`
      await writeFile(resolve(OUT, file), webp)
      console.log(`${file}\t${(webp.length / 1024).toFixed(1)} KB`)
      await ctx.close()
    }
  }
}
await browser.close()
