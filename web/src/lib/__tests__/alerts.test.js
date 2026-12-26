// @vitest-environment jsdom
// Alerts for the starred sensor: the browser push calls, the server calls and the record on the device.
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { ALERTS_KEY, pushSupport, readAlerts } from '../alerts.js'
import { createAlertStore, followFavourite } from '../alerts.svelte.js'
import { createFavouriteStore } from '../favourite.svelte.js'
import { flushSync } from 'svelte'

const LIMITS = { P2: { high: 50, low: 15 } }
const SETTINGS = { sensorId: 7, limits: LIMITS, quiet: null }
const RECORD = { endpoint: 'https://push.test/1', lang: 'bg', ...SETTINGS }

const memory = (record) => {
  const m = new Map(record ? [[ALERTS_KEY, JSON.stringify(record)]] : [])
  return { getItem: (k) => m.get(k) ?? null, setItem: (k, v) => m.set(k, v), removeItem: (k) => m.delete(k) }
}

// A push service that hands out a new endpoint after every unsubscribe, as browsers do.
function stubPush({ permission = 'granted', n = 0 } = {}) {
  const state = { n: n || 1, sub: null, calls: [] }
  const make = () => {
    const endpoint = `https://push.test/${state.n}`
    return {
      endpoint,
      toJSON: () => ({ endpoint, keys: { p256dh: 'pk', auth: 'au' } }),
      unsubscribe: vi.fn(async () => { state.sub = null; state.n++; return true }),
    }
  }
  if (n) state.sub = make()
  const pushManager = {
    getSubscription: async () => state.sub,
    subscribe: vi.fn(async (options) => { state.options = options; return (state.sub ??= make()) }),
  }
  const reg = { pushManager }
  vi.stubGlobal('navigator', {
    userAgent: 'test',
    serviceWorker: { register: vi.fn(async () => reg), ready: Promise.resolve(reg), getRegistration: async () => reg },
  })
  vi.stubGlobal('PushManager', class {})
  vi.stubGlobal('Notification', { permission, requestPermission: vi.fn(async () => permission) })
  return { state, pushManager }
}

let status
const requests = () => fetch.mock.calls.map(([url, o]) => ({ url, method: o.method, body: JSON.parse(o.body) }))
const store = (storage, lang = 'bg') => createAlertStore({ key: 'server-key', lang, storage })

beforeEach(() => {
  status = 204
  vi.stubGlobal('fetch', vi.fn(async () => {
    if (status === 0) throw new TypeError('offline')
    return { ok: status < 300, status }
  }))
})
afterEach(() => vi.unstubAllGlobals())

describe('pushSupport', () => {
  it('is ok with push, and blocked once the reader refused', () => {
    stubPush()
    expect(pushSupport()).toBe('ok')
    stubPush({ permission: 'denied' })
    expect(pushSupport()).toBe('blocked')
  })
  it('names the iPhone and iPad case apart from an old browser', () => {
    vi.stubGlobal('navigator', { userAgent: 'Macintosh', standalone: false })
    expect(pushSupport()).toBe('ios')
    vi.stubGlobal('navigator', { userAgent: 'Mozilla (iPhone)' })
    expect(pushSupport()).toBe('ios')
    vi.stubGlobal('navigator', { userAgent: 'old' })
    expect(pushSupport()).toBe('unsupported')
  })
})

describe('readAlerts', () => {
  it.each(['', '{', '7', '{"sensorId":7}'])('reads %j as no record', (raw) => {
    expect(readAlerts({ getItem: () => raw })).toBeNull()
  })
})

