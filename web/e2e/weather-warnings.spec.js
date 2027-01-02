import { readFileSync } from 'node:fs'
import { test, expect, mapSettled } from './fixtures.js'

// The weather warnings on the home map and the area pages. The API answer is mocked; the province shapes are the real ones.
const oblasti = JSON.parse(readFileSync(new URL('../../data/boundaries/oblasti.geojson', import.meta.url)))
const CENTRE = [25.0, 42.3]

const warning = (over = {}) => ({
  level: 3, areas: ['smolyan-oblast', 'kardzhali-oblast', 'sofia-oblast'],
  // Printed without a year, so a far expiry reads the same as the approved texts.
  sent: '2026-12-21T10:00:00Z', onset: '2026-12-21T22:00:01Z', expires: '2099-12-22T22:00:00Z',
  bg: {
    headline: 'Значителни валежи и силен вятър!',
    description: 'Значителни валежи, в крайните южни райони на областта с количества над 35 mm. Силен вятър от юг-югозапад с пориви до 25 m/s.',
  },
  en: {
    headline: 'Significant rain and strong wind!',
    description: 'Significant rain, in the southernmost parts of the province above 35 mm. Strong south-southwest wind with gusts up to 25 m/s.',
  },
  ...over,
})

const BG = {
  path: '/', layer: 'Предупреждения за времето', none: 'Няма предупреждения в момента',
  pin: 'Предупреждение за времето: оранжево ниво, Област Смолян',
  lines: ['Предупреждение за времето: оранжево ниво', 'Значителни валежи и силен вятър!', warning().bg.description,
    'В сила от 22 декември, 00:00 ч. до 23 декември, 00:00 ч.', 'Издадено от НИМХ на 21 декември, 12:00 ч. Източник: MeteoAlarm'],
}
const EN = {
  path: '/en/', layer: 'Weather warnings', none: 'No warnings right now',
  pin: 'Weather warning: orange level, Smolyan Province',
  lines: ['Weather warning: orange level', 'Significant rain and strong wind!', warning().en.description,
    'In force from 22 December, 00:00 to 23 December, 00:00.', 'Issued by NIMH on 21 December, 12:00. Source: MeteoAlarm'],
}
const DESKTOP = { viewport: { width: 1280, height: 800 } }
const PHONE = { viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true }

// A page with the mocked answer; a null list answers 503. Policy violations are collected from the first script on.
async function open(browser, context, path, list) {
  const ctx = await browser.newContext({ timezoneId: 'America/New_York', ...context })
  const page = await ctx.newPage()
  const mock = { list, asked: 0 }
  await page.addInitScript(() => {
    window.__csp = []
    document.addEventListener('securitypolicyviolation', (e) => window.__csp.push(`${e.violatedDirective} ${e.blockedURI}`))
  })
  await page.route('**/api/v1/weather-warnings', (route) => {
    mock.asked += 1
    return mock.list ? route.fulfill({ json: { warnings: mock.list } }) : route.fulfill({ status: 503, json: { error: 'unavailable' } })
  })
  await page.route('**/api/v1/boundaries', (route) => route.fulfill({
    json: {
      type: 'FeatureCollection',
      features: oblasti.features.map((f) => ({
        type: 'Feature', geometry: f.geometry, properties: { slug: f.properties.slug, name_bg: f.properties.name_bg, name_en: f.properties.name_en },
      })),
    },
  }))
  await page.goto(path)
  return { ctx, page, mock }
}
const centre = async (page, zoom = 7) => {
  await mapSettled(page)
  await page.evaluate(([c, z]) => {
    window.scrollTo({ top: 0, behavior: 'instant' })
    document.querySelector('[data-island="map"]').__map.jumpTo({ center: c, zoom: z })
  }, [CENTRE, zoom])
}
const pins = (page) => page.locator('.warning-pin')
const card = (page) => page.locator('.warning-card')
const cspErrors = (page) => page.evaluate(() => window.__csp)
const sideways = (page) => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
const shot = (page, name) => (process.env.KANARCHE_SHOT_DIR ? page.screenshot({ path: `${process.env.KANARCHE_SHOT_DIR}/${name}.png` }) : null)
const openMenu = (page) => page.locator('.map__layers .colmenu__btn').click()
const lineShown = (page) => page.evaluate(() =>
  document.querySelector('[data-island="map"]').__map.getLayoutProperty('kanarche-warnings-line', 'visibility'))

