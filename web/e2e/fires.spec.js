import { test, expect, mapSettled } from './fixtures.js'

// The satellite heat detections on the home map. The API answer is mocked.
const FIRE = { lat: 42.45, lon: 25.2, detected: '2026-07-27T11:53:00Z', satellite: 'NOAA-20', confidence: 'nominal', frp: 67.58, static: false }
const SPOT = { lat: 42.2, lon: 23.9, detected: '2026-07-27T23:12:00Z', satellite: 'Suomi-NPP', confidence: 'high', frp: 4.1, static: true }

const BG = {
  path: '/', title: 'Топлинен сигнал от спътник',
  lines: ['Засечен: 27.07.2026 г., 14:53', 'Спътник: NOAA-20', 'Увереност: средна', 'Мощност на излъчване: 67,58 MW',
    'Сигналът не е потвърден пожар. При пожар се обадете на 112.', 'Данни: NASA FIRMS, VIIRS 375 m'],
  repeat: 'На това място сигналите се повтарят. Вероятно е промишлен обект.',
  note: 'Топлинни сигнали от спътник за последните 24 часа. Не са потвърдени пожари. Облаците могат да ги скрият. Източник: NASA FIRMS.',
  none: 'Няма засечени сигнали за последните 24 часа', unavailable: 'Няма данни за пожари в момента',
}
const EN = {
  path: '/en/', title: 'Satellite heat detection',
  lines: ['Detected: 27 Jul 2026, 14:53', 'Satellite: NOAA-20', 'Confidence: nominal', 'Radiative power: 67.58 MW',
    'This signal is not a confirmed fire. In case of fire call 112.', 'Data: NASA FIRMS, VIIRS 375 m'],
  repeat: 'Signals repeat at this place. It is probably an industrial site.',
  note: 'Satellite heat detections from the last 24 hours. They are not confirmed fires. Clouds can hide them. Source: NASA FIRMS.',
}
const DESKTOP = { viewport: { width: 1280, height: 800 } }
const PHONE = { viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true }

// A page with the mocked answer; a null list answers 503. Policy violations are collected from the first script on.
async function open(browser, context, path, list) {
  const ctx = await browser.newContext({ timezoneId: 'America/New_York', ...context })
  const page = await ctx.newPage()
  const mock = { list, asked: 0 }
  await page.addInitScript(() => {
    window.__csp = []
    document.addEventListener('securitypolicyviolation', (e) => window.__csp.push(`${e.violatedDirective} ${e.blockedURI}`))
  })
  await page.route('**/api/v1/fires', (route) => {
    mock.asked += 1
    return mock.list
      ? route.fulfill({ json: { satellites: ['NOAA-20', 'Suomi-NPP'], fires: mock.list } })
      : route.fulfill({ status: 503, json: { error: 'unavailable' } })
  })
  await page.goto(path)
  await mapSettled(page)
  await page.evaluate((zoom) => {
    window.scrollTo({ top: 0, behavior: 'instant' })
    document.querySelector('[data-island="map"]').__map.jumpTo({ center: [24.8, 42.4], zoom })
  }, context.isMobile ? 6.3 : 7)
  return { ctx, page, mock }
}
const card = (page) => page.locator('.fire-card')
const box = (page) => page.locator('[data-layer-key="view:fires"]')
const lines = (page) => page.locator('.map-layers__fires p')
const openMenu = (page) => page.locator('.map__layers .colmenu__btn').click()
const sideways = (page) => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
const shot = async (page, name) => {
  if (!process.env.E2E_SHOT_DIR) return
  await page.waitForTimeout(1500)
  await page.screenshot({ path: `${process.env.E2E_SHOT_DIR}/fires-${name}.png` })
}
const drawn = (page) => page.evaluate(() => {
  const map = document.querySelector('[data-island="map"]').__map
  return map.getLayer('kanarche-fires') ? map.queryRenderedFeatures({ layers: ['kanarche-fires'] }).length : 0
})
// A real click or tap on the canvas, off the centre of the flame by dx.
const press = async (page, { lon, lat }, context, dx = 0) => {
  const at = await page.evaluate((c) => {
    const map = document.querySelector('[data-island="map"]').__map
    const { x, y } = map.project(c)
    const frame = map.getCanvas().getBoundingClientRect()
    return [frame.x + x, frame.y + y]
  }, [lon, lat])
  await (context.isMobile ? page.touchscreen.tap(at[0] + dx, at[1]) : page.mouse.click(at[0] + dx, at[1]))
}

