// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'

vi.mock('maplibre-gl', () => ({
  Marker: class {
    constructor({ element }) { this.element = element }
    setLngLat(at) { this.at = at; return this }
    addTo(map) { map.canvasBox.append(this.element); return this }
    remove() { this.element.remove() }
  },
}))

const { createWarnings } = await import('../mapwarnings.js')
const { addWarningLayers, WARNINGS_CASING_LAYER_ID, WARNINGS_LINE_LAYER_ID, WARNINGS_SOURCE_ID } = await import('../mapwarnings-lazy.js')
const { readWarningTexts } = await import('../warningtexts.js')
const { REFRESH_MS, STALE_MS } = await import('../warnings.js')

const NOW = Date.parse('2026-12-22T10:00:00Z')
const warning = (over = {}) => ({
  level: 3, areas: ['smolyan-oblast'],
  sent: '2026-12-21T10:00:00Z', onset: '2026-12-21T22:00:01Z', expires: '2026-12-22T22:00:00Z',
  bg: { headline: 'Валежи', description: 'Вятър' }, en: { headline: 'Rain', description: 'Wind' },
  ...over,
})
const geometry = { type: 'Polygon', coordinates: [[[24, 41], [25, 41], [25, 42], [24, 42], [24, 41]]] }
const boundaries = {
  type: 'FeatureCollection',
  features: [['smolyan-oblast', 'Smolyan'], ['kardzhali-oblast', 'Kardzhali'], ['vidin-oblast', 'Vidin']]
    .map(([slug, name]) => ({ type: 'Feature', geometry, properties: { slug, name_en: name, name_bg: name } })),
}
const cfg = {
  lang: 'en',
  t: {
    close: 'Close',
    warnings: readWarningTexts({
      tWarningsTitle: 'Warning: {level} level', tWarningsLevelYellow: 'yellow', tWarningsLevelOrange: 'orange', tWarningsLevelRed: 'red',
      tWarningsTime: '{from} to {to}', tWarningsSource: '{sent} {link}', warningsUrl: 'https://www.meteoalarm.org', tWarningsProvince: '{name} Province',
    }),
  },
}

function fakeMap() {
  const box = document.createElement('div')
  const canvasBox = document.createElement('div')
  const canvas = document.createElement('canvas')
  canvas.tabIndex = 0
  canvasBox.append(canvas)
  box.append(canvasBox)
  document.body.append(box)
  const handlers = {}
  const map = {
    canvasBox, vis: {}, data: {}, layers: [], handlers, clicked: vi.fn(),
    getContainer: () => box,
    getCanvas: () => canvas,
    addSource: vi.fn(),
    addLayer: (l) => map.layers.push(l),
    getSource: (id) => ({ setData: (d) => { map.data[id] = d } }),
    setLayoutProperty: (id, k, v) => { map.vis[id] = v },
    project: () => ({ x: 400, y: 300 }),
    on: (name, fn) => { (handlers[name] ??= new Set()).add(fn) },
    off: (name, fn) => { handlers[name]?.delete(fn) },
  }
  // MapLibre turns a click anywhere in its canvas box into a map click.
  canvasBox.addEventListener('click', () => { map.clicked(); for (const fn of handlers.click ?? []) fn({}) })
  return map
}

let map, chrome, answer, load, fetchJSON, layer
const flush = () => vi.advanceTimersByTimeAsync(0)
const buttons = () => [...map.canvasBox.querySelectorAll('button')]
const card = () => map.getContainer().querySelector('.warning-card')
const start = async (warnings) => {
  answer = async () => ({ warnings })
  layer = createWarnings(map, cfg, chrome, { load, fetchJSON })
  expect(layer.set(true)).toBe(true)
  await flush()
}

