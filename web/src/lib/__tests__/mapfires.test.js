// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'

class Marker {
  constructor({ element }) { this.element = element }
  setLngLat(at) { this.at = at; return this }
  addTo(map) { map.canvasBox.append(this.element); return this }
  remove() { this.element.remove() }
}

const { createFires, FIRES_LAYER_ID, FIRES_SOURCE_ID, REFRESH_MS } = await import('../mapfires.js')
const { readFireTexts } = await import('../firetexts.js')

const fire = (over = {}) => ({
  lat: 42, lon: 25, detected: '2026-07-27T11:53:00Z', satellite: 'NOAA-20', confidence: 'nominal', frp: 67.58, static: false, ...over,
})
const texts = readFireTexts({
  tViewFires: 'Fires', tFiresNote: 'Note', tFiresNone: 'None', tFiresUnavailable: 'Unavailable', tFiresTitle: 'Signal',
  tFiresDetected: 'Detected: {time}', tFiresSatellite: 'Satellite: {name}', tFiresConfidence: 'Confidence: {level}',
  tFiresConfidenceNominal: 'nominal', tFiresConfidenceHigh: 'high', tFiresPower: 'Power: {value} MW',
  tFiresNotConfirmed: 'Not confirmed. Call 112.', tFiresStatic: 'Repeats.', tFiresSource: 'NASA',
})

// 100 px per degree: 25 E, 42 N is the middle of a 1000 x 600 map.
function fakeMap() {
  const box = document.createElement('div')
  Object.defineProperties(box, { clientWidth: { value: 1000 }, clientHeight: { value: 600 } })
  const canvasBox = document.createElement('div')
  const canvas = document.createElement('canvas')
  canvas.tabIndex = 0
  canvasBox.append(canvas)
  box.append(canvasBox)
  document.body.append(box)
  const handlers = {}
  const map = {
    canvasBox, canvas, layers: [], data: {}, clicked: vi.fn(), shift: 0,
    getContainer: () => box,
    getCanvas: () => canvas,
    getCanvasContainer: () => canvasBox,
    addImage: vi.fn(),
    addSource: (id, s) => { map.data[id] = s.data },
    addLayer: (l) => map.layers.push(l),
    getSource: (id) => ({ setData: (d) => { map.data[id] = d } }),
    project: ([lon, lat]) => ({ x: 500 + (lon - 25) * 100 + map.shift, y: 300 - (lat - 42) * 100 }),
    on: (name, fn) => { if (typeof fn === 'function') (handlers[name] ??= new Set()).add(fn) },
    off: (name, fn) => { handlers[name]?.delete(fn) },
    fire: (name) => { for (const fn of handlers[name] ?? []) fn({}) },
  }
  canvasBox.addEventListener('click', () => { map.clicked(); map.fire('click') })
  return map
}

let map, state, say, load, layer, cfg
const flush = () => vi.advanceTimersByTimeAsync(0)
const drawn = () => map.data[FIRES_SOURCE_ID].features
const card = () => map.getContainer().querySelector('.warning-card')
const lines = () => [...card().querySelectorAll('.warning > p')].map((p) => p.textContent)
const pin = () => map.canvasBox.querySelector('button')
const press = (el, key) => el.dispatchEvent(new KeyboardEvent('keydown', { key, bubbles: true, cancelable: true }))
const tap = (x, y, from = [x, y]) => {
  map.canvas.dispatchEvent(new MouseEvent('mousedown', { clientX: from[0], clientY: from[1], bubbles: true }))
  map.canvas.dispatchEvent(new MouseEvent('click', { clientX: x, clientY: y, bubbles: true }))
}
const start = async (body) => {
  load.mockImplementation(async () => body)
  layer = createFires(map, state, cfg, say, Marker, { load, image: () => ({}) })
  layer.set(true)
  await flush()
}

beforeEach(() => {
  vi.useFakeTimers()
  document.body.replaceChildren()
  map = fakeMap()
  state = {}
  say = vi.fn()
  load = vi.fn()
  cfg = { lang: 'en', t: { close: 'Close', fires: texts } }
})
afterEach(() => {
  layer?.set(false)
  vi.useRealTimers()
})

describe('what the menu says', () => {
  it('draws the detections and shows the note', async () => {
    await start({ fires: [fire(), fire({ lon: 26, static: true })] })
    expect(map.layers.map((l) => l.id)).toEqual([FIRES_LAYER_ID])
    expect(drawn().map((f) => f.properties.static)).toEqual([false, true])
    expect(say).toHaveBeenLastCalledWith('Note')
  })

  it('says there are none only after an empty list', async () => {
    await start({ fires: [] })
    expect(say).toHaveBeenLastCalledWith('None', 'Note')
  })

  it.each([
    ['no body', null], ['no list', { satellites: [] }], ['a list that is no list', { fires: {} }], ['a broken row', { fires: [fire({ detected: 'x' })] }], ['a row without a place', { fires: [fire({ lat: null })] }],
  ])('says the data is unavailable for %s', async (_, body) => {
    await start(body)
    expect(say).toHaveBeenLastCalledWith('Unavailable')
    expect(drawn()).toEqual([])
  })

  it('takes the flames down when a refresh fails, and recovers', async () => {
    await start({ fires: [fire()] })
    load.mockRejectedValueOnce(new Error('503'))
    await vi.advanceTimersByTimeAsync(REFRESH_MS)
    expect(drawn()).toEqual([])
    expect(say).toHaveBeenLastCalledWith('Unavailable')
    await vi.advanceTimersByTimeAsync(REFRESH_MS)
    expect(drawn()).toHaveLength(1)
  })

  it('drops an answer that lands after the layer went off', async () => {
    await start({ fires: [fire()] })
    layer.set(false)
    layer.set(true)
    layer.set(false)
    await flush()
    expect(drawn()).toEqual([])
    expect(say).toHaveBeenLastCalledWith()
    const asked = load.mock.calls.length
    await vi.advanceTimersByTimeAsync(REFRESH_MS * 2)
    expect(load).toHaveBeenCalledTimes(asked)
  })
})

