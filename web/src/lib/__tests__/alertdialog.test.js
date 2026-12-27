// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { mount, unmount, flushSync } from 'svelte'
import AlertDialog from '../../components/AlertDialog.svelte'

const t = new Proxy({}, { get: (_o, k) => ({ title: 'sensor {sensor}', title_station: 'station {station}' })[k] ?? String(k) })
const labels = { P1: 'PM10', P2: 'PM2.5' }
let component
let alerts
let favourite

function open(over = {}, sensor = { id: 7, station: '' }, starred = [], full = false) {
  favourite = { list: starred, full, has: (id) => starred.includes(id), add: vi.fn() }
  alerts = { on: false, settings: null, save: vi.fn(async () => {}), off: vi.fn(async () => {}), test: vi.fn(async () => {}), ...over }
  component = mount(AlertDialog, { target: document.body, props: { alerts, favourite, t, labels, privacy: '/privacy#alerts', closeLabel: 'Close' } })
  flushSync()
  const opener = document.createElement('button')
  document.body.append(opener)
  component.show(opener, sensor)
  flushSync()
  return opener
}
const $ = (s) => document.querySelector(s)
const numbers = () => [...document.querySelectorAll('input[type="number"]')]
const buttons = () => [...document.querySelectorAll('.alert-dialog__actions button')].map((b) => b.textContent)
const type = (el, value) => { el.value = value; el.dispatchEvent(new Event('input', { bubbles: true })); flushSync() }
const submit = async () => {
  $('form').dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }))
  await new Promise((r) => setTimeout(r))
  flushSync()
}

beforeEach(() => {
  // jsdom has the element but not its methods.
  HTMLDialogElement.prototype.showModal = function () { this.open = true }
  HTMLDialogElement.prototype.close = function () { this.open = false; this.dispatchEvent(new Event('close')) }
  vi.stubGlobal('navigator', { userAgent: 'test', serviceWorker: {} })
  vi.stubGlobal('PushManager', class {})
  vi.stubGlobal('Notification', { permission: 'default' })
})
afterEach(() => {
  unmount(component)
  document.body.replaceChildren()
  vi.unstubAllGlobals()
})

