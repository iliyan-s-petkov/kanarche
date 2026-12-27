// @vitest-environment jsdom
import { describe, it, expect, vi } from 'vitest'
import {
  FAVOURITE_KEY, cleanName, parseFavourites, readFavourites, writeFavourites, openFavouriteSensor,
} from '../favourite.js'
import { LAST_VIEW_KEY } from '../lastview.js'

const memory = (initial = {}) => {
  const store = { ...initial }
  return {
    getItem: (k) => (k in store ? store[k] : null),
    setItem: (k, v) => { store[k] = v },
    removeItem: (k) => { delete store[k] },
    has: (k) => k in store,
    raw: (k) => store[k],
  }
}

const hostile = () => ({
  getItem() { throw new Error('denied') },
  setItem() { throw new Error('denied') },
  removeItem() { throw new Error('denied') },
})

describe('FAVOURITE_KEY', () => {
  it('uses the kanarche: prefix', () => {
    expect(FAVOURITE_KEY).toBe('kanarche:favourite-sensor')
  })
})

describe('parseFavourites', () => {
  it('reads the single number of earlier versions as one unnamed favourite', () => {
    expect(parseFavourites('101')).toEqual([{ id: 101, name: '' }])
  })

  it('reads the list in its order', () => {
    const raw = '[{"id":102,"name":"Вкъщи"},{"id":101,"name":""}]'
    expect(parseFavourites(raw)).toEqual([{ id: 102, name: 'Вкъщи' }, { id: 101, name: '' }])
  })

  it.each([
    ['null', null], ['empty', ''], ['text', 'abc'], ['a float', '1.5'], ['negative', '-3'], ['zero', '0'],
    ['an object', '{"id":7}'], ['too big', '99999999999999999999'], ['a cut list', '[{"id":7'], ['a string', '"7"'],
  ])('reads %s as no favourites', (_n, raw) => {
    expect(parseFavourites(raw)).toEqual([])
  })

  it('skips bad entries and repeated ids', () => {
    const raw = JSON.stringify([null, 'x', { id: '5' }, { id: -1 }, { id: 7, name: 3 }, { id: 7, name: 'again' }, { id: 8, name: ' a \n b ' }])
    expect(parseFavourites(raw)).toEqual([{ id: 7, name: '' }, { id: 8, name: 'a b' }])
  })

  it('reads no more than 10', () => {
    const raw = JSON.stringify(Array.from({ length: 14 }, (_, i) => ({ id: i + 1, name: '' })))
    expect(parseFavourites(raw)).toHaveLength(10)
  })
})

describe('cleanName', () => {
  it.each([
    ['trims and joins runs of white space', '  a \t\n b  ', 'a b'],
    ['drops control characters', 'a\u0007b\u0000', 'a b'],
    ['drops direction marks', '\u202Eabc\u2066\u200F', 'abc'],
    ['is empty for blanks only', ' \u200B \u00A0', ''],
    ['keeps markup as text', '<img src=x>', '<img src=x>'],
    ['is empty for a missing name', undefined, ''],
  ])('%s', (_n, raw, want) => {
    expect(cleanName(raw)).toBe(want)
  })

  it('cuts at 30 characters without splitting one', () => {
    expect(cleanName('я'.repeat(40))).toBe('я'.repeat(30))
    expect(cleanName('a'.repeat(29) + '🏠🏠')).toBe('a'.repeat(29) + '🏠')
  })
})

describe('readFavourites / writeFavourites', () => {
  it('round-trips ids and names only', () => {
    const s = memory()
    expect(writeFavourites([{ id: 101, name: 'Вкъщи', lat: 42 }], s)).toBe(true)
    expect(s.raw(FAVOURITE_KEY)).toBe('[{"id":101,"name":"Вкъщи"}]')
    expect(readFavourites(s)).toEqual([{ id: 101, name: 'Вкъщи' }])
  })

  it('an empty list removes the key', () => {
    const s = memory({ [FAVOURITE_KEY]: '5' })
    expect(writeFavourites([], s)).toBe(true)
    expect(s.has(FAVOURITE_KEY)).toBe(false)
  })

  it('reports a write that failed, and reads a blocked storage as empty', () => {
    expect(writeFavourites([{ id: 1, name: '' }], hostile())).toBe(false)
    expect(writeFavourites([], hostile())).toBe(false)
    expect(writeFavourites([{ id: 1, name: '' }], null)).toBe(false)
    expect(readFavourites(hostile())).toEqual([])
    expect(readFavourites(null)).toEqual([])
  })
})

