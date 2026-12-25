// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { setUV } from '../mapuv.js'
import { setPollen, POLLEN_HIDES } from '../mappollen.js'
import { POLLEN_FILL_LAYER_ID } from '../pollen.js'
import { UV_FILL_LAYER_ID, UV_LINE_LAYER_ID, UV_NUMBER_LAYER_ID, UV_SOURCE_ID, UV_NUMBER_SOURCE_ID } from '../uv.js'
import { installLayers, mountLayers, STORAGE_KEY } from '../maplayers.js'

const cfg = { noDataColour: '#cccccc' }
const boundaries = {
  type: 'FeatureCollection',
  features: [{ type: 'Feature', geometry: { type: 'Polygon', coordinates: [[[0, 0], [1, 0], [1, 1], [0, 0]]] }, properties: { slug: 'a' } }],
}
const bodies = {
  '/api/v1/boundaries': boundaries,
  '/api/v1/uv': { areas: [{ slug: 'a', value: 6, level: 2 }] },
  '/api/v1/pollen': { areas: [{ slug: 'a', level: 'high' }] },
}
const fetcher = () => vi.fn(async (url) => bodies[url])
const read = () => ''

// A fetch that answers only when the test says so.
function gate() {
  let open
  const wait = new Promise((resolve, reject) => { open = { resolve, reject } })
  const fetchJSON = vi.fn(async (url) => { await wait; return bodies[url] })
  return { fetchJSON, resolve: () => open.resolve(), reject: () => open.reject(new Error('503')) }
}

function fakeMap() {
  const vis = {}
  const data = {}
  const paint = {}
  return {
    vis, data, paint,
    getStyle: () => ({ layers: [{ id: 'x' }] }),
    getLayer: () => true,
    getSource: (id) => ({ setData: (d) => { data[id] = d } }),
    setLayoutProperty: (id, k, v) => { vis[id] = v },
    setPaintProperty: (id, k, v) => { paint[k] = v },
  }
}
const fakeChrome = () => {
  const c = { uv: false, pollen: false }
  c.showUV = (on) => { c.uv = on }
  c.showPollen = (on) => { c.pollen = on }
  return c
}
const flush = () => new Promise((r) => setTimeout(r, 0))

describe('setUV', () => {
  it('fetches once, fills, numbers, hides the grid and shows the key', async () => {
    const map = fakeMap()
    const chrome = fakeChrome()
    const st = {}
    const fetchJSON = fetcher()
    expect(await setUV(map, cfg, chrome, st, true, fetchJSON)).toBe(true)
    expect(fetchJSON).toHaveBeenCalledWith('/api/v1/uv')
    expect(map.data[UV_SOURCE_ID].features[0].properties).toEqual({ slug: 'a', level: 2 })
    expect(map.data[UV_NUMBER_SOURCE_ID].features[0].properties).toEqual({ slug: 'a', value: 6 })
    expect(map.paint['fill-color']).toContain('#f07818')
    for (const id of [UV_FILL_LAYER_ID, UV_LINE_LAYER_ID, UV_NUMBER_LAYER_ID]) expect(map.vis[id]).toBe('visible')
    for (const id of POLLEN_HIDES) expect(map.vis[id]).toBe('none')
    expect(chrome.uv).toBe(true)
    expect(await setUV(map, cfg, chrome, st, false, fetchJSON)).toBe(false)
    expect(map.vis[UV_NUMBER_LAYER_ID]).toBe('none')
    for (const id of POLLEN_HIDES) expect(map.vis[id]).toBe('visible')
    expect(chrome.uv).toBe(false)
    await setUV(map, cfg, chrome, st, true, fetchJSON)
    expect(fetchJSON).toHaveBeenCalledTimes(2)
  })

  it('reports off and keeps the grid on a 503, then tries again', async () => {
    const map = fakeMap()
    const chrome = fakeChrome()
    const st = {}
    expect(await setUV(map, cfg, chrome, st, true, async () => { throw new Error('503') })).toBe(false)
    expect(map.vis[UV_FILL_LAYER_ID]).toBe('none')
    for (const id of POLLEN_HIDES) expect(map.vis[id]).toBe('visible')
    expect(chrome.uv).toBe(false)
    expect(await setUV(map, cfg, chrome, st, true, fetcher())).toBe(true)
  })
})