describe('the card', () => {
  it('opens within 22 px and keeps the click from the map', async () => {
    await start({ fires: [fire()] })
    tap(500, 323)
    expect(card().hidden).toBe(true)
    expect(map.clicked).toHaveBeenCalledTimes(1)
    tap(500, 321)
    expect(card().hidden).toBe(false)
    expect(map.clicked).toHaveBeenCalledTimes(1)
    expect(card().getAttribute('aria-label')).toBe('Signal')
    expect(lines()).toEqual(['Detected: 27 Jul 2026, 14:53', 'Satellite: NOAA-20', 'Confidence: nominal', 'Power: 67.58 MW', 'Not confirmed. Call 112.', 'NASA'])
  })

  it('writes the Bulgarian date and decimal comma', async () => {
    cfg.lang = 'bg'
    await start({ fires: [fire()] })
    tap(500, 300)
    expect(lines()[0]).toBe('Detected: 27.07.2026 г., 14:53')
    expect(lines()[3]).toBe('Power: 67,58 MW')
  })

  it('adds the repeating-place line for an industrial spot and keeps the 112 line', async () => {
    await start({ fires: [fire({ static: true })] })
    tap(500, 300)
    expect(lines().slice(4)).toEqual(['Repeats.', 'Not confirmed. Call 112.', 'NASA'])
  })

  it('shows API strings as text', async () => {
    await start({ fires: [fire({ satellite: '<img src=x>' })] })
    tap(500, 300)
    expect(card().querySelector('img')).toBeNull()
    expect(lines()[1]).toBe('Satellite: <img src=x>')
  })

  it('picks the nearest of two flames', async () => {
    await start({ fires: [fire({ frp: 1 }), fire({ lon: 25.2, frp: 2 })] })
    tap(512, 300)
    expect(lines()[3]).toBe('Power: 2 MW')
  })

  it('ignores the click that ends a drag', async () => {
    await start({ fires: [fire()] })
    tap(500, 300, [460, 300])
    expect(card().hidden).toBe(true)
  })

  it('closes when a refresh no longer has its detection, and stays for one that does', async () => {
    await start({ fires: [fire()] })
    tap(500, 300)
    await vi.advanceTimersByTimeAsync(REFRESH_MS)
    expect(card().hidden).toBe(false)
    load.mockResolvedValue({ fires: [fire({ lon: 26 })] })
    await vi.advanceTimersByTimeAsync(REFRESH_MS)
    expect(card().hidden).toBe(true)
  })
})

describe('the keyboard', () => {
  it('has one stop, moves between flames with the arrows, and gives the focus back on Escape', async () => {
    await start({ fires: [fire({ lon: 26, frp: 2 }), fire({ frp: 1 }), fire({ lon: 40 })] })
    expect(map.canvasBox.querySelectorAll('button')).toHaveLength(1)
    expect(pin().getAttribute('aria-label')).toBe('Signal, Detected: 27 Jul 2026, 14:53')
    pin().focus()
    press(pin(), 'ArrowRight')
    // The flame at 40 E is outside the map, so the last one stays.
    press(pin(), 'ArrowRight')
    pin().click()
    expect(lines()[3]).toBe('Power: 2 MW')
    expect(document.activeElement).toBe(card())
    expect(pin().getAttribute('aria-expanded')).toBe('true')
    press(document.activeElement, 'Escape')
    expect(card().hidden).toBe(true)
    expect(document.activeElement).toBe(pin())
  })

  it('has no stop when no flame is in view', async () => {
    await start({ fires: [fire()] })
    map.shift = 5000
    map.fire('moveend')
    expect(pin()).toBeNull()
  })
})

describe('the replay', () => {
  it('hides the flames and the card, and brings the flames back', async () => {
    await start({ fires: [fire()] })
    tap(500, 300)
    state.replayOpen = true
    state.onReplay()
    expect(drawn()).toEqual([])
    expect(card().hidden).toBe(true)
    expect(pin()).toBeNull()
    await vi.advanceTimersByTimeAsync(REFRESH_MS)
    expect(drawn()).toEqual([])
    state.replayOpen = false
    state.onReplay()
    expect(drawn()).toHaveLength(1)
  })
})
