import { test, expect, mapSettled } from './fixtures.js'

// Push alerts for a sensor. The browser's own push service is replaced by a stub;
// the page, the API and the database are the real ones.
const KEY = 'kanarche:alerts'
const SENSOR = 101
const shot = (page, name) => process.env.E2E_SHOT_DIR && page.screenshot({ path: `${process.env.E2E_SHOT_DIR}/${name}.png` })

function stubPush() {
  // A real P-256 point and a 16-byte secret: the server checks both.
  const b64 = (buf) => btoa(String.fromCharCode(...new Uint8Array(buf))).replaceAll('+', '-').replaceAll('/', '_').replaceAll('=', '')
  let sub = null
  const make = async () => {
    const pair = await crypto.subtle.generateKey({ name: 'ECDH', namedCurve: 'P-256' }, true, ['deriveBits'])
    const keys = { p256dh: b64(await crypto.subtle.exportKey('raw', pair.publicKey)), auth: b64(crypto.getRandomValues(new Uint8Array(16))) }
    const endpoint = `https://fcm.googleapis.com/fcm/send/e2e-${crypto.randomUUID()}`
    return { endpoint, toJSON: () => ({ endpoint, keys }), unsubscribe: async () => { sub = null; return true } }
  }
  PushManager.prototype.subscribe = async () => (sub ??= await make())
  PushManager.prototype.getSubscription = async () => sub
  let permission = 'default'
  Object.defineProperty(Notification, 'permission', { get: () => permission })
  Notification.requestPermission = async () => (permission = 'granted')
}

async function openSensor(browser, opts, path) {
  const context = await browser.newContext(opts)
  const page = await context.newPage()
  await page.addInitScript(stubPush)
  await page.goto(`${path}#sensor=${SENSOR}`)
  await mapSettled(page)
  await expect(page.locator('.panel-star')).toBeVisible()
  return { context, page, id: SENSOR }
}

const record = (page) => page.evaluate((k) => JSON.parse(localStorage.getItem(k)), KEY)
const reply = (page, method, path = '/api/v1/alerts') => page.waitForResponse((r) => r.url().endsWith(path) && r.request().method() === method)

for (const [name, opts, path] of [
  ['desktop, English', { viewport: { width: 1440, height: 900 } }, '/en/'],
  ['phone, Bulgarian', { viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true }, '/'],
  ['small phone, English', { viewport: { width: 320, height: 640 }, isMobile: true, hasTouch: true }, '/en/'],
]) {
  test(`turns on, tests, changes and turns off alerts (${name})`, async ({ browser }, testInfo) => {
    testInfo.setTimeout(60000)
    const { context, page, id } = await openSensor(browser, opts, path)
    const bell = page.locator('.panel-bell')
    await bell.click()
    const dialog = page.locator('.alert-dialog')
    await expect(dialog).toBeVisible()
    await expect(dialog.locator('h2')).toContainText(String(id))
    // Nothing in the dialog is wider than the dialog, also with the wide time fields of a 12-hour clock.
    await dialog.locator('input[type="time"]').evaluateAll((els) => els.forEach((el) => { el.style.minInlineSize = '8rem' }))
    expect(await dialog.evaluate((d) => d.scrollWidth - d.clientWidth)).toBeLessThanOrEqual(0)
    await shot(page, `alerts-new-${opts.viewport.width}`)

    const actions = dialog.locator('.alert-dialog__actions button')
    await expect(actions).toHaveCount(1)
    let [res] = await Promise.all([reply(page, 'PUT'), actions.first().click()])
    expect(res.status()).toBe(204)
    await expect(actions).toHaveCount(3)
    expect(await record(page)).toMatchObject({ sensorId: id, limits: { P2: { high: 50, low: 15 } }, quiet: null })
    await shot(page, `alerts-on-${opts.viewport.width}`)

    ;[res] = await Promise.all([reply(page, 'POST', '/api/v1/alerts/test'), actions.nth(1).click()])
    expect(res.status()).toBe(204)
    await expect(dialog.locator('.alert-dialog__sent')).toContainText(path === '/' ? 'Тестът е изпратен.' : 'The test was sent.')
    expect(await dialog.evaluate((d) => d.scrollWidth - d.clientWidth)).toBeLessThanOrEqual(0)
    await shot(page, `alerts-sent-${opts.viewport.width}`)

    await dialog.locator('.alert-dialog__quiet input[type="checkbox"]').check()
    await dialog.locator('input[type="number"]').first().fill('35')
    ;[res] = await Promise.all([reply(page, 'PUT'), actions.first().click()])
    expect(res.status()).toBe(204)
    await expect(dialog).toBeHidden()
    await expect(bell).toBeFocused()
    expect(await record(page)).toMatchObject({ limits: { P2: { high: 35 } }, quiet: { from: '22:00', to: '07:00' } })

    await bell.click()
    ;[res] = await Promise.all([reply(page, 'DELETE'), actions.nth(2).click()])
    expect(res.status()).toBe(204)
    await expect(dialog).toBeHidden()
    expect(await record(page)).toBeNull()
    await context.close()
  })
}

