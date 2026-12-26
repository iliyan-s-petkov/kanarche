import { test, expect, mapSettled } from './fixtures.js'

// Sensors 101 to 104 around Sofia come from internal/e2e/e2e_test.go. 102 to 104 have one reading
// each, so their series are filled in here: the same times as 101, another level.
const WIDE = { width: 1440, height: 900 }
const OPEN = '/en/#sensor=101'
const FOUR = '/en/#sensor=101&compare=102,103,104'
const shot = (page, name) => process.env.E2E_SHOT_DIR && page.screenshot({ path: `${process.env.E2E_SHOT_DIR}/${name}.png` })

async function fillSeries(page) {
  await page.route(/\/api\/v1\/sensor\/\d+\/series/, async (route) => {
    const id = Number(route.request().url().match(/sensor\/(\d+)/)[1])
    const res = await route.fetch()
    if (!res.ok()) return route.fulfill({ response: res })
    const body = await res.json()
    const now = Math.floor(Date.now() / 1000 / 300) * 300
    const t = Array.from({ length: 280 }, (_, i) => new Date((now - (279 - i) * 300) * 1000).toISOString())
    // Sines with their own phase per sensor, so the lines cross the way real ones do.
    const v = t.map((_, i) => Number((8 + (id - 100) * 2 + 4 * Math.sin(i / 25 + id) + Math.sin(i / 4)).toFixed(1)))
    await route.fulfill({ response: res, json: { ...body, t, v } })
  })
}

async function open(page, path, card) {
  await fillSeries(page)
  await page.goto(path)
  await mapSettled(page)
  await expect(page.locator(`${card} .uplot`)).toBeVisible({ timeout: 15000 })
}

const chips = (root) => root.locator('.compare-chip')
const ids = (root) => chips(root).evaluateAll((els) => els.map((el) => el.querySelector('.compare-chip__name').textContent.trim().match(/\d+$/)[0]))
const colours = (root) => root.locator('.compare-chip__line line').evaluateAll((els) => els.map((el) => el.getAttribute('stroke')))

// The colours of `wanted` that the chart's canvas holds: what is drawn, not what the page says is drawn.
const drawn = (root, wanted) => root.locator('.uplot canvas').evaluate((canvas, wanted) => {
  const { data } = canvas.getContext('2d').getImageData(0, 0, canvas.width, canvas.height)
  const seen = new Set()
  for (let i = 0; i < data.length; i += 4) if (data[i + 3] === 255) seen.add(`${data[i]},${data[i + 1]},${data[i + 2]}`)
  const probe = document.createElement('canvas').getContext('2d')
  return wanted.filter((c) => {
    probe.fillStyle = c
    probe.fillRect(0, 0, 1, 1)
    return seen.has([...probe.getImageData(0, 0, 1, 1).data].slice(0, 3).join())
  })
}, wanted)

async function expectLines(root, wantedIds) {
  await expect.poll(() => ids(root)).toEqual(wantedIds)
  const wanted = await colours(root)
  expect(new Set(wanted).size).toBe(wantedIds.length)
  await expect.poll(() => drawn(root, wanted)).toEqual(wanted)
  return wanted
}

const overflow = (page) => page.evaluate(() => document.documentElement.scrollWidth - innerWidth)