describe('the alert dialog', () => {
  it('opens on the starting limits and saves them', async () => {
    open()
    expect($('h2').textContent).toBe('sensor 7')
    expect(numbers().map((n) => [n.value, n.disabled])).toEqual([['50', false], ['15', false], ['120', true], ['45', true]])
    expect(buttons()).toEqual(['on'])
    await submit()
    expect(alerts.save).toHaveBeenCalledWith({ sensorId: 7, limits: { P2: { high: 50, low: 15 } }, quiet: null })
    expect($('dialog').open).toBe(true)
  })

  it('opens on the saved settings, closes after a save and gives the focus back', async () => {
    const opener = open({ on: true, settings: { sensorId: 9, limits: { P1: { low: 30 } }, quiet: { from: '23:00', to: '06:30' } } }, { id: 9, station: 'Pavlovo' })
    expect($('h2').textContent).toBe('station Pavlovo')
    expect(numbers().map((n) => [n.value, n.disabled])).toEqual([['50', true], ['15', true], ['120', true], ['30', false]])
    expect(buttons()).toEqual(['save', 'test', 'off'])
    await submit()
    expect(alerts.save).toHaveBeenCalledWith({ sensorId: 9, limits: { P1: { low: 30 } }, quiet: { from: '23:00', to: '06:30' } })
    expect($('dialog').open).toBe(false)
    expect(document.activeElement).toBe(opener)
  })

  it('says that alerts on another sensor will move, and turns them on here', async () => {
    open({ on: true, settings: { sensorId: 8, limits: { P2: { high: 40 } } } })
    expect($('.alert-dialog__body').textContent).toContain('elsewhere')
    expect(buttons()).toEqual(['on'])
    await submit()
    expect(alerts.save).toHaveBeenCalledWith({ sensorId: 7, limits: { P2: { high: 40 } }, quiet: null })
    expect($('dialog').open).toBe(true)
  })

  it.each([[[], 'favourite_ask favourite_first'], [[8], 'favourite_ask']])('asks to add the sensor to the favourites (favourites: %s)', async (starred, question) => {
    open({}, undefined, starred)
    expect($('.alert-dialog__ask')).toBeNull()
    await submit()
    expect($('.alert-dialog__question').textContent.trim()).toBe(question)
    expect(favourite.add).not.toHaveBeenCalled()
    $('.alert-dialog__ask button').click()
    flushSync()
    expect(favourite.add).toHaveBeenCalledExactlyOnceWith(7, '')
    expect($('.alert-dialog__ask')).toBeNull()
    expect(document.activeElement).toBe($('button[type="submit"]'))
  })

  it('leaves the favourite alone after a no', async () => {
    open({}, undefined, [8])
    await submit()
    document.querySelectorAll('.alert-dialog__ask button')[1].click()
    flushSync()
    expect(favourite.add).not.toHaveBeenCalled()
    expect($('.alert-dialog__ask')).toBeNull()
  })

  it.each([
    ['for a favourite', {}, [8, 7]],
    ['when the list is full', {}, [8], true],
    ['after a failed save', { save: async () => { throw new Error('x') } }, []],
  ])('does not ask %s', async (_n, over, starred, full) => {
    open(over, undefined, starred, full)
    await submit()
    expect($('.alert-dialog__ask')).toBeNull()
  })

  it('refuses a low limit that is not below the high one', async () => {
    open()
    type(numbers()[1], '50')
    await submit()
    expect($('[role="alert"]').textContent).toBe('limit_error')
    expect(alerts.save).not.toHaveBeenCalled()
  })

  it('refuses quiet hours of no length', async () => {
    open({ settings: { limits: { P2: { high: 40 } }, quiet: { from: '22:00', to: '22:00' } } })
    await submit()
    expect($('[role="alert"]').textContent).toBe('quiet_error')
    expect(alerts.save).not.toHaveBeenCalled()
  })

  it('has nothing to turn on with every limit off', () => {
    open()
    const [high, low] = document.querySelectorAll('fieldset input[type="checkbox"]')
    high.click(); low.click()
    flushSync()
    expect($('button[type="submit"]').disabled).toBe(true)
  })

  it('says when a save or a test failed', async () => {
    open({ on: true, settings: { sensorId: 7, limits: { P2: { high: 40 } } }, save: vi.fn(async () => { throw new Error('x') }), test: vi.fn(async () => { throw new Error('x') }) })
    await submit()
    expect($('[role="alert"]').textContent).toBe('save_error')
    $('.btn--secondary').click()
    await new Promise((r) => setTimeout(r))
    flushSync()
    expect($('[role="alert"]').textContent).toBe('test_error')
  })

  it('says that a test was sent, until the next action', async () => {
    const send = vi.fn(async () => {})
    open({ on: true, settings: { sensorId: 7, limits: { P2: { high: 40 } } }, test: send })
    const press = async () => {
      $('.btn--secondary').click()
      await new Promise((r) => setTimeout(r))
      flushSync()
    }
    expect($('form').textContent).not.toContain('test_sent')
    await press()
    expect($('.alert-dialog__sent').textContent).toBe('test_sent')
    expect($('.alert-dialog__sent').closest('[role="status"]')).not.toBeNull()
    send.mockRejectedValueOnce(new Error('x'))
    await press()
    expect($('.alert-dialog__sent')).toBeNull()
    expect($('[role="alert"]').textContent).toBe('test_error')
    await press()
    component.show($('h2'), { id: 7, station: '' })
    flushSync()
    expect($('.alert-dialog__sent')).toBeNull()
  })

  it.each([['any browser', {}, 'push_blocked'], ['Brave', { brave: {} }, 'push_blocked push_blocked_brave']])('explains a push service that is switched off (%s)', async (_n, extra, text) => {
    vi.stubGlobal('navigator', { userAgent: 'test', serviceWorker: {}, ...extra })
    open({ save: vi.fn(async () => { throw Object.assign(new Error('x'), { name: 'AbortError' }) }) })
    await submit()
    expect($('[role="alert"]').textContent).toBe(text)
    expect($('button[type="submit"]').disabled).toBe(false)
  })

  it('explains a refused permission and leaves the button for another try', async () => {
    open({ save: vi.fn(async () => { Notification.permission = 'denied'; throw new Error('x') }) })
    await submit()
    expect($('[role="status"]').textContent).toBe('blocked')
    expect($('[role="alert"]').textContent).toBe('')
    expect($('button[type="submit"]').disabled).toBe(false)
  })

  it('tells an iPhone reader about the Home Screen', () => {
    vi.stubGlobal('navigator', { userAgent: 'iPhone', standalone: false })
    open()
    expect($('[role="status"]').textContent).toBe('ios')
    expect($('button[type="submit"]').disabled).toBe(true)
  })

  it('turns off, closes and keeps Escape to itself', async () => {
    open({ on: true, settings: { sensorId: 7, limits: { P2: { high: 40 } } } })
    const outer = vi.fn()
    document.addEventListener('keydown', outer)
    $('h2').dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }))
    document.removeEventListener('keydown', outer)
    expect(outer).not.toHaveBeenCalled()
    $('.btn--ghost').click()
    await new Promise((r) => setTimeout(r))
    expect(alerts.off).toHaveBeenCalled()
    expect($('dialog').open).toBe(false)
  })
})
