import { readFile } from 'node:fs/promises'
import { test, expect } from './fixtures.js'

async function save(page, button) {
  const [download] = await Promise.all([page.waitForEvent('download'), button.click()])
  return { name: download.suggestedFilename(), text: await readFile(await download.path(), 'utf8') }
}

test.describe('chart CSV download', () => {
  test('the area chart saves the readings it shows', async ({ page }) => {
    await page.goto('/area/sofia')
    const button = page.getByRole('button', { name: 'Изтегли CSV', exact: true })
    await expect(button).toBeVisible()
    const answer = await page.evaluate(async () => (await fetch('/api/v1/area/sofia/series?metric=P2&period=24h')).json())
    const { name, text } = await save(page, button)
    expect(name).toMatch(/^kanarche-area-sofia-\d{4}-\d\d-\d\d(-\d{4}-\d\d-\d\d)?\.csv$/)
    const rows = text.split('\r\n').slice(0, -1)
    expect(rows[0]).toBe('\uFEFFВреме (UTC),ФПЧ2.5 (µg/m³)')
    expect(rows).toHaveLength(answer.t.length + 1)
    expect(Number(rows[1].split(',')[1])).toBe(answer.v[0])
  })

  test('the sensor chart in the map panel saves that sensor', async ({ page }) => {
    await page.goto('/en/#sensor=101')
    const dock = page.locator('.map-dock')
    await expect(dock.locator('.uplot')).toBeVisible()
    await expect(dock.locator('.chart-csv')).toHaveCount(0)
    await dock.locator('.panel-more').click()
    const button = dock.getByRole('menuitem', { name: 'Download CSV', exact: true })
    await expect(button).toBeInViewport({ ratio: 1 })
    const { name, text } = await save(page, button)
    expect(name).toMatch(/^kanarche-sensor-\d+-/)
    expect(text).toMatch(/^\uFEFFTime \(UTC\),PM2\.5 \(µg\/m³\)\r\n\d{4}-\d\d-\d\dT[\d:]+Z,[\d.]+\r\n/)
  })

  test('on a phone the button is 44px high and the page does not scroll sideways', async ({ browser, baseURL }) => {
    const context = await browser.newContext({ baseURL, viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true })
    const page = await context.newPage()
    await page.goto('/area/sofia')
    const button = page.locator('.chart-csv')
    await expect(button).toBeVisible()
    expect((await button.boundingBox()).height).toBeGreaterThanOrEqual(44)
    expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBeLessThanOrEqual(0)
    await context.close()
  })
})