for (const [name, set, fill] of [
  ['setUV', (m, c, st, on, f) => setUV(m, cfg, c, st, on, f), UV_FILL_LAYER_ID],
  ['setPollen', (m, c, st, on, f) => setPollen(m, cfg, c, st, on, f, read), POLLEN_FILL_LAYER_ID],
]) {
  describe(`${name} while its fetch is in flight`, () => {
    it('lets switching off win', async () => {
      const map = fakeMap()
      const chrome = fakeChrome()
      const st = {}
      const g = gate()
      const first = set(map, chrome, st, true, g.fetchJSON)
      await set(map, chrome, st, false, g.fetchJSON)
      g.resolve()
      expect(await first).toBe(false)
      expect(map.vis[fill]).toBe('none')
      for (const id of POLLEN_HIDES) expect(map.vis[id]).toBe('visible')
      expect([chrome.uv, chrome.pollen, st.on]).toEqual([false, false, false])
    })

    it('ends on after off and on again, with one fetch', async () => {
      const map = fakeMap()
      const chrome = fakeChrome()
      const st = {}
      const g = gate()
      const first = set(map, chrome, st, true, g.fetchJSON)
      await set(map, chrome, st, false, g.fetchJSON)
      const second = set(map, chrome, st, true, g.fetchJSON)
      g.resolve()
      expect([await first, await second]).toEqual([true, true])
      expect(map.vis[fill]).toBe('visible')
      expect(g.fetchJSON).toHaveBeenCalledTimes(2)
    })
  })
}

describe('pollen and UV in the layers menu', () => {
  beforeEach(() => { document.body.innerHTML = '' })

  function menu({ stored = null, pollenFetch = fetcher(), uvFetch = fetcher() } = {}) {
    const el = document.createElement('div')
    el.id = 'map'
    document.body.append(el)
    const ui = mountLayers(el, { label: 'Layers' })
    let value = stored && JSON.stringify(stored)
    const storage = { getItem: () => value, setItem: (_, v) => { value = v } }
    const map = fakeMap()
    const chrome = fakeChrome()
    const states = { pollen: {}, uv: {} }
    installLayers(map, ui, {
      labels: {}, caption: 'c', storage,
      views: [
        { id: 'pollen', label: 'Pollen', defaultOff: true, exclusive: 'province', apply: (on) => setPollen(map, cfg, chrome, states.pollen, on, pollenFetch, read) },
        { id: 'uv', label: 'UV', defaultOff: true, exclusive: 'province', apply: (on) => setUV(map, cfg, chrome, states.uv, on, uvFetch) },
      ],
    })
    const box = (id) => ui.fieldset.querySelector(`[data-layer-key="view:${id}"]`)
    return { map, chrome, box, saved: () => JSON.parse(value || '{}'), storageKey: STORAGE_KEY }
  }
  const expectOnly = (m, id) => {
    const other = id === 'uv' ? 'pollen' : 'uv'
    expect([m.box(id).checked, m.box(other).checked]).toEqual([true, false])
    expect([m.saved()[`view:${id}`], m.saved()[`view:${other}`] ?? false]).toEqual([true, false])
    expect([m.chrome[id], m.chrome[other]]).toEqual([true, false])
    expect(m.map.vis[id === 'uv' ? UV_FILL_LAYER_ID : POLLEN_FILL_LAYER_ID]).toBe('visible')
    expect(m.map.vis[id === 'uv' ? POLLEN_FILL_LAYER_ID : UV_FILL_LAYER_ID]).toBe('none')
    for (const layer of POLLEN_HIDES) expect(m.map.vis[layer]).toBe('none')
  }

  it('unticks the other, both ways, and leaves the grid hidden', async () => {
    const m = menu()
    m.box('pollen').click()
    await flush()
    expectOnly(m, 'pollen')
    m.box('uv').click()
    await flush()
    expectOnly(m, 'uv')
    m.box('pollen').click()
    await flush()
    expectOnly(m, 'pollen')
  })

  it('ends on UV alone when UV is ticked while pollen is still fetching', async () => {
    const g = gate()
    const m = menu({ pollenFetch: g.fetchJSON })
    m.box('pollen').click()
    m.box('uv').click()
    await flush()
    g.resolve()
    await flush()
    expectOnly(m, 'uv')
  })

  it('ends on pollen alone when pollen is ticked while UV is still fetching', async () => {
    const g = gate()
    const m = menu({ uvFetch: g.fetchJSON })
    m.box('uv').click()
    m.box('pollen').click()
    await flush()
    g.reject()
    await flush()
    expectOnly(m, 'pollen')
  })

  // A returning reader with UV remembered, on a day with no forecast.
  it('unticks a remembered UV on a 503 and leaves the grid shown', async () => {
    const m = menu({ stored: { 'view:uv': true }, uvFetch: async () => { throw new Error('503') } })
    await flush()
    expect(m.box('uv').checked).toBe(false)
    expect(m.saved()['view:uv']).toBe(false)
    for (const layer of POLLEN_HIDES) expect(m.map.vis[layer]).toBe('visible')
    expect(m.chrome.uv).toBe(false)
  })

  it('keeps only the first when storage has both on', async () => {
    const uvFetch = fetcher()
    const m = menu({ stored: { 'view:pollen': true, 'view:uv': true }, uvFetch })
    await flush()
    expectOnly(m, 'pollen')
    expect(uvFetch).not.toHaveBeenCalled()
  })
})