for (const [size, context] of [['1280', DESKTOP], ['390', PHONE]]) {
  for (const [lang, t] of [['bg', BG], ['en', EN]]) {
    for (const colorScheme of ['light', 'dark']) {
      test(`${size} ${lang} ${colorScheme}: a flame opens its card`, async ({ browser }) => {
        test.setTimeout(90_000)
        const name = `${lang}-${size}-${colorScheme}`
        const { ctx, page, mock } = await open(browser, { ...context, colorScheme }, t.path, [FIRE, SPOT])
        await openMenu(page)
        await expect(box(page)).not.toBeChecked()
        expect(mock.asked).toBe(0)
        await box(page).check()
        await expect(lines(page)).toHaveText([t.note])
        await expect.poll(() => drawn(page), { timeout: 20_000 }).toBe(2)
        await lines(page).scrollIntoViewIfNeeded()
        await shot(page, `menu-${name}`)
        await page.keyboard.press('Escape')

        const url = page.url()
        await press(page, FIRE, context, 18)
        await expect(card(page)).toBeVisible()
        await expect(card(page)).toContainText(t.title)
        await expect(card(page).locator('.warning > *')).toHaveText(t.lines)
        await shot(page, `card-${name}`)
        // The cell or province under the flame stays closed.
        expect(page.url()).toBe(url)
        const close = await card(page).locator('.warning-card__close').boundingBox()
        expect(Math.min(close.width, close.height)).toBeGreaterThanOrEqual(44)
        await card(page).locator('.warning-card__close').click()
        await expect(card(page)).toBeHidden()

        await press(page, SPOT, context)
        await expect(card(page)).toContainText(t.repeat)
        await expect(card(page)).toContainText('112')
        await shot(page, `industrial-${name}`)
        expect(await sideways(page)).toBeLessThanOrEqual(0)
        expect(await page.evaluate(() => window.__csp)).toEqual([])
        await ctx.close()
      })
    }
  }
}

test('the keyboard reaches each flame, and Escape closes its card', async ({ browser }) => {
  const { ctx, page } = await open(browser, DESKTOP, '/', [FIRE, SPOT])
  await openMenu(page)
  await box(page).check()
  await expect.poll(() => drawn(page), { timeout: 20_000 }).toBe(2)
  await page.keyboard.press('Escape')
  const pin = page.locator('.fire-pin')
  await pin.focus()
  await page.keyboard.press('Enter')
  await expect(card(page)).toContainText(BG.repeat)
  await page.keyboard.press('Escape')
  await expect(card(page)).toBeHidden()
  await expect(pin).toBeFocused()
  await page.keyboard.press('ArrowRight')
  await page.keyboard.press('Enter')
  await expect(card(page)).toContainText('NOAA-20')
  await shot(page, 'keyboard')
  await ctx.close()
})

test('an empty list and a failure read differently, and the choice survives a reload', async ({ browser }) => {
  const { ctx, page, mock } = await open(browser, PHONE, '/', [])
  await openMenu(page)
  await box(page).check()
  await expect(lines(page)).toHaveText([BG.none, BG.note])
  await shot(page, 'none')
  mock.list = null
  await page.reload()
  await openMenu(page)
  await expect(box(page)).toBeChecked()
  await expect(lines(page)).toHaveText([BG.unavailable], { timeout: 20_000 })
  await shot(page, 'unavailable')
  await ctx.close()
})

test('the flames and the card leave for the time replay and come back after it', async ({ browser }) => {
  const { ctx, page } = await open(browser, DESKTOP, '/', [FIRE])
  await openMenu(page)
  await box(page).check()
  await expect.poll(() => drawn(page), { timeout: 20_000 }).toBe(1)
  await page.keyboard.press('Escape')
  await press(page, FIRE, DESKTOP)
  await expect(card(page)).toBeVisible()
  await page.locator('.map-play__btn[aria-pressed]').click()
  await expect(page.locator('.map-play--open')).toHaveCount(1)
  await expect(card(page)).toBeHidden()
  await expect.poll(() => drawn(page)).toBe(0)
  await page.locator('.map-play__exit').click()
  await expect.poll(() => drawn(page)).toBe(1)
  await ctx.close()
})
