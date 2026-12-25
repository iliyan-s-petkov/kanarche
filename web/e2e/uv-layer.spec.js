import { test, expect, mapSettled } from './fixtures.js'

// The home map's UV layer. /api/v1/uv is mocked: every province the server draws reads 6 (level 2).
const CENTRE = [23.32, 42.69]
// Inside Sofia province, clear of the area marker and the sensors at its centre.
const CLICK = [23.0, 42.45]

async function mockUV(page) {
  await page.route('**/api/v1/uv', async (route) => {
    const boundaries = await (await page.request.get('/api/v1/boundaries')).json()
    const areas = boundaries.features.map((f) => ({ slug: f.properties.slug, value: 6, level: 2 }))
    await route.fulfill({ json: { date: '2026-12-25', forecast: true, areas, attribution: {} } })
  })
}

async function prepareMap(page, path) {
  const placed = page.waitForResponse(/\/api\/v1\/hexes/)
  await page.goto(path)
  await placed
  await mapSettled(page)
  await page.evaluate((c) => {
    document.querySelector('.map-shell').scrollIntoView({ block: 'start', behavior: 'instant' })
    document.querySelector('[data-island="map"]').__map.jumpTo({ center: c, zoom: 8 })
  }, CENTRE)
}

async function toggle(page, label, on = true) {
  await page.locator('.map__layers .colmenu__btn').click()
  const box = page.locator('.map__layers').getByLabel(label, { exact: true })
  if (on) await box.check()
  else await box.uncheck()
  await page.keyboard.press('Escape')
}

const boxState = (page, key) => page.locator(`[data-layer-key="view:${key}"]`).isChecked()
const layout = (page, id) => page.evaluate((l) =>
  document.querySelector('[data-island="map"]').__map.getLayoutProperty(l, 'visibility'), id)
const uvAt = (page) => page.evaluate((c) => {
  const map = document.querySelector('[data-island="map"]').__map
  const p = map.project(c)
  const f = map.queryRenderedFeatures(p, { layers: ['uv-fill'] })[0]
  if (!f) return null
  const box = map.getCanvas().getBoundingClientRect()
  return { slug: f.properties.slug, level: f.properties.level, x: box.left + p.x, y: box.top + p.y }
}, CLICK)

for (const shape of [
  { name: 'desktop', path: '/en/', uv: 'UV index', pollen: 'Pollen', title: 'UV index, highest today', first: '0 to 2, low', prefix: '/en', context: { viewport: { width: 1440, height: 900 } } },
  { name: 'phone', path: '/', uv: 'UV индекс', pollen: 'Прашец', title: 'UV индекс, най-високо днес', first: '0 до 2, нисък', prefix: '', context: { viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true } },
]) {
  test(`${shape.name}: the UV layer fills and numbers the provinces`, async ({ browser }, testInfo) => {
    testInfo.setTimeout(60000)
    const context = await browser.newContext(shape.context)
    const page = await context.newPage()
    await mockUV(page)
    await prepareMap(page, shape.path)

    const key = page.locator('.scale--onmap .scale__uv')
    await expect(key).toBeHidden()
    await toggle(page, shape.uv)
    await expect(key.locator('.legend__row')).toHaveCount(5)
    await expect(key.locator('.legend__row').first()).toHaveText(shape.first)
    let at = null
    await expect.poll(async () => { at = await uvAt(page); return at && `${at.slug}:${at.level}` }, { timeout: 20000 })
      .toBe('sofia-oblast:2')
    expect(await layout(page, 'kanarche-hex-fill')).toBe('none')
    // One number per province, and the setData count matches the boundaries.
    expect(await page.evaluate(async () => {
      const data = await document.querySelector('[data-island="map"]').__map.getSource('uv-numbers').getData()
      return new Set(data.features.map((f) => f.properties.slug)).size
    })).toBe(28)

    const pill = page.locator('.scale--onmap > .scale__toggle .scale__toggle-label')
    await expect(pill).toHaveText(shape.title)

    // Pollen takes UV's place and back again.
    await toggle(page, shape.pollen)
    expect(await boxState(page, 'uv')).toBe(false)
    await expect(key).toHaveAttribute('hidden')
    await toggle(page, shape.uv)
    expect(await boxState(page, 'pollen')).toBe(false)
    await expect(pill).toHaveText(shape.title)
    expect(await layout(page, 'kanarche-hex-fill')).toBe('none')

    // A metric change and a replay leave the grid hidden and the key UV.
    await page.evaluate(() => { location.hash = 'metric=P1' })
    await mapSettled(page)
    await page.locator('.map-play__btn').first().click()
    await expect(page.locator('.map-play__scrub')).toBeVisible()
    expect(await layout(page, 'kanarche-hex-fill')).toBe('none')
    await expect(pill).toHaveText(shape.title)

    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true)

    await expect(async () => {
      await mapSettled(page)
      at = await uvAt(page)
      expect(at?.slug).toBe('sofia-oblast')
      if (shape.context.hasTouch) await page.touchscreen.tap(at.x, at.y)
      else await page.mouse.click(at.x, at.y)
      await page.waitForURL(`**${shape.prefix}/area/sofia-oblast`, { timeout: 4000 })
    }).toPass({ timeout: 30000 })
    await context.close()
  })
}

test('a 503 unticks the box and leaves the air quality map', async ({ browser }) => {
  const context = await browser.newContext({ viewport: { width: 1440, height: 900 } })
  const page = await context.newPage()
  await page.route('**/api/v1/uv', (route) => route.fulfill({ status: 503, json: {} }))
  await prepareMap(page, '/en/')
  await page.locator('.map__layers .colmenu__btn').click()
  const box = page.locator('.map__layers').getByLabel('UV index', { exact: true })
  await box.click()
  await expect(box).not.toBeChecked()
  expect(await layout(page, 'kanarche-hex-fill')).not.toBe('none')
  await context.close()
})