test.describe('compare sensors, desktop', () => {
  test('start, add from the list and the map, change the metric, remove, end', async ({ ctx }) => {
    const page = await ctx.newPage()
    await page.setViewportSize(WIDE)
    await open(page, OPEN, '.map-dock')
    const dock = page.locator('.map-dock')
    await expect(chips(dock)).toHaveCount(0)

    await dock.getByRole('button', { name: 'Compare', exact: true }).click()
    await expect(chips(dock)).toHaveCount(1)
    await expect(dock.getByText('Choose up to 3 sensors from the map or from the list.')).toBeVisible()
    await shot(page, 'desktop-start')

    await dock.getByRole('button', { name: 'Add a sensor' }).click()
    await expect(dock.locator('.compare-row').first()).toBeInViewport({ ratio: 1 })
    await shot(page, 'desktop-list')
    await dock.locator('.compare-row').filter({ hasText: '102' }).click()
    await expectLines(dock, ['101', '102'])
    await expect(page).toHaveURL(/compare=102/)

    // A click on another sensor's place on the map adds it, and the panel keeps its sensor.
    const at = await page.evaluate(async () => {
      const map = document.querySelector('[data-island="map"]').__map
      map.jumpTo({ center: [23.31, 42.71], zoom: 14 })
      await map.once('idle')
      const p = map.project([23.31, 42.71])
      const r = map.getCanvas().getBoundingClientRect()
      return { x: r.left + p.x, y: r.top + p.y }
    })
    await expect(async () => {
      await page.mouse.click(at.x, at.y)
      await expect(chips(dock)).toHaveCount(3, { timeout: 1000 })
    }).toPass({ timeout: 15000 })
    const three = await expectLines(dock, ['101', '102', '103'])
    await expect(page).toHaveURL(/sensor=101/)

    await dock.getByRole('button', { name: /^Metric/ }).click()
    await dock.getByRole('radio', { name: /PM10/ }).click()
    // 103 has no PM10 reading: it keeps its chip, which says so.
    await expect(chips(dock).nth(2)).toContainText('No data for this period')
    await expect.poll(() => drawn(dock, three)).toEqual(three.slice(0, 2))

    await dock.getByRole('button', { name: 'Remove sensor 102' }).click()
    await expect.poll(() => ids(dock)).toEqual(['101', '103'])
    expect(await colours(dock)).toEqual([three[0], three[2]])

    await dock.getByRole('button', { name: 'End comparison' }).click()
    await expect(chips(dock)).toHaveCount(0)
    await expect(page).not.toHaveURL(/compare=/)
    await expect(dock.getByRole('button', { name: 'Compare', exact: true })).toBeFocused()
    await page.close()
  })

  // 1024 px is the narrowest dock, and Bulgarian the longer copy: a second row takes the chart's height.
  test('the controls keep to one row at 1024 px in Bulgarian', async ({ ctx }) => {
    const page = await ctx.newPage()
    await page.setViewportSize({ width: 1024, height: 768 })
    await open(page, '/#sensor=101', '.map-dock')
    const tools = page.locator('.map-dock .panel-chart__tools')
    const rows = () => tools.locator('.btn:visible, select:visible').evaluateAll((els) =>
      new Set(els.map((el) => { const r = el.getBoundingClientRect(); return Math.round((r.top + r.bottom) / 20) })).size)
    await shot(page, 'desktop-1024-off')
    expect(await rows()).toBe(1)
    await tools.getByRole('button', { name: 'Сравни', exact: true }).click()
    await expect(tools.getByRole('button', { name: 'Добави сензор' })).toBeVisible()
    await shot(page, 'desktop-1024-start')
    expect(await rows()).toBe(1)
    await page.close()
  })

  for (const theme of ['light', 'dark']) {
    test(`a link with four sensors draws the same four lines in a new page, ${theme}`, async ({ ctx }) => {
      const seen = []
      for (let i = 0; i < 2; i++) {
        const page = await ctx.newPage()
        await page.setViewportSize(WIDE)
        await page.emulateMedia({ colorScheme: theme })
        await open(page, FOUR, '.map-dock')
        const dock = page.locator('.map-dock')
        seen.push(await expectLines(dock, ['101', '102', '103', '104']))
        await expect(dock.getByRole('button', { name: 'Add a sensor' })).toHaveCount(0)
        if (i === 0) await shot(page, `desktop-four-${theme}`)
        await page.close()
      }
      expect(seen[1]).toEqual(seen[0])
    })
  }
})

test.describe('compare sensors, phone', () => {
  for (const width of [390, 360]) {
    test(`starts from the menu and never scrolls sideways at ${width} px`, async ({ browser, baseURL }) => {
      const context = await browser.newContext({ baseURL, viewport: { width, height: 844 }, isMobile: true, hasTouch: true, deviceScaleFactor: 2 })
      const page = await context.newPage()
      await open(page, OPEN, '.sensor-panel')
      const panel = page.locator('.sensor-panel')
      await panel.getByRole('button', { name: 'More actions' }).tap()
      await page.getByRole('menuitem', { name: 'Compare', exact: true }).tap()
      await expect(chips(panel)).toHaveCount(1)

      await panel.getByRole('button', { name: 'Add a sensor' }).tap()
      const list = panel.locator('.colmenu__panel:visible')
      await expect(list).toBeVisible()
      const box = await list.boundingBox()
      expect(box.x).toBeGreaterThanOrEqual(0)
      expect(box.x + box.width).toBeLessThanOrEqual(width)
      expect(await overflow(page)).toBeLessThanOrEqual(0)
      await shot(page, `phone-${width}-list`)
      await panel.locator('.compare-row').filter({ hasText: '102' }).tap()
      await expectLines(panel, ['101', '102'])

      // 104 is stuck, so the list leaves it out: the fourth line comes from a shared link.
      await page.goto('/robots.txt')
      await open(page, FOUR, '.sensor-panel')
      await expectLines(panel, ['101', '102', '103', '104'])
      await panel.evaluate((el) => el.scrollIntoView({ block: 'start', behavior: 'instant' }))
      for (const chip of await chips(panel).all()) await expect(chip).toBeInViewport({ ratio: 1 })
      expect(await overflow(page)).toBeLessThanOrEqual(0)
      await shot(page, `phone-${width}-four`)
      await context.close()
    })
  }
})

test('the embedded map offers no comparison', async ({ ctx }) => {
  const page = await ctx.newPage()
  await page.setViewportSize(WIDE)
  await fillSeries(page)
  await page.goto('/embed#sensor=101')
  await mapSettled(page)
  await expect(page.locator('.compare-start, .compare')).toHaveCount(0)
  await expect(page.getByRole('button', { name: /^(Compare|Сравни)$/ })).toHaveCount(0)
  await page.close()
})
