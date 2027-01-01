import { test, expect, mapSettled } from './fixtures.js'

// The seeded EEA station (the first official sensor id): P1, O3 and CO, no PM2.5.
const STATION = 9000000000
const shot = (page, name) => process.env.E2E_SHOT_DIR && page.screenshot({ path: `${process.env.E2E_SHOT_DIR}/${name}.png` })
const checkedChart = (page) => page.locator('input[name="panel-metric"]:checked, input[name="dock-metric"]:checked').first()
const note = (page) => page.locator('.map-gas-note')
const chooser = (page) => page.locator('#metric-menu')

const STATIONS = '**/api/v1/stations'
// Real positions, so the crowded cities crowd as they do on the site. The first is the seeded station.
const PLACES = [
  [42.68, 23.31, 31], [42.69, 23.34, 12.4], [42.67, 23.27, 58], [42.73, 23.31, 27], [42.66, 23.4, 9.1],
  [42.5, 27.47, 18], [42.52, 27.45, 64], [42.46, 27.41, 22], [43.41, 24.62, 14], [43.42, 24.6, 101],
  [42.14, 24.75, 38], [42.13, 24.73, 26], [43.21, 27.9, 17], [43.22, 27.93, 21], [43.85, 25.95, 44], [42.43, 25.62, 16],
  [42.6, 23.03, 160], [41.64, 25.38, 6], [44, 22.86, 11], [43.13, 25.6, 23],
]
const mockStations = (metric, scale = 1) => ({ stations: PLACES.map(([lat, lon, v], i) => ({
  code: `T${i}`, name: `T${i}`, lat, lon, values: { [metric]: { value: v * scale, time: '2026-12-28T10:00:00Z', sensor_id: STATION + i } },
})) })

// What the map draws: the grid's visibility, the diamonds and the values beside them.
const drawn = (page) => page.evaluate(() => {
  const map = document.querySelector('[data-island="map"]').__map
  const ids = (layer) => (map.getLayer(layer) ? [...new Set(map.queryRenderedFeatures({ layers: [layer] }).map((f) => f.properties.id))] : [])
  return {
    grid: ['kanarche-hex-fill', 'kanarche-hex-labels'].map((id) => map.getLayoutProperty(id, 'visibility') !== 'none'),
    diamonds: ids('kanarche-gas').length,
    values: ids('kanarche-gas-labels').length,
  }
})
const GRID = { grid: [true, true], diamonds: 0, values: 0 }
const pick = async (page, name) => {
  await chooser(page).click()
  await page.getByRole('radio', { name, exact: true }).check()
}

// Buttons and links of the map that the note's box overlaps.
const covered = (page) => page.evaluate(() => {
  const n = document.querySelector('.map-gas-note')
  const a = n.getBoundingClientRect()
  return [...n.closest('[data-island="map"]').parentElement.querySelectorAll('button, a, input, summary')]
    .filter((el) => !n.contains(el) && el.checkVisibility())
    .filter((el) => {
      const b = el.getBoundingClientRect()
      return b.width > 0 && a.left < b.right && b.left < a.right && a.top < b.bottom && b.top < a.bottom
    })
    .map((el) => el.className || el.tagName)
})