describe('save', () => {
  it('subscribes with the server key, sends the settings and keeps them here', async () => {
    const { state } = stubPush()
    const storage = memory()
    const alerts = store(storage)
    expect(alerts.on).toBe(false)
    await alerts.save({ ...SETTINGS, quiet: { from: '22:00', to: '07:00' } })
    expect(navigator.serviceWorker.register).toHaveBeenCalledWith('/sw.js')
    expect(state.options).toEqual({ userVisibleOnly: true, applicationServerKey: 'server-key' })
    expect(requests()).toEqual([{
      url: '/api/v1/alerts', method: 'PUT',
      body: {
        endpoint: 'https://push.test/1', p256dh: 'pk', auth: 'au', sensorId: 7, lang: 'bg',
        limits: LIMITS, quiet: { from: '22:00', to: '07:00' },
      },
    }])
    expect(alerts.on).toBe(true)
    // The push keys stay out of the page's storage.
    expect(readAlerts(storage)).toEqual({ ...RECORD, quiet: { from: '22:00', to: '07:00' } })
  })

  it('stores nothing without permission', async () => {
    const { pushManager } = stubPush({ permission: 'denied' })
    const alerts = store(memory())
    await expect(alerts.save(SETTINGS)).rejects.toThrow()
    expect(pushManager.subscribe).not.toHaveBeenCalled()
    expect(fetch).not.toHaveBeenCalled()
    expect(alerts.on).toBe(false)
  })

  it('ends a new subscription the server refused', async () => {
    const { state } = stubPush()
    status = 503
    const alerts = store(memory())
    await expect(alerts.save(SETTINGS)).rejects.toThrow()
    expect(state.sub).toBeNull()
    expect(alerts.on).toBe(false)
  })

  it('keeps the working alerts when a change fails', async () => {
    const { state } = stubPush({ n: 1 })
    status = 0
    const alerts = store(memory(RECORD))
    await expect(alerts.save({ ...SETTINGS, limits: { P1: { high: 90 } } })).rejects.toThrow()
    expect(state.sub).not.toBeNull()
    expect(alerts.settings.limits).toEqual(LIMITS)
  })

  it('names the endpoint it replaces', async () => {
    stubPush({ n: 2 })
    await store(memory(RECORD)).save(SETTINGS)
    expect(requests()[0].body).toMatchObject({ endpoint: 'https://push.test/2', replaces: RECORD.endpoint })
  })

  it('subscribes again when the old subscription has another server key', async () => {
    const { pushManager } = stubPush({ n: 1 })
    pushManager.subscribe.mockRejectedValueOnce(Object.assign(new Error('key'), { name: 'InvalidStateError' }))
    await store(memory(RECORD)).save(SETTINGS)
    expect(requests()[0].body).toMatchObject({ endpoint: 'https://push.test/2', replaces: RECORD.endpoint })
  })
})

describe('off', () => {
  it('unsubscribes and deletes both records', async () => {
    const { state } = stubPush({ n: 1 })
    const storage = memory(RECORD)
    const alerts = store(storage)
    await alerts.off()
    expect(state.sub).toBeNull()
    expect(requests()).toEqual([{ url: '/api/v1/alerts', method: 'DELETE', body: { endpoint: RECORD.endpoint } }])
    expect(readAlerts(storage)).toBeNull()
  })

  it('is off at once when the server does not answer, and deletes on the next visit', async () => {
    stubPush({ n: 1 })
    const storage = memory(RECORD)
    status = 0
    const alerts = store(storage)
    await alerts.off()
    expect(alerts.on).toBe(false)
    expect(readAlerts(storage)).toMatchObject({ off: true })
    status = 204
    await store(storage).follow(() => 7)
    expect(requests().at(-1)).toMatchObject({ method: 'DELETE', body: { endpoint: RECORD.endpoint } })
    expect(readAlerts(storage)).toBeNull()
  })
})

describe('follow', () => {
  it('sends nothing without a record or without a difference', async () => {
    const { pushManager } = stubPush({ n: 1 })
    await store(memory()).follow(() => 7)
    expect(pushManager.subscribe).not.toHaveBeenCalled()
    await store(memory(RECORD)).follow(() => 7)
    expect(fetch).not.toHaveBeenCalled()
  })
  it.each([
    ['another star', 1, 'bg', 8, { sensorId: 8 }],
    ['another language', 1, 'en', 7, { lang: 'en' }],
    ['a new subscription', 2, 'bg', 7, { endpoint: 'https://push.test/2', replaces: RECORD.endpoint }],
  ])('sends the record again for %s', async (_n, n, lang, id, want) => {
    stubPush({ n })
    await store(memory(RECORD), lang).follow(() => id)
    expect(requests()).toHaveLength(1)
    expect(requests()[0]).toMatchObject({ method: 'PUT', body: { limits: LIMITS, ...want } })
  })
  it.each([['no star', 'granted', null], ['the permission taken back', 'denied', 7]])('turns off for %s', async (_n, permission, id) => {
    stubPush({ n: 1, permission })
    const storage = memory(RECORD)
    await store(storage).follow(() => id)
    expect(requests()[0].method).toBe('DELETE')
    expect(readAlerts(storage)).toBeNull()
  })
  it('runs on load and at each star change', async () => {
    stubPush({ n: 1 })
    const alerts = store(memory(RECORD))
    const favourite = createFavouriteStore(memory())
    favourite.toggle(7)
    const stop = followFavourite(alerts, favourite)
    flushSync()
    favourite.toggle(9)
    flushSync()
    await vi.waitFor(() => expect(requests()).toHaveLength(1))
    expect(requests()[0].body.sensorId).toBe(9)
    favourite.toggle(9)
    flushSync()
    await vi.waitFor(() => expect(requests().at(-1).method).toBe('DELETE'))
    stop()
  })
})

describe('test', () => {
  it('asks for one test message', async () => {
    stubPush({ n: 1 })
    await store(memory(RECORD)).test()
    expect(requests()).toEqual([{ url: '/api/v1/alerts/test', method: 'POST', body: { endpoint: RECORD.endpoint } }])
  })
  it('is off when the server no longer has the record', async () => {
    stubPush({ n: 1 })
    status = 404
    const alerts = store(memory(RECORD))
    await expect(alerts.test()).rejects.toThrow()
    expect(alerts.on).toBe(false)
  })
})