beforeEach(() => {
  vi.useFakeTimers({ now: NOW })
  document.body.replaceChildren()
  map = fakeMap()
  chrome = { note: null, showWarningsNote(on) { this.note = on } }
  load = vi.fn(() => answer())
  fetchJSON = vi.fn(async () => boundaries)
})
afterEach(() => {
  layer?.set(false)
  vi.useRealTimers()
})

describe('addWarningLayers', () => {
  it('draws a casing under a line coloured by level, and no fill', () => {
    addWarningLayers(map, (name) => ` ${name} `)
    expect(map.layers.map((l) => [l.id, l.type])).toEqual([[WARNINGS_CASING_LAYER_ID, 'line'], [WARNINGS_LINE_LAYER_ID, 'line']])
    expect(map.layers[1].paint['line-color']).toEqual(['match', ['get', 'level'], 4, '--weather-red', 3, '--weather-orange', '--weather-yellow'])
    expect(map.layers[0].paint['line-width']).toBeGreaterThan(map.layers[1].paint['line-width'])
  })
})

describe('the warnings layer', () => {
  it('draws one named triangle and one border per warned province', async () => {
    await start([warning({ level: 2 }), warning({ level: 4, areas: ['smolyan-oblast', 'kardzhali-oblast'] })])
    expect(buttons().map((b) => b.getAttribute('aria-label'))).toEqual(['Warning: red level, Smolyan Province', 'Warning: red level, Kardzhali Province'])
    expect(map.data[WARNINGS_SOURCE_ID].features.map((f) => f.properties)).toEqual([
      { slug: 'smolyan-oblast', level: 4 }, { slug: 'kardzhali-oblast', level: 4 },
    ])
    expect(map.vis[WARNINGS_LINE_LAYER_ID]).toBe('visible')
    expect(chrome.note).toBe(false)
  })
  it('says there are none only after an empty answer, and then asks for no boundaries', async () => {
    await start([])
    expect(chrome.note).toBe(true)
    expect(fetchJSON).not.toHaveBeenCalled()
    layer.set(false)
    expect(chrome.note).toBe(false)
  })
  it('says nothing and draws nothing while the service fails', async () => {
    answer = async () => { throw new Error('503') }
    layer = createWarnings(map, cfg, chrome, { load, fetchJSON })
    layer.set(true)
    await flush()
    expect(chrome.note).toBe(false)
    expect(buttons()).toEqual([])
  })
  it('clears after seven minutes without a good answer, and does not call that an all-clear', async () => {
    await start([warning()])
    buttons()[0].click()
    answer = async () => { throw new Error('503') }
    await vi.advanceTimersByTimeAsync(STALE_MS)
    expect(buttons()).toEqual([])
    expect(card().hidden).toBe(true)
    expect(map.data[WARNINGS_SOURCE_ID].features).toEqual([])
    expect(chrome.note).toBe(false)
  })
  it('tries again at the next refresh when the boundaries fail', async () => {
    fetchJSON.mockRejectedValueOnce(new Error('503'))
    await start([warning()])
    expect(buttons()).toHaveLength(0)
    await vi.advanceTimersByTimeAsync(REFRESH_MS)
    expect(buttons()).toHaveLength(1)
  })
  it('stays off when switched off while the boundaries load', async () => {
    let open
    fetchJSON.mockImplementation(() => new Promise((resolve) => { open = () => resolve(boundaries) }))
    await start([warning()])
    expect(layer.set(false)).toBe(false)
    open()
    await flush()
    expect(buttons()).toEqual([])
    expect(load).toHaveBeenCalledTimes(1)
  })
  it('switches off and on again', async () => {
    await start([warning()])
    layer.set(false)
    expect(buttons()).toEqual([])
    expect(map.vis[WARNINGS_LINE_LAYER_ID]).toBe('none')
    layer.set(true)
    await flush()
    expect(buttons()).toHaveLength(1)
    expect(fetchJSON).toHaveBeenCalledTimes(1)
  })
})

