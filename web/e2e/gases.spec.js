import { test, expect, mapSettled } from './fixtures.js'

// The seeded EEA station (the first official sensor id): P1, O3 and CO, no PM2.5.
const STATION = 9000000000
const shot = (page, name) => process.env.E2E_SHOT_DIR && page.screenshot({ path: `${process.env.E2E_SHOT_DIR}/${name}.png` })
const checkedChart = (page) => page.locator('input[name="panel-metric"]:checked, input[name="dock-metric"]:checked').first()
const note = (page) => page.locator('.map-gas-note')
const chooser = (page) => page.locator('#metric-menu')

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
})
