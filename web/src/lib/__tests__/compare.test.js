// @vitest-environment jsdom
import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest'
import { flushSync } from 'svelte'
import { createCompare } from '../compare.svelte.js'
import { createViewState } from '../viewstate.svelte.js'
import { createFreshness } from '../freshness.svelte.js'
import { setSensors } from '../sensors.svelte.js'

// Station 10 is two devices (10 and 11). 20, 30, 40 and 50 are one each. 30's P2 is faulty.
const BODY = {
  sensors: {
    id: [10, 11, 20, 30, 40, 50],
    station: [10, 10, 20, 30, 40, 50],
    P2: [1, null, 2, 999, 4, 5],
    faulty: [[], [], [], ['P2'], [], []],
    measures: [['P2'], ['temperature'], ['P2'], ['P2'], ['P2'], ['P2']],
    temperature: [null, 9, null, null, null, null],
    lon: [1, 1, 2, 3, 4, 5],
    lat: [1, 1, 2, 3, 4, 5],
    station_name: ['', '', 'Pavlovo', '', '', ''],
  },
}

let vs, compare, freshness, fetchJSON
const settle = async () => { await new Promise((r) => setTimeout(r)); flushSync() }
const keys = () => compare.stations.map((s) => s.key)
const slots = () => Object.fromEntries(compare.stations.map((s) => [s.key, s.slot]))

function setup(hash, { embed = false } = {}) {
  history.replaceState(null, '', `/${hash}`)
  vs = createViewState({ metrics: ['P2'], defaultMetric: 'P2' })
  freshness = createFreshness({ now: () => Math.random() })
  compare = createCompare({ vs, embed, fetchJSON, freshness })
  flushSync()
}

beforeEach(() => {
  setSensors(BODY, 'sofia')
  fetchJSON = vi.fn(async () => ({}))
})
afterEach(() => {
  compare.destroy()
  vs.destroy()
  freshness.destroy()
  setSensors(null)
})

describe('the comparison', () => {
  it('starts for the open sensor and ends when another one opens', () => {
    setup('#sensor=10')
    expect(compare.active).toBe(false)
    compare.start()
    expect(compare.active).toBe(true)
    vs.openSensor(20)
    flushSync()
    expect(compare.active).toBe(false)
    vs.openSensor(10)
    flushSync()
    expect(compare.active).toBe(false)
  })

  it('is on for a link that names sensors, and never in the embed', () => {
    setup('#sensor=10&compare=20')
    expect(compare.active).toBe(true)
    expect(keys()).toEqual([10, 20])
    compare.destroy()
    setup('#sensor=10&compare=20', { embed: true })
    expect(compare.active).toBe(false)
    expect(compare.stations).toEqual([])
  })

  it('counts two devices of one station once', () => {
    setup('#sensor=10')
    compare.start()
    expect(compare.add(11)).toBe('duplicate')
    expect(compare.add(20)).toBe('added')
    expect(compare.add(20)).toBe('duplicate')
    vs.openSensor(20)
    expect(compare.add(11)).toBe('added')
    expect(vs.compareIds).toEqual([10])
    expect(compare.add(10)).toBe('duplicate')
  })

  it('draws a station once when a link names both of its devices', () => {
    setup('#sensor=20&compare=10,11,30')
    expect(keys()).toEqual([20, 10, 30])
    expect(compare.full).toBe(false)
    expect(compare.add(40)).toBe('added')
    expect(vs.compareIds).toEqual([10, 30, 40])
  })

  it('refuses a fifth line', () => {
    setup('#sensor=10&compare=20,30,40')
    expect(compare.full).toBe(true)
    expect(compare.add(50)).toBe('full')
    expect(vs.compareIds).toEqual([20, 30, 40])
  })

  it('keeps every slot on a removal and gives the free one to the next sensor', () => {
    setup('#sensor=10&compare=20,30,40')
    expect(slots()).toEqual({ 10: 0, 20: 1, 30: 2, 40: 3 })
    compare.remove(20)
    expect(slots()).toEqual({ 10: 0, 30: 2, 40: 3 })
    compare.add(50)
    expect(slots()).toEqual({ 10: 0, 30: 2, 40: 3, 50: 1 })
  })

  it('stays on when the last added sensor goes, and stops on demand', () => {
    setup('#sensor=10&compare=20')
    compare.remove(20)
    expect(compare.active).toBe(true)
    compare.add(20)
    compare.stop()
    expect(compare.active).toBe(false)
    expect(location.hash).toBe('#sensor=10')
  })
})

describe('what each station is', () => {
  it('comes from the loaded area, without a faulty value', () => {
    setup('#sensor=10&compare=20,30')
    const [open, named, faulty] = compare.stations
    expect(open.sources).toEqual({ P2: 10, temperature: 11 })
    expect(named).toMatchObject({ name: 'Pavlovo', values: { P2: 2 }, known: true })
    expect(faulty.values).toEqual({})
    expect(faulty.sources).toEqual({ P2: 30 })
    expect(fetchJSON).not.toHaveBeenCalled()
  })

  it('is asked of the server outside the loaded area, again after each refresh', async () => {
    fetchJSON = vi.fn(async () => ({ station: { id: 70, name: 'Far', values: { P2: 8 }, sources: { P2: 71 } } }))
    setup('#sensor=10&compare=71')
    expect(compare.stations[1]).toMatchObject({ id: 71, known: false })
    await settle()
    expect(fetchJSON).toHaveBeenCalledWith('/api/v1/sensor/71/locate')
    expect(compare.stations[1]).toMatchObject({ id: 70, key: 71, name: 'Far', values: { P2: 8 }, known: true })
    await freshness.request()
    await settle()
    expect(fetchJSON).toHaveBeenCalledTimes(2)
  })

  it('is empty but known when the sensor has gone or the server is an old one', async () => {
    const gone = Object.assign(new Error('gone'), { status: 404 })
    fetchJSON = vi.fn(async (url) => { if (url.includes('/71/')) throw gone; return { slug: 'sofia' } })
    setup('#sensor=10&compare=71,72')
    await settle()
    for (const station of compare.stations.slice(1)) {
      expect(station).toMatchObject({ values: {}, sources: {}, known: true })
    }
  })

  it('survives a failed refresh, and asks again when a refresh dropped the request', async () => {
    const good = { station: { id: 71, values: { P2: 8 }, sources: { P2: 71 } } }
    fetchJSON = vi.fn().mockRejectedValueOnce(new DOMException('', 'AbortError'))
      .mockResolvedValueOnce(good).mockRejectedValue(new Error('HTTP 503'))
    setup('#sensor=10&compare=71')
    await settle()
    expect(compare.stations[1].values).toEqual({ P2: 8 })
    await freshness.request()
    await settle()
    expect(fetchJSON).toHaveBeenCalledTimes(3)
    expect(compare.stations[1].values).toEqual({ P2: 8 })
  })
})

describe('a full comparison', () => {
  it('tells its listeners when a sensor is refused, until they leave', () => {
    setup('#sensor=10&compare=20,30,40')
    const said = vi.fn()
    const leave = compare.onFull(said)
    expect(compare.add(20)).toBe('duplicate')
    expect(said).not.toHaveBeenCalled()
    expect(compare.add(50)).toBe('full')
    expect(said).toHaveBeenCalledTimes(1)
    leave()
    compare.add(50)
    expect(said).toHaveBeenCalledTimes(1)
  })
})