describe('the warning card', () => {
  it('opens on a click with every warning of the province, highest first, and keeps the click from the map', async () => {
    await start([warning({ level: 2, en: { headline: 'Fog', description: '' } }), warning({ level: 4 })])
    buttons()[0].click()
    expect(map.clicked).not.toHaveBeenCalled()
    expect(card().hidden).toBe(false)
    expect(card().getAttribute('role')).toBe('dialog')
    expect(card().getAttribute('aria-label')).toBe('Smolyan Province')
    expect([...card().querySelectorAll('.warning__title')].map((e) => e.textContent)).toEqual(['Warning: red level', 'Warning: yellow level'])
    expect(card().contains(document.activeElement)).toBe(true)
    expect(buttons()[0].getAttribute('aria-expanded')).toBe('true')
  })
  it('closes on Escape and on its button, and hands focus back to the triangle', async () => {
    await start([warning()])
    const [triangle] = buttons()
    triangle.click()
    document.activeElement.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true }))
    expect(card().hidden).toBe(true)
    expect(document.activeElement).toBe(triangle)
    expect(triangle.getAttribute('aria-expanded')).toBe('false')
    triangle.click()
    card().querySelector('button').click()
    expect(card().hidden).toBe(true)
    expect(document.activeElement).toBe(triangle)
  })
  it('closes on a click on the map', async () => {
    await start([warning()])
    buttons()[0].click()
    map.getCanvas().dispatchEvent(new MouseEvent('click', { bubbles: true }))
    expect(card().hidden).toBe(true)
  })
  it('keeps the triangle, its focus and the open card through a refresh', async () => {
    await start([warning({ level: 2 })])
    const [triangle] = buttons()
    triangle.click()
    answer = async () => ({ warnings: [warning({ level: 4 })] })
    await vi.advanceTimersByTimeAsync(REFRESH_MS)
    expect(buttons()[0]).toBe(triangle)
    expect(triangle.getAttribute('aria-label')).toBe('Warning: red level, Smolyan Province')
    expect(card().textContent).toContain('red level')
    expect(card().contains(document.activeElement)).toBe(true)
  })
  it('closes with the last warning of its province and leaves focus on the map', async () => {
    await start([warning()])
    buttons()[0].click()
    answer = async () => ({ warnings: [] })
    await vi.advanceTimersByTimeAsync(REFRESH_MS)
    expect(card().hidden).toBe(true)
    expect(document.activeElement).toBe(map.getCanvas())
    expect(chrome.note).toBe(true)
  })
})

describe('hovering a triangle', () => {
  const tip = () => map.getContainer().querySelector('.hex-tip')
  const fire = (el, type, bubbles) => el.dispatchEvent(new MouseEvent(type, { bubbles }))

  it('names the warning at once and keeps the pointer from the cell underneath', async () => {
    await start([warning()])
    const moved = vi.fn()
    map.canvasBox.addEventListener('mousemove', moved)
    const [pin] = buttons()
    fire(pin, 'mouseenter', false)
    fire(pin, 'mousemove', true)
    expect(moved).not.toHaveBeenCalled()
    expect(tip().hidden).toBe(false)
    expect(tip().textContent).toBe('Warning: orange level, Smolyan Province')
    fire(pin, 'mouseleave', false)
    expect(tip().hidden).toBe(true)
    fire(map.getCanvas(), 'mousemove', true)
    expect(moved).toHaveBeenCalledTimes(1)
  })
  it('gives way to the open card', async () => {
    await start([warning()])
    const [pin] = buttons()
    fire(pin, 'mouseenter', false)
    pin.click()
    expect(tip().hidden).toBe(true)
    fire(pin, 'mouseenter', false)
    expect(tip().hidden).toBe(true)
  })
  it('goes with a triangle removed under the pointer', async () => {
    await start([warning()])
    fire(buttons()[0], 'mouseenter', false)
    layer.set(false)
    await flush()
    expect(buttons()).toEqual([])
    expect(tip().hidden).toBe(true)
  })
})