for (const [name, context, t, z, shots] of [
  ['desktop', DESKTOP, BG, 7, ['1-map', '2-map-open']], ['phone', PHONE, BG, 6.3, ['3-map-phone-menu', '3-map-phone']], ['desktop EN', DESKTOP, EN, 7, []],
]) {
  test(`${name}: a triangle per warned province opens its warning`, async ({ browser }) => {
    test.setTimeout(90_000)
    const { ctx, page } = await open(browser, context, t.path, [warning()])
    await centre(page, z)
    // The seeded sofia-oblast is no real province, so two of the three slugs have a shape.
    await expect(pins(page)).toHaveCount(2, { timeout: 30_000 })
    expect(await lineShown(page)).toBe('visible')
    if (shots[0]) {
      await openMenu(page)
      await page.waitForTimeout(3000)
      await shot(page, shots[0])
      await page.keyboard.press('Escape')
    }

    const url = page.url()
    await page.getByRole('button', { name: t.pin }).click()
    await expect(card(page)).toBeVisible()
    await expect(card(page).locator('.warning > *')).toHaveText(t.lines)
    await expect(card(page).getByRole('link', { name: 'MeteoAlarm' })).toHaveAttribute('href', 'https://www.meteoalarm.org')
    if (shots[1]) await shot(page, shots[1])
    // Neither the province nor a sensor under the triangle opened.
    expect(page.url()).toBe(url)

    const [box, view] = [await card(page).boundingBox(), page.viewportSize()]
    expect(box.x).toBeGreaterThanOrEqual(0)
    expect(box.x + box.width).toBeLessThanOrEqual(view.width)
    expect(await sideways(page)).toBeLessThanOrEqual(0)
    expect(await cspErrors(page)).toEqual([])
    await ctx.close()
  })
}

test('the triangle works from the keyboard and Escape gives the focus back', async ({ browser }) => {
  test.setTimeout(90_000)
  const { ctx, page } = await open(browser, DESKTOP, '/en/', [warning(), warning({ level: 4 })])
  await centre(page)
  const pin = page.getByRole('button', { name: 'Weather warning: red level, Smolyan Province' })
  await pin.focus()
  await page.keyboard.press('Enter')
  await expect(card(page)).toBeVisible()
  await expect(card(page)).toBeFocused()
  await expect(card(page).locator('.warning__title')).toHaveText(['Weather warning: red level', 'Weather warning: orange level'])
  await page.keyboard.press('Escape')
  await expect(card(page)).toBeHidden()
  await expect(pin).toBeFocused()
  await page.keyboard.press('Space')
  await card(page).getByRole('button', { name: 'Close' }).click()
  await expect(card(page)).toBeHidden()
  await expect(pin).toBeFocused()
  await ctx.close()
})

test('the triangle takes the pointer from the hexagon underneath and gives it back', async ({ browser }) => {
  test.setTimeout(120_000)
  const cell = (page) => page.evaluate(() => {
    const map = document.querySelector('[data-island="map"]').__map
    const f = map.queryRenderedFeatures({ layers: ['kanarche-hex-fill'] })[0]
    if (!f) return null
    const ring = f.geometry.coordinates[0].slice(1)
    return [0, 1].map((i) => ring.reduce((sum, p) => sum + p[i], 0) / ring.length)
  })
  const first = await open(browser, DESKTOP, '/en/', [])
  await mapSettled(first.page)
  await expect.poll(() => cell(first.page), { timeout: 30_000 }).not.toBeNull()
  const [x, y] = await cell(first.page)
  await first.ctx.close()

  // One warned province, drawn as a small square around a hexagon, so its triangle sits on that hexagon.
  const { ctx, page } = await open(browser, DESKTOP, '/en/', [warning()])
  const d = 0.001
  await page.route('**/api/v1/boundaries', (route) => route.fulfill({ json: { type: 'FeatureCollection', features: [{
    type: 'Feature', properties: { slug: 'smolyan-oblast', name_bg: 'Смолян', name_en: 'Smolyan' },
    geometry: { type: 'Polygon', coordinates: [[[x - d, y - d], [x + d, y - d], [x + d, y + d], [x - d, y + d], [x - d, y - d]]] },
  }] } }))
  await page.reload()
  await mapSettled(page)
  await expect(pins(page)).toHaveCount(1, { timeout: 30_000 })
  const state = () => page.evaluate(() => {
    const map = document.querySelector('[data-island="map"]').__map
    return {
      hex: map.queryRenderedFeatures({ layers: ['kanarche-hex-fill'] }).some((f) => f.state.hover),
      tips: [...document.querySelectorAll('.hex-tip')].filter((t) => !t.hidden).map((t) => t.textContent),
    }
  })
  const box = await pins(page).boundingBox()
  const [cx, cy] = [box.x + box.width / 2, box.y + box.height / 2]
  // Just outside the triangle's button. At a high zoom the hexagon is wider than the button.
  const beside = [box.x - 4, cy]
  const onHex = { hex: true, tips: [expect.stringContaining('PM2.5')] }
  await page.mouse.move(...beside)
  await expect.poll(state).toEqual(onHex)
  await page.mouse.move(cx, cy, { steps: 5 })
  await expect.poll(state).toEqual({ hex: false, tips: [EN.pin] })
  await shot(page, 'hover-pin')
  await page.mouse.move(...beside, { steps: 5 })
  await expect.poll(state).toEqual(onHex)

  // The wind is drawn in the same box and later; the triangle stays above it.
  const above = await pins(page).evaluate((el) => {
    const wind = document.createElement('canvas')
    wind.style.cssText = 'position:absolute;inset:0;width:100%;height:100%'
    el.parentElement.append(wind)
    const r = el.getBoundingClientRect()
    const top = document.elementFromPoint(r.x + r.width / 2, r.y + r.height / 2)
    wind.remove()
    return el.contains(top)
  })
  expect(above).toBe(true)
  await ctx.close()
})