test.describe.serial('gases', () => {
  let page

  test.beforeAll(async ({ ctx }) => {
    page = await ctx.newPage()
  })

  test.afterAll(async () => { await page.close() })

  // A hash-only change keeps the document, so leave the site between visits.
  const visit = async (path) => {
    await page.goto('about:blank')
    await page.goto(path)
    await mapSettled(page)
  }

  test('the sensor panel opens on the metric the map shows', async () => {
    await page.setViewportSize({ width: 1280, height: 800 })
    await visit(`/en/area/sofia#sensor=${STATION}&metric=O3`)
    await expect(checkedChart(page)).toHaveValue('O3')
    // The station has no PM2.5: the next in menu order is PM10, not the first by name.
    await visit(`/en/area/sofia#sensor=${STATION}`)
    await expect(checkedChart(page)).toHaveValue('P1')
  })

  test('the metric menu is grouped and the arrow keys cross the groups', async () => {
    await visit('/en/')
    await chooser(page).click()
    const panel = page.locator('#metric-menu-panel')
    await expect(panel.getByRole('group', { name: 'Particulate matter' })).toBeVisible()
    await expect(panel.getByRole('group', { name: 'Gases (official stations)' }).getByRole('radio', { name: 'Ozone' })).toBeVisible()
    await expect(panel.getByRole('group', { name: 'Other' }).getByRole('radio', { name: 'Pressure' })).toBeVisible()
    await panel.getByRole('radio', { name: 'PM10' }).focus()
    await page.keyboard.press('ArrowDown')
    // An arrow key selects the next radio, which picks the metric and closes the menu.
    await expect(panel).toBeHidden()
    await expect(chooser(page)).not.toHaveText(/PM/)
  })

  test('the note shows only for a metric no citizen sensor measures, and stays closed', async () => {
    await visit('/en/')
    await expect(note(page)).toBeHidden()
    await chooser(page).click()
    await page.getByRole('radio', { name: 'Ozone' }).check()
    await expect(note(page)).toBeVisible()
    await expect(note(page).getByRole('status')).toContainText('Citizen sensors do not measure gases')
    const close = note(page).getByRole('button', { name: 'Close' })
    const box = await close.boundingBox()
    expect(Math.min(box.width, box.height)).toBeGreaterThanOrEqual(44)
    await close.click()
    await expect(note(page)).toBeHidden()
    await visit('/en/#metric=O3')
    await expect(chooser(page)).toContainText('Ozone')
    await expect(note(page)).toBeHidden()
  })

  for (const width of [390, 1280]) {
    for (const lang of ['bg', 'en']) {
      for (const scheme of ['light', 'dark']) {
        test(`${width} ${lang} ${scheme}: the note covers no control`, async () => {
          const prefix = lang === 'en' ? '/en' : ''
          await page.setViewportSize({ width, height: width === 390 ? 844 : 800 })
          await page.emulateMedia({ colorScheme: scheme })
          await visit(`${prefix}/#metric=O3`)
          await expect(note(page)).toBeVisible()
          await shot(page, `map-${width}-${lang}-${scheme}`)
          expect(await covered(page)).toEqual([])
          await chooser(page).click()
          await shot(page, `menu-${width}-${lang}-${scheme}`)
          await page.keyboard.press('Escape')
          await page.locator('.map__layers button').first().click()
          await shot(page, `layers-${width}-${lang}-${scheme}`)
          await visit(`${prefix}/#sensor=${STATION}&metric=O3`)
          await expect(checkedChart(page)).toHaveValue('O3')
          await checkedChart(page).evaluate((el) => el.closest('.sensor-panel')?.scrollIntoView({ block: 'start' }))
          await shot(page, `sensor-${width}-${lang}-${scheme}`)
        })
      }
    }
  }

  test('a gas draws the stations in place of the hexagons and PM brings the hexagons back', async () => {
    await visit('/en/#metric=O3')
    await expect.poll(() => drawn(page)).toEqual({ grid: [false, false], diamonds: 1, values: 1 })
    await expect(page.locator('p.legend__tier')).toBeHidden()
    await pick(page, 'PM10')
    await expect.poll(() => drawn(page)).toEqual(GRID)
    await expect(page.locator('p.legend__tier')).toBeVisible()
    await pick(page, 'Ozone')
    await expect.poll(() => drawn(page)).toEqual({ grid: [false, false], diamonds: 1, values: 1 })
    // The official source off empties the gas map. It does not bring back a grid of the same stations.
    await page.locator('.map__layers button').first().click()
    await page.getByRole('checkbox', { name: 'Official stations' }).uncheck()
    await expect.poll(() => drawn(page)).toEqual({ grid: [false, false], diamonds: 0, values: 0 })
    await page.getByRole('checkbox', { name: 'Official stations' }).check()
    await expect.poll(async () => (await drawn(page)).diamonds).toBe(1)
  })

  test('a replay shows the hexagons and its exit the stations', async () => {
    // The fixture has no hourly history for O3, and a replay without history does not open.
    await page.route(/\/api\/v1\/timelapse\?/, async (route) => {
      await route.fulfill({ response: await route.fetch({ url: route.request().url().replace('metric=O3', 'metric=P2') }) })
    })
    await visit('/en/#metric=O3')
    await expect.poll(async () => (await drawn(page)).diamonds).toBe(1)
    await page.locator('.map-play__btn[aria-pressed]').click()
    await expect(page.locator('.map-play--open')).toHaveCount(1)
    await expect.poll(() => drawn(page)).toEqual(GRID)
    await page.locator('.map-play__exit').click()
    await expect.poll(() => drawn(page)).toEqual({ grid: [false, false], diamonds: 1, values: 1 })
  })

  test('a click on a diamond and the nearby list open the station on the gas', async () => {
    await visit('/en/#metric=O3')
    await expect.poll(async () => (await drawn(page)).diamonds).toBe(1)
    await page.evaluate(() => window.scrollTo({ top: 0, behavior: 'instant' }))
    const at = await page.evaluate(() => {
      const map = document.querySelector('[data-island="map"]').__map
      const { x, y } = map.project(map.querySourceFeatures('kanarche-gas')[0].geometry.coordinates)
      const box = map.getCanvas().getBoundingClientRect()
      return { x: box.left + x, y: box.top + y }
    })
    await page.mouse.move(at.x, at.y)
    await expect(page.locator('.hex-tip')).toContainText('Ozone')
    await page.mouse.click(at.x, at.y)
    await expect(page).toHaveURL(new RegExp(`sensor=${STATION}`))
    await expect(checkedChart(page)).toHaveValue('O3')

    // Without a pointer: the list under the map names the same station.
    await visit('/en/#metric=O3')
    // A jump before the first paint is overridden by the opening camera.
    await expect.poll(async () => (await drawn(page)).diamonds).toBe(1)
    await page.evaluate(() => document.querySelector('[data-island="map"]').__map.jumpTo({ center: [23.32, 42.7], zoom: 13 }))
    await page.locator('details.nearby summary').press('Enter')
    const item = page.locator('button.nearby__item').first()
    await expect(item).toBeVisible()
    await item.press('Enter')
    await expect(page).toHaveURL(new RegExp(`sensor=${STATION}`))
    await expect(checkedChart(page)).toHaveValue('O3')
  })

  test('a failed request keeps the hexagons and a refresh brings the stations', async () => {
    let up = false
    await page.route(STATIONS, (route) => (up ? route.fulfill({ json: mockStations('O3') }) : route.fulfill({ status: 503, json: { error: 'unavailable' } })))
    const answered = page.waitForResponse(STATIONS)
    await visit('/en/#metric=O3')
    await answered
    await expect.poll(() => drawn(page)).toEqual(GRID)
    const refresh = async () => {
      await page.locator('.data-refresh__btn--icon').first().click()
      await page.locator('.data-refresh__now').first().click()
    }
    up = true
    await refresh()
    await expect.poll(async () => (await drawn(page)).grid).toEqual([false, false])
    up = false
    await refresh()
    await expect.poll(() => drawn(page)).toEqual(GRID)
    await page.unroute(STATIONS)
  })

  // Every station keeps its diamond where they crowd, and the values thin out.
  test('crowded stations at country zoom', async () => {
    for (const [metric, scale] of [['NO2', 1], ['CO', 0.02]]) {
      await page.unroute(STATIONS)
      await page.route(STATIONS, (route) => route.fulfill({ json: mockStations(metric, scale) }))
      for (const [width, height] of [[390, 844], [1280, 800]]) {
        await page.setViewportSize({ width, height })
        for (const prefix of ['', '/en']) {
          for (const scheme of ['light', 'dark']) {
            await page.emulateMedia({ colorScheme: scheme })
            await visit(`${prefix}/#metric=${metric}`)
            await page.evaluate((zoom) => {
              window.scrollTo({ top: 0, behavior: 'instant' })
              document.querySelector('[data-island="map"]').__map.jumpTo({ center: [25.3, 42.7], zoom })
            }, width < 600 ? 5.6 : 7)
            await mapSettled(page)
            if (width > 600) await expect.poll(async () => (await drawn(page)).diamonds).toBe(PLACES.length)
            else await expect.poll(async () => (await drawn(page)).diamonds).toBeGreaterThan(15)
            expect((await drawn(page)).values).toBeGreaterThan(10)
            await page.waitForTimeout(400) // the label fade
            await shot(page, `diamonds-${metric}-${width}-${prefix ? 'en' : 'bg'}-${scheme}`)
          }
        }
      }
    }
    await page.unroute(STATIONS)
    await page.emulateMedia({ colorScheme: null })
  })
})
