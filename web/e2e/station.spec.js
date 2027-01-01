import { test, expect } from './fixtures.js'

// The fixture's one official station, BG0050A, reports P1, O3 and CO.
const STATION = '/en/station/sofia-hipodruma'

test('the area table links to the station page', async ({ ctx }) => {
  const page = await ctx.newPage()
  await page.goto('/en/area/sofia')
  const link = page.locator(`a[href="${STATION}"]`)
  await expect(link).toHaveCount(1)
  await link.click()
  await expect(page.locator('h1')).toHaveText('Hipodruma monitoring station, Sofia')
  await page.close()
})

test('the hub is linked from the footer and links to the station', async ({ ctx }) => {
  const page = await ctx.newPage()
  await page.goto('/en/')
  await page.locator('footer a[href="/en/stations"]').click()
  await page.locator(`main a[href="${STATION}"]`).click()
  await expect(page).toHaveURL(new RegExp(`${STATION}$`))
  await page.close()
})

test('the map button opens the station on the map', async ({ ctx }) => {
  const page = await ctx.newPage()
  await page.goto(STATION)
  await page.getByRole('link', { name: 'See the station on the map' }).click()
  await expect(page).toHaveURL(/\/en\/#sensor=\d+$/)
  // The fixture stores its own station name. The heading may be hidden by the compact card.
  await expect(page.locator('#sensor-panel-title')).toHaveText('София Дружба', { timeout: 20000 })
  if (process.env.E2E_SHOT_DIR) await page.screenshot({ path: `${process.env.E2E_SHOT_DIR}/station-map.png` })
  await page.close()
})

for (const width of [320, 390, 1440]) {
  test(`the chart menu fits and switches the metric at ${width}`, async ({ ctx }) => {
    const page = await ctx.newPage()
    await page.setViewportSize({ width, height: 844 })
    await page.goto(STATION)
    const menu = page.locator('.station-page .chart-controls').getByRole('button').first()
    await expect(menu).toContainText('PM10')
    await menu.click()
    const ozone = page.locator('.station-page .chart-controls').getByText('Ozone', { exact: true })
    await expect(ozone).toBeVisible()
    const m = await page.evaluate(() => {
      const right = [...document.querySelectorAll('.station-page .chart-controls *')].map((e) => e.getBoundingClientRect().right)
      return { right: Math.max(...right), scroll: document.documentElement.scrollWidth }
    })
    expect(m.right).toBeLessThanOrEqual(width)
    expect(m.scroll).toBeLessThanOrEqual(width)
    if (process.env.E2E_SHOT_DIR) await page.screenshot({ path: `${process.env.E2E_SHOT_DIR}/station-menu-${width}.png` })
    const series = page.waitForResponse((r) => /\/sensor\/\d+\/series\?metric=O3/.test(r.url()))
    await ozone.click()
    expect((await series).ok()).toBe(true)
    await expect(menu).toContainText('Ozone')
    await page.close()
  })
}

// Carbon monoxide has the longest name and a six-character value.
test('a long gas name does not run into its value on a small phone', async ({ ctx }) => {
  const page = await ctx.newPage()
  await page.setViewportSize({ width: 320, height: 844 })
  await page.goto(STATION)
  const names = page.locator('.aq-row__name')
  await expect(names.filter({ hasText: 'Carbon monoxide' })).toBeVisible()
  const cut = await names.evaluateAll((els) => els.filter((e) => e.scrollWidth > e.clientWidth).map((e) => e.textContent))
  expect(cut).toEqual([])
  if (process.env.E2E_SHOT_DIR) await page.locator('.station-page').screenshot({ path: `${process.env.E2E_SHOT_DIR}/station-320.png` })
  await page.close()
})
