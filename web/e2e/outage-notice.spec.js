import { test, expect, mapSettled } from './fixtures.js'

const SINCE = '2026-12-25T02:05:49Z'
const NOTICE = {
  '/': /sensor\.community не изпраща данни от .*\d{2}:\d{2} ч\. Показваме само официалните станции/,
  '/en/': /sensor\.community network has sent no data since .*\d{2}:\d{2}\. We show only the official stations/,
}

// Rewrites the live grid the way the server does while the community network is silent.
async function outage(page, isDown) {
  await page.route('**/api/v1/hexes*', async (route) => {
    const res = await route.fetch()
    const body = await res.json()
    if (isDown()) body.community_down_since = SINCE
    await route.fulfill({ response: res, json: body })
  })
}

for (const [name, viewport] of Object.entries({ desktop: { width: 1280, height: 800 }, phone: { width: 360, height: 740 } })) {
  for (const path of ['/', '/en/']) {
    test(`the map names a silent network, then clears it: ${name} ${path}`, async ({ page }) => {
      let down = true
      await page.setViewportSize(viewport)
      await outage(page, () => down)
      await page.goto(path)
      await mapSettled(page)

      const hint = page.locator('.map-hint')
      await expect(hint).toBeVisible()
      await expect(hint).toHaveText(NOTICE[path])
      if (process.env.OUTAGE_SHOTS) await page.screenshot({ path: `${process.env.OUTAGE_SHOTS}/${name}${path === '/' ? '-bg' : '-en'}.png` })
      const box = await hint.boundingBox()
      expect(box.x).toBeGreaterThanOrEqual(0)
      expect(box.x + box.width).toBeLessThanOrEqual(viewport.width)

      // Above every pill of the bottom bar, not under them.
      for (const pill of await page.locator('.map-bar > :not(.map-hint):visible').all()) {
        const p = await pill.boundingBox()
        expect(box.y + box.height).toBeLessThanOrEqual(p.y + 1)
      }

      const network = page.locator('label:has([data-layer-key="view:communitySensors"])')
      const silent = path === '/' ? 'няма данни в момента' : 'no data right now'
      const layers = page.locator('.map__layers button[aria-expanded]').first()
      await layers.click()
      await expect(network).toContainText(silent)
      if (process.env.OUTAGE_SHOTS) await page.screenshot({ path: `${process.env.OUTAGE_SHOTS}/menu-${name}${path === '/' ? '-bg' : '-en'}.png` })
      await layers.click()

      down = false
      if (name === 'phone') await page.locator('.map-window__btn').click()
      await page.locator('.data-refresh__btn--icon').click()
      await page.locator('.data-refresh__panel button').first().click()
      await expect(hint).toBeHidden()
      await expect(network).not.toContainText(silent)
    })
  }
}

test('a map with both networks reporting shows no notice', async ({ page }) => {
  await page.goto('/')
  await mapSettled(page)
  await expect(page.locator('.map-hint')).toBeHidden()
})