describe('openFavouriteSensor', () => {
  const home = { rememberView: true }
  const none = { hash: '', search: '' }
  const args = (over = {}) => {
    const vs = { openSensor: vi.fn(), sensorId: null }
    const open = vi.fn(async () => true)
    return { vs, open, call: (cfg = home, o = {}) => openFavouriteSensor('map', 'state', cfg, 'chrome', vs, { ...none, open, ...over, ...o }) }
  }

  it('opens the favourite as a deep link and then shows its card', async () => {
    const storage = memory({ [FAVOURITE_KEY]: '101' })
    const { vs, open, call } = args()
    expect(await call(home, { storage })).toBe(true)
    expect(open).toHaveBeenCalledOnce()
    const [map, state, cfg, chrome, probe, , opts] = open.mock.calls[0]
    expect([map, state, cfg, chrome]).toEqual(['map', 'state', home, 'chrome'])
    expect(probe.sensorId).toBe(101)
    expect(opts).toEqual({ paint: false })
    expect(vs.openSensor).toHaveBeenCalledWith(101)
  })

  it('opens on the first of several', async () => {
    const { vs, call } = args()
    await call(home, { storage: memory({ [FAVOURITE_KEY]: '[{"id":102,"name":"a"},{"id":101,"name":"b"}]' }) })
    expect(vs.openSensor).toHaveBeenCalledExactlyOnceWith(102)
  })

  it('does nothing off the home map', async () => {
    const { vs, open, call } = args()
    expect(await call({ rememberView: false }, { storage: memory({ [FAVOURITE_KEY]: '101' }) })).toBe(false)
    expect(open).not.toHaveBeenCalled()
    expect(vs.openSensor).not.toHaveBeenCalled()
  })

  it('does nothing without a favourite', async () => {
    const { open, call } = args()
    expect(await call(home, { storage: memory() })).toBe(false)
    expect(open).not.toHaveBeenCalled()
  })

  it('an explicit URL view wins', async () => {
    const { open, call } = args()
    expect(await call(home, { storage: memory({ [FAVOURITE_KEY]: '101' }), hash: '#sensor=7' })).toBe(false)
    expect(open).not.toHaveBeenCalled()
  })

  it('beats a saved view', async () => {
    const saved = JSON.stringify({ lat: 42.7, lng: 25.4, zoom: 9 })
    const { open, call } = args()
    expect(await call(home, { storage: memory({ [FAVOURITE_KEY]: '101', [LAST_VIEW_KEY]: saved }) })).toBe(true)
    expect(open).toHaveBeenCalledOnce()
  })

  it('a sensor that no longer exists is ignored silently and the key is left', async () => {
    const storage = memory({ [FAVOURITE_KEY]: '101' })
    const { vs, call } = args({ open: vi.fn(async () => false) })
    expect(await call(home, { storage })).toBe(false)
    expect(vs.openSensor).not.toHaveBeenCalled()
    expect(storage.raw(FAVOURITE_KEY)).toBe('101')
  })

  it('a lookup that throws is the same as a missing sensor', async () => {
    const storage = memory({ [FAVOURITE_KEY]: '101' })
    const { vs, call } = args({ open: vi.fn(async () => { throw new Error('boom') }) })
    expect(await call(home, { storage })).toBe(false)
    expect(vs.openSensor).not.toHaveBeenCalled()
    expect(storage.raw(FAVOURITE_KEY)).toBe('101')
  })
})
