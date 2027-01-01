import { test, expect } from './fixtures.js'

// The sofia fixture has citizen P1 and P2 plus one official station reporting
// P1, O3 and CO (e2e_test.go). So the PM10 panel marks both medians, P2, in the
// hero, has no official reading and names no station, and O3 and CO come from
// the station, named once in the heading of the gas panel.
const cases = [
  { path: '/en/area/sofia', name: 'ИАОС stations', p2: 'PM2.5', citizen: '15.5', row: 'ИАОС stations: 18.0 µg/m³', o3: '40.0', co: '2190.0' },
  { path: '/area/sofia', name: 'Станции на ИАОС', p2: 'ФПЧ2.5', citizen: '15,5', row: 'Станции на ИАОС: 18,0 µg/m³', o3: '40,0', co: '2190,0' },
]

for (const c of cases) {
  test(`official value and gas source: ${c.path}`, async ({ ctx }) => {
    const page = await ctx.newPage()
    await page.goto(c.path)

    // The PM10 figure is the citizen median (15.5). The official 18.0 is in the key, with the dashed needle.
    const pm = page.locator('.aq-pm')
    await expect(pm.locator('.aq-pm__val')).toContainText(c.citizen)
    await expect(pm.locator('.aq-key')).toBeVisible()
    await expect(pm.locator('.aq-key')).toContainText(c.row)
    await expect(pm.locator('.aq-scale .aq-needle')).toHaveCount(2)
    await expect(pm.locator('.aq-scale .aq-needle--dash')).toHaveCount(1)

    const gases = page.locator('.aq-gases')
    await expect(gases.locator('.aq-tag')).toContainText(c.name)
    await expect(gases.getByText(c.name)).toHaveCount(1)
    await expect(gases.locator('.aq-row__val', { hasText: c.o3 })).toHaveCount(1)
    await expect(gases.locator('.aq-row__val', { hasText: c.co })).toHaveCount(1)

    await expect(page.locator('.aq-hero .aq-now__lead')).toContainText(c.p2)
    await expect(page.locator('.aq-hero')).not.toContainText(c.name)
  })
}

test('official row does not overflow a phone', async ({ ctx }) => {
  const page = await ctx.newPage()
  await page.setViewportSize({ width: 390, height: 844 })
  await page.goto('/en/area/sofia')
  await expect(page.locator('.aq-key')).toBeVisible()
  const m = await page.evaluate(() => ({ scroll: document.documentElement.scrollWidth, inner: window.innerWidth }))
  expect(m.scroll).toBeLessThanOrEqual(m.inner)
})

// An area without a station names none in its panels.
test('area without an official station has no official line', async ({ ctx }) => {
  const page = await ctx.newPage()
  await page.goto('/en/area/oblast-1')
  await expect(page.locator('.aq-hero')).toBeVisible()
  await expect(page.locator('.aq-pm .aq-key, .aq-gases .aq-tag')).toHaveCount(0)
  await expect(page.locator('.area-summary')).not.toContainText('ИАОС stations')
})
