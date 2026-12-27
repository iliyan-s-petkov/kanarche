import { test, expect, mapSettled } from './fixtures.js'

// A #sensor= that arrives on a page that has already loaded (a share link
// pasted into the open tab, Back/Forward between entries) must open the sensor
// the same way a fresh load of that URL does.
test('a #sensor= hash change on a loaded home page opens the sensor', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 })
  await page.goto('/')
  await mapSettled(page)
  await expect(page.locator('.map-dock')).toHaveCount(0)

  await page.goto('/#sensor=101')

  await expect(page.locator('.map-dock')).toBeVisible({ timeout: 15000 })
  await expect(page).toHaveURL(/#sensor=101$/)
})

test('a link to a sensor without data says so, on load and on a loaded page', async ({ page }) => {
  const hint = page.locator('.map-hint', { hasText: 'There is no data from sensor 999999999 right now.' })
  await page.goto('/en/#sensor=999999999')
  await mapSettled(page)
  await expect(hint).toBeVisible()

  await page.goto('/en/#sensor=101')
  await expect(page.locator('.sensor-panel, .map-dock').first()).toBeVisible({ timeout: 15000 })
  await expect(hint).toHaveCount(0)
  await page.goto('/en/#sensor=999999999')
  await expect(hint).toBeVisible()
})
