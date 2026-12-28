import { test, expect, mapSettled } from './fixtures.js'

// OpenProject #683: star a sensor so the home map opens on it.
// The helpers below are the ones sidedock.spec.js uses.
const KEY = 'kanarche:favourite-sensor'
const WIDE = { viewport: { width: 1440, height: 900 } }
const PHONE = { viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true }
const shot = (page, name) => process.env.E2E_SHOT_DIR && page.screenshot({ path: `${process.env.E2E_SHOT_DIR}/${name}.png` })

async function prepareMap(page, path = '/en/') {
  // The opening camera (favourite, saved view, geoip) is placed before the first
  // hex paint, and the style can report loaded and idle before that jump runs.
  // The first hexes response marks the camera as placed; an area page has its own.
  const placed = path.includes('/area/') ? null : page.waitForResponse(/\/api\/v1\/hexes/)
  await page.goto(path)
  await placed
  await mapSettled(page)
  await page.evaluate(() => {
    document.querySelector('.map-shell').scrollIntoView({ block: 'start', behavior: 'instant' })
    document.querySelector('[data-island="map"]').__map.jumpTo({ center: [23.32, 42.69], zoom: 11 })
  })
  await mapSettled(page)
}

// Client points of hex cells naming one station, clear of the map's edges and
// of any overlay, skipping sensor ids in `skip`.
const hexPoints = (page, skip) => page.evaluate((skip) => {
  const map = document.querySelector('[data-island="map"]').__map
  if (!map?.getLayer?.('kanarche-hex-fill')) return []
  const box = map.getCanvas().getBoundingClientRect()
  const out = []
  for (const f of map.queryRenderedFeatures({ layers: ['kanarche-hex-fill'] })) {
    const id = f.properties?.sensorId
    if (f.geometry.type !== 'Polygon' || id == null || skip.includes(Number(id))) continue
    const ring = f.geometry.coordinates[0].slice(0, -1)
    const c = [0, 1].map((i) => ring.reduce((a, p) => a + p[i], 0) / ring.length)
    const p = map.project(c)
    const y = box.top + p.y
    if (p.x < 30 || p.x > box.width - 30 || y < 80 || p.y > box.height - 30) continue
    const x = box.left + p.x
    if (document.elementFromPoint(x, y) !== map.getCanvas()) continue
    if (out.some((o) => o.id === Number(id))) continue
    out.push({ x, y, id: Number(id) })
  }
  return out
}, skip)