test('explains a browser with its push service switched off', async ({ browser }, testInfo) => {
  testInfo.setTimeout(60000)
  const { context, page } = await openSensor(browser, { viewport: { width: 390, height: 844 } }, '/en/')
  await page.evaluate(() => {
    PushManager.prototype.subscribe = async () => { throw new DOMException('Registration failed - push service error', 'AbortError') }
    Object.defineProperty(navigator, 'brave', { value: {}, configurable: true })
  })
  await page.locator('.panel-bell').click()
  const dialog = page.locator('.alert-dialog')
  await dialog.locator('button[type="submit"]').click()
  await expect(dialog.locator('[role="alert"]')).toContainText('brave://settings/privacy')
  expect(await dialog.evaluate((d) => d.scrollWidth - d.clientWidth)).toBeLessThanOrEqual(0)
  await shot(page, 'alerts-push-blocked-390')
  expect(await record(page)).toBeNull()
  await context.close()
})

test('asks to add the sensor to the favourites, and the star leaves the alerts alone', async ({ browser }, testInfo) => {
  testInfo.setTimeout(60000)
  const { context, page } = await openSensor(browser, { viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true }, '/en/')
  const star = page.locator('.panel-star')
  await expect(star).toHaveAttribute('aria-pressed', 'false')
  await page.locator('.panel-bell').click()
  await Promise.all([reply(page, 'PUT'), page.locator('.alert-dialog__actions .btn--primary').click()])
  await expect(page.locator('.alert-dialog__question')).toBeVisible()
  await shot(page, 'alerts-ask-390')
  await page.locator('.alert-dialog__ask button').first().click()
  await expect(page.locator('.alert-dialog__ask')).toHaveCount(0)
  await page.locator('.alert-dialog__close').click()
  await expect(star).toHaveAttribute('aria-pressed', 'true')
  let deleted = false
  page.on('request', (r) => { deleted ||= r.method() === 'DELETE' })
  await star.click()
  await expect(star).toHaveAttribute('aria-pressed', 'false')
  await expect(page.locator('.panel-bell svg')).toHaveAttribute('fill', 'currentColor')
  expect(await record(page)).toMatchObject({ sensorId: SENSOR })
  expect(deleted).toBe(false)
  await context.close()
})

test('the service worker shows a pushed message', async ({ browser, baseURL }) => {
  // CI runs Chrome; Playwright's own headless shell has no notifications.
  test.skip(!process.env.CI, 'needs Chrome: run with CI=1')
  const context = await browser.newContext({ permissions: ['notifications'] })
  const page = await context.newPage()
  const cdp = await context.newCDPSession(page)
  const registered = new Promise((resolve) => {
    cdp.on('ServiceWorker.workerRegistrationUpdated', ({ registrations }) => { if (registrations[0]) resolve(registrations[0].registrationId) })
  })
  await cdp.send('ServiceWorker.enable')
  await page.goto('/en/about')
  await page.evaluate(async () => { await navigator.serviceWorker.register('/sw.js'); await navigator.serviceWorker.ready })
  const shown = () => page.evaluate(async () => {
    const reg = await navigator.serviceWorker.ready
    return (await reg.getNotifications()).map((n) => ({ title: n.title, body: n.body, tag: n.tag, url: n.data.url }))
  })
  // A push sent while the worker is still activating is lost, so it is sent until it shows.
  const registrationId = await registered
  await expect(async () => {
    await cdp.send('ServiceWorker.deliverPushMessage', {
      origin: new URL(baseURL).origin, registrationId,
      data: JSON.stringify({ title: 'PM2.5 rose above 50 µg/m³', body: 'Sensor 7: 61 µg/m³ at 08:20', url: '/en/#sensor=7', tag: 'P2' }),
    })
    expect(await shown()).toEqual([{ title: 'PM2.5 rose above 50 µg/m³', body: 'Sensor 7: 61 µg/m³ at 08:20', tag: 'P2', url: '/en/#sensor=7' }])
  }).toPass({ timeout: 15000 })
  await context.close()
})
