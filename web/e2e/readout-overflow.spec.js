import { test, expect } from './fixtures.js'

// A wide figure ("1013,0 hPa") must wrap or shrink inside its panel: the page
// may not scroll sideways on a phone. Seeded in e2e_test.go.
for (const width of [320, 360, 390]) {
  for (const path of ['/area/mladost', '/en/area/mladost', '/en/area/sofia']) {
    test(`readouts do not overflow the page: ${path} @${width}`, async ({ ctx }) => {
      const page = await ctx.newPage()
      await page.setViewportSize({ width, height: 844 })
      await page.goto(path)
      await page.waitForTimeout(800)
      const m = await page.evaluate(() => ({
        scroll: document.documentElement.scrollWidth,
        inner: window.innerWidth,
        hasWide: /1013/.test(document.querySelector('.aq-weather')?.textContent ?? ''),
      }))
      expect(m.hasWide, 'fixture pressure figure rendered').toBe(true)
      expect(m.scroll, 'document scrollWidth').toBeLessThanOrEqual(m.inner)
      await page.close()
    })
  }
}

// Desktop: every figure lies inside its panel, and no two parts of a gas row overlap.
const geometry = () => {
  const inside = (r, b, tol = 0.5) => r.left >= b.left - tol && r.right <= b.right + tol && r.top >= b.top - tol && r.bottom <= b.bottom + tol
  const out = { figures: [], seen: '', overlaps: [] }
  for (const panel of document.querySelectorAll('.aq-side > *')) {
    for (const v of panel.querySelectorAll('.aq-pm__val, .aq-row__val, dd')) {
      out.seen += v.textContent.trim() + '|'
      out.figures.push({ text: v.textContent.trim(), ok: inside(v.getBoundingClientRect(), panel.getBoundingClientRect()) && v.scrollWidth <= v.clientWidth + 1 })
    }
  }
  for (const row of document.querySelectorAll('.aq-row')) {
    const parts = [...row.children].map((c) => c.getBoundingClientRect())
    parts.forEach((a, i) => parts.slice(i + 1).forEach((b) => {
      if (Math.min(a.right, b.right) - Math.max(a.left, b.left) > 0.5 && Math.min(a.bottom, b.bottom) - Math.max(a.top, b.top) > 0.5) out.overlaps.push(row.textContent.trim())
    }))
  }
  return out
}
for (const width of [1280, 1440, 2000]) {
  for (const path of ['/area/mladost', '/en/area/sofia']) {
    test(`figures fit their panels: ${path} @${width}`, async ({ ctx }) => {
      const page = await ctx.newPage()
      await page.setViewportSize({ width, height: 900 })
      await page.goto(path)
      await page.waitForTimeout(800)
      const g = await page.evaluate(geometry)
      expect(g.seen, 'pressure figure rendered').toContain('1013')
      expect(g.seen, 'CO figure rendered').toContain('2190')
      for (const f of g.figures) expect(f.ok, `${f.text} inside its panel`).toBe(true)
      expect(g.overlaps, 'parts of a gas row overlap').toEqual([])
      await page.close()
    })
  }
}