// Points are re-read for every click: a fullscreen resize or a late tile can
// move the hex between the read and the click, and a stale point misses it.
async function tapHex(page, skip = []) {
  let id = null
  await expect(async () => {
    const pts = await hexPoints(page, skip)
    expect(pts.length).toBeGreaterThan(0)
    await page.mouse.click(pts[0].x, pts[0].y)
    await expect(page).toHaveURL(/#.*sensor=\d+/, { timeout: 2000 })
    id = pts[0].id
  }).toPass({ timeout: 20000 })
  return id
}


const box = async (locator) => {
  const b = await locator.boundingBox()
  expect(b).not.toBeNull()
  return b
}
const stored = (page) => page.evaluate((k) => localStorage.getItem(k), KEY)
const entry = (id, name = '') => JSON.stringify([{ id, name }])
const closeList = (page) => page.locator('.fav-dialog .alert-dialog__head button').click()
const visibleStars = (page) => page.locator('.panel-star:visible')

async function open(browser, opts, path = '/en/') {
  const context = await browser.newContext(opts)
  const page = await context.newPage()
  await prepareMap(page, path)
  const id = await tapHex(page)
  return { context, page, id }
}

test('below the map: the star toggles, stores the id with an empty name and keeps its state', async ({ browser }, testInfo) => {
  testInfo.setTimeout(60000)
  const { context, page, id } = await open(browser, { viewport: { width: 900, height: 700 } })
  const star = page.locator('.sensor-panel .panel-star')
  await expect(star).toHaveCount(1)
  await expect(star).toHaveAttribute('aria-pressed', 'false')
  await expect(star).toHaveAccessibleName('Add to favourites')
  await star.click()
  await expect(star).toHaveAttribute('aria-pressed', 'true')
  await expect(star).toHaveAccessibleName('Remove from favourites')
  expect(await stored(page)).toBe(entry(id))
  // The star opens the list on the name field; the focus comes back to the star.
  await expect(page.locator('.fav-list input')).toBeFocused()
  await closeList(page)
  await expect(star).toBeFocused()
  await star.click()
  await expect(page.locator('.fav-dialog')).toHaveCount(0)
  await expect(star).toHaveAttribute('aria-pressed', 'false')
  expect(await stored(page)).toBeNull()
  await context.close()
})

test('1440: exactly one star, in the dock, and it works there', async ({ browser }, testInfo) => {
  testInfo.setTimeout(60000)
  const { context, page, id } = await open(browser, WIDE)
  await expect(page.locator('.map-dock')).toBeVisible()
  await expect(visibleStars(page)).toHaveCount(1)
  await expect(page.locator('.map-dock .panel-star')).toBeVisible()
  await page.locator('.map-dock .panel-star').click()
  await expect(page.locator('.map-dock .panel-star')).toHaveAttribute('aria-pressed', 'true')
  await expect.poll(() => stored(page)).toBe(entry(id))
  await shot(page, 'favourite-desktop')
  await closeList(page)
  // Back under the map the same state shows on the one star there.
  await page.setViewportSize({ width: 900, height: 700 })
  await expect(page.locator('.map-dock')).toHaveCount(0)
  await expect(visibleStars(page)).toHaveCount(1)
  await expect(page.locator('.sensor-panel .panel-star')).toHaveAttribute('aria-pressed', 'true')
  await context.close()
})

test('phone fullscreen: the sheet shows one star and it works', async ({ browser }, testInfo) => {
  testInfo.setTimeout(60000)
  const context = await browser.newContext(PHONE)
  const page = await context.newPage()
  await prepareMap(page, '/en/area/sofia')
  await page.locator('.map__full').click()
  await expect.poll(() => page.evaluate(() => !!document.querySelector('.map:fullscreen, .map--faux-full'))).toBe(true)
  await expect(page.locator('.map__full')).toHaveAttribute('aria-pressed', 'true')
  await mapSettled(page)
  const id = await tapHex(page)
  await expect(page.locator('.map-sensor-sheet')).toBeVisible()
  await expect(visibleStars(page)).toHaveCount(1)
  await expect(page.locator('.map-sensor-sheet .panel-star')).toBeVisible()
  await page.locator('.map-sensor-sheet .panel-star').click()
  await expect(page.locator('.map-sensor-sheet .panel-star')).toHaveAttribute('aria-pressed', 'true')
  await expect.poll(() => stored(page)).toBe(entry(id))
  await shot(page, 'favourite-phone-sheet')
  await context.close()
})

test('a reload of the home map opens on the favourite; an explicit URL beats it', async ({ browser }, testInfo) => {
  testInfo.setTimeout(90000)
  const { context, page, id } = await open(browser, WIDE)
  await page.locator('.map-dock .panel-star').click()
  expect(await stored(page)).toBe(entry(id))

  await page.goto('/en/')
  await expect(page.locator('.map-dock .gauges')).toBeVisible({ timeout: 20000 })
  await expect(page).toHaveURL(new RegExp(`sensor=${id}\\b`))
  await expect(page.locator('.map-dock .panel-star')).toHaveAttribute('aria-pressed', 'true')

  const other = id === 101 ? 102 : 101
  await page.goto(`/en/#sensor=${other}`)
  await page.reload()
  await expect(page.locator('.map-dock .gauges')).toBeVisible({ timeout: 20000 })
  await expect(page).toHaveURL(new RegExp(`sensor=${other}\\b`))
  await context.close()
})

test('a favourite that is no longer in the data is ignored and the key stays', async ({ browser }, testInfo) => {
  testInfo.setTimeout(60000)
  const context = await browser.newContext(WIDE)
  const page = await context.newPage()
  await page.addInitScript((k) => localStorage.setItem(k, '999999999'), KEY)
  // The favourite is resolved before the first hex paint, so that response means it was ignored.
  const placed = page.waitForResponse(/\/api\/v1\/hexes/)
  await page.goto('/en/')
  await placed
  await mapSettled(page)
  await expect(page.locator('.sensor-panel')).toHaveCount(0)
  expect(page.url()).not.toContain('sensor=')
  expect(await stored(page)).toBe('999999999')
  await context.close()
})

test('touch: the star is at least 44px square', async ({ browser }, testInfo) => {
  testInfo.setTimeout(60000)
  const context = await browser.newContext(PHONE)
  const page = await context.newPage()
  await page.goto('/en/#sensor=101')
  const star = page.locator('.panel-star:visible')
  await expect(star).toBeVisible({ timeout: 20000 })
  const b = await box(star)
  expect(b.width).toBeGreaterThanOrEqual(44)
  expect(b.height).toBeGreaterThanOrEqual(44)
  await shot(page, 'favourite-phone')
  await context.close()
})

test('the embed has no star', async ({ browser }, testInfo) => {
  testInfo.setTimeout(60000)
  const context = await browser.newContext(WIDE)
  const page = await context.newPage()
  await page.goto('/embed#sensor=101')
  await mapSettled(page)
  await expect(page.locator('.panel-star')).toHaveCount(0)
  await context.close()
})

test('phone: two named favourites, and the list opens the second one', async ({ browser }, testInfo) => {
  testInfo.setTimeout(90000)
  const context = await browser.newContext(PHONE)
  const page = await context.newPage()
  await page.goto('/en/#sensor=101')
  const star = page.locator('.panel-star:visible')
  const field = page.getByRole('textbox', { name: 'Name', exact: true })
  await expect(page.locator('.map-fav')).toHaveCount(0)
  await star.click({ timeout: 20000 })
  await field.fill('Home <b>1</b>')
  await field.press('Enter')
  await expect(page.locator('.fav-list bdi')).toHaveText(['Home <b>1</b>'])
  await closeList(page)

  await page.goto('/en/#sensor=102')
  await expect(star).toHaveAttribute('aria-pressed', 'false', { timeout: 20000 })
  await star.click()
  await field.fill('School')
  await page.getByRole('button', { name: 'Save', exact: true }).click()
  await closeList(page)

  // Another page first: a goto that changes only the hash does not load the page again.
  await page.goto('/en/about')
  await page.goto('/en/')
  await expect(page).toHaveURL(/sensor=101\b/, { timeout: 20000 })
  await page.locator('.map-fav').click()
  await page.getByRole('link', { name: /School/ }).click()
  await expect(page.locator('.fav-dialog')).toHaveCount(0)
  await expect(page).toHaveURL(/sensor=102\b/)
  await expect(page.locator('#sensor-panel-title:visible, .sensor-panel').first()).toContainText('102')

  // The link to the sensor that is open already brings it back into view.
  await mapSettled(page)
  const inView = () => page.evaluate(() => {
    const c = document.querySelector('[data-island="map"]').__map.getCenter()
    return c.lat > 42 && c.lat < 43.5
  })
  expect(await inView()).toBe(true)
  await page.evaluate(() => document.querySelector('[data-island="map"]').__map.jumpTo({ center: [27.9, 43.9], zoom: 13 }))
  await page.locator('.map-fav').click()
  await page.getByRole('link', { name: /School/ }).click()
  await expect.poll(inView).toBe(true)
  await context.close()
})

const TEN = Array.from({ length: 10 }, (_, i) => ({ id: 101 + i, name: ['', 'Вкъщи', 'Училище „Св. Климент Охридски“', 'WWWWWWWWWWWWWWWWWWWWWWWWWWWWWW'][i % 4] }))
for (const [name, viewport] of Object.entries({
  390: { width: 390, height: 844 }, 320: { width: 320, height: 568 }, landscape: { width: 844, height: 390 }, short: { width: 390, height: 664 },
})) {
  test(`touch ${name}: ten favourites fit the screen, and so does the rail with its button`, async ({ browser }, testInfo) => {
    testInfo.setTimeout(60000)
    const context = await browser.newContext({ viewport, isMobile: true, hasTouch: true })
    const page = await context.newPage()
    await page.addInitScript(([k, v]) => localStorage.setItem(k, v), [KEY, JSON.stringify(TEN)])
    await page.goto('/')
    await mapSettled(page)
    const button = page.locator('.map-fav')
    await expect(button).toBeVisible()
    await page.evaluate(() => document.querySelector('.map-shell').scrollIntoView({ block: 'start', behavior: 'instant' }))
    await shot(page, `favourites-rail-${name}`)

    // No rail button lies under the bar, the attribution button or another rail button.
    const covered = await page.evaluate(() => {
      const rects = (s) => [...document.querySelectorAll(s)].map((el) => [el, el.getBoundingClientRect()]).filter(([, r]) => r.width)
      const rail = rects('.map-rail button')
      const others = [...rail, ...rects('.map .maplibregl-ctrl-attrib-button, .map__layers, .map .map-window')]
      const hit = (a, b) => a.left < b.right - 1 && b.left < a.right - 1 && a.top < b.bottom - 1 && b.top < a.bottom - 1
      const map = document.querySelector('.map').getBoundingClientRect()
      return rail.flatMap(([el, r]) => [
        ...others.filter(([o, q]) => o !== el && !o.contains(el) && hit(r, q)).map(([o]) => `${el.className} on ${o.className}`),
        ...(r.bottom > map.bottom ? [`${el.className} below the map`] : []),
      ])
    })
    expect(covered).toEqual([])

    await button.click()
    await expect(page.locator('.fav-list li')).toHaveCount(10)
    await shot(page, `favourites-ten-${name}`)
    const fit = await page.locator('.fav-dialog').evaluate((d) => {
      const r = d.getBoundingClientRect()
      return {
        inside: r.left >= 0 && r.top >= 0 && r.right <= innerWidth && r.bottom <= innerHeight,
        sideways: d.scrollWidth > d.clientWidth,
        small: [...d.querySelectorAll('button, .fav-list a')].filter((b) => b.getBoundingClientRect().height < 44 || b.getBoundingClientRect().width < 44).length,
      }
    })
    expect(fit).toEqual({ inside: true, sideways: false, small: 0 })
    await page.locator('.fav-list__rename').last().click()
    await expect(page.locator('.fav-list input')).toBeInViewport()
    await shot(page, `favourites-edit-${name}`)
    await context.close()
  })
}