test('the layer switches off, stays off after a reload, and comes back', async ({ browser }) => {
  test.setTimeout(120_000)
  const { ctx, page } = await open(browser, DESKTOP, '/en/', [warning()])
  await centre(page)
  await expect(pins(page)).toHaveCount(2, { timeout: 30_000 })
  await openMenu(page)
  const box = page.locator('.map__layers').getByLabel(EN.layer, { exact: true })
  await expect(box).toBeChecked()
  await expect(page.locator('.map-layers__warnings')).toBeHidden()
  await box.uncheck()
  await expect(pins(page)).toHaveCount(0)
  expect(await lineShown(page)).toBe('none')
  await page.reload()
  await mapSettled(page)
  await openMenu(page)
  await expect(box).not.toBeChecked()
  await expect(pins(page)).toHaveCount(0)
  await box.check()
  await expect(pins(page)).toHaveCount(2, { timeout: 30_000 })
  await ctx.close()
})

test('only an empty answer says there are no warnings', async ({ browser }) => {
  test.setTimeout(120_000)
  for (const [list, visible] of [[[], true], [null, false]]) {
    const { ctx, page, mock } = await open(browser, DESKTOP, '/', list)
    await mapSettled(page)
    await expect.poll(() => mock.asked, { timeout: 30_000 }).toBeGreaterThan(0)
    await openMenu(page)
    const note = page.locator('.map-layers__warnings')
    if (visible) await expect(note).toHaveText(BG.none)
    await expect(note).toBeVisible({ visible })
    await expect(pins(page)).toHaveCount(0)
    await ctx.close()
  }
})

for (const [name, context, path, t, file] of [
  ['BG desktop', DESKTOP, '/area/sofia', BG, '4-area'],
  ['BG phone', PHONE, '/area/sofia', BG, '5-area-phone'],
  ['EN dark', { ...DESKTOP, colorScheme: 'dark' }, '/en/area/sofia', EN, '6-area-en-dark'],
]) {
  test(`${name}: a city page shows the warning of its province under the heading`, async ({ browser }) => {
    const { ctx, page } = await open(browser, context, path, [warning(), warning({ areas: ['smolyan-oblast'], level: 4 })])
    const box = page.locator('.weather-warnings')
    await expect(box).toBeVisible({ timeout: 20_000 })
    await expect(box.locator('.warning > *')).toHaveText(t.lines)
    await page.waitForTimeout(1500)
    await shot(page, file)
    const top = (await box.boundingBox()).y
    expect(top).toBeGreaterThan((await page.locator('h1').boundingBox()).y)
    expect(top).toBeLessThan((await page.locator('.map-shell').boundingBox()).y)
    expect(await sideways(page)).toBeLessThanOrEqual(0)
    expect(await cspErrors(page)).toEqual([])
    await ctx.close()
  })
}

test('an area page without a warning has no box and no gap', async ({ browser }) => {
  const heights = []
  for (const list of [[], null, [warning({ areas: ['smolyan-oblast'] })]]) {
    const { ctx, page, mock } = await open(browser, PHONE, '/area/sofia', list)
    await expect.poll(() => mock.asked, { timeout: 20_000 }).toBeGreaterThan(0)
    const box = page.locator('.weather-warnings')
    await expect(box).toBeHidden()
    heights.push(await box.evaluate((el) => el.getBoundingClientRect().height + el.childElementCount))
    await ctx.close()
  }
  expect(heights).toEqual([0, 0, 0])
})

test('markup and long lines in the feed stay text and wrap on a phone', async ({ browser }) => {
  const text = `<img src=x onerror=alert(1)> & ${'дълго'.repeat(60)}`
  const { ctx, page } = await open(browser, PHONE, '/area/sofia', [warning({ bg: { headline: text, description: text } })])
  const box = page.locator('.weather-warnings')
  await expect(box.locator('.warning__headline')).toHaveText(text, { timeout: 20_000 })
  await expect(box.locator('img')).toHaveCount(0)
  expect(await sideways(page)).toBeLessThanOrEqual(0)
  await ctx.close()
})
