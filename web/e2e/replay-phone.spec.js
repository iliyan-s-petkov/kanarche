import { test, expect } from './fixtures.js'

// On a phone the slider shares one row with the folded key, the clock and the buttons.
// A frame with few readings adds a note, and the UV key has the longest name.
const boxes = (page) => page.evaluate(() => Object.fromEntries(
  ['.scale--onmap', '.scale--onmap > .scale__toggle .scale__toggle-label', '.map-play', '.map-play__btn', '.map-play__scrub', '.map-play__clock', '.map-play__note', '.map-play__speed', '.map-play__exit']
    .map((s) => { const r = document.querySelector(s).getBoundingClientRect(); return [s, { x: r.x, y: r.y, right: r.right, bottom: r.bottom, width: r.width }] })))

for (const path of ['/', '/en/']) {
  for (const uv of [false, true]) {
    test(`${path} ${uv ? 'UV key' : 'metric key'}: the slider keeps its width beside the note`, async ({ browser }) => {
      const context = await browser.newContext({ viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true })
      const page = await context.newPage()
      // Every hour but the first has no readings, so each later frame shows the note.
      await page.route('**/api/v1/hexes/timelapse*', async (route) => {
        const body = await (await route.fetch()).json()
        const full = body.frames.map((f) => f.v).find((v) => v.some((x) => x !== null)) ?? body.frames[0].v
        body.frames.forEach((f, i) => { f.v = full.map((v) => (i ? null : v ?? 10)) })
        await route.fulfill({ json: body })
      })
      await page.route('**/api/v1/uv', (route) => route.fulfill({ json: { date: '2026-12-25', forecast: true, areas: [{ slug: 'sofia-oblast', value: 6, level: 2 }], attribution: {} } }))
      await page.goto(path)
      if (uv) {
        await page.locator('.map__layers .colmenu__btn').click()
        await page.locator('[data-layer-key="view:uv"]').check()
        await page.keyboard.press('Escape')
      }
      await page.locator('.map-play__btn[aria-pressed]').click()
      await expect(page.locator('.map-play--open')).toHaveCount(1)
      await expect(page.locator('.map-play__note')).not.toBeEmpty()
      const b = await boxes(page)
      if (process.env.E2E_SHOT_DIR) await page.screenshot({ path: `${process.env.E2E_SHOT_DIR}/replay-${path === '/' ? 'bg' : 'en'}-${uv ? 'uv' : 'pm'}.png` })
      expect(b['.map-play__scrub'].width).toBeGreaterThanOrEqual(48)
      expect(b['.map-play__btn'].width).toBeGreaterThanOrEqual(44)
      expect(b['.map-play__exit'].width).toBeGreaterThanOrEqual(44)
      expect(b['.scale--onmap > .scale__toggle .scale__toggle-label'].right).toBeLessThanOrEqual(b['.scale--onmap'].right)
      expect(b['.map-play__exit'].right).toBeLessThanOrEqual(b['.map-play'].right)
      await expect(page.locator('.map-play__note')).toBeInViewport({ ratio: 1 })
      await context.close()
    })
  }
}
