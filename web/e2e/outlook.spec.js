import { test, expect } from './fixtures.js'

// The forecast fixture (internal/e2e/e2e_test.go): PM10 in Sofia falls from 40 today to 20 tomorrow.
test('the area page shows the direction for tomorrow and folds the accuracy text', async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 720 })
  await page.goto('/area/sofia')
  const block = page.locator('.aq-outlook')
  await expect(block.locator('.aq-dir [aria-current="true"]')).toContainText('По-чист')
  await expect(block.locator('.aq-dir li')).toHaveCount(3)

  const credit = block.locator('.pollen-credit')
  await expect(credit).toBeHidden()
  await block.locator('summary').focus()
  await page.keyboard.press('Enter')
  await expect(credit).toBeVisible()
  expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBeLessThanOrEqual(0)
})
