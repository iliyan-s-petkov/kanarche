// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { createGasDiamondsLazy, createGasNoteLazy } from '../mapgas-lazy.js'
import * as real from '../mapgas.js'
import { readState, writeState, installLayers } from '../maplayers.js'

const coverage = { 'sensor.community': { P2: 900 }, eea: { NO2: 17, P2: 30 } }

function setup() {
  const el = document.createElement('div')
  document.body.replaceChildren(el)
  const map = { getContainer: () => el, getCanvas: () => el }
  const load = vi.fn(() => Promise.resolve(real))
  const update = createGasNoteLazy(map, { t: { gasNote: 'Only official stations', close: 'Close' } }, load)
  const note = () => el.querySelector('.map-gas-note')
  return { el, load, update, note }
}

// This jsdom has no localStorage of its own.
beforeEach(() => {
  const m = new Map()
  vi.stubGlobal('localStorage', { getItem: (k) => m.get(k) ?? null, setItem: (k, v) => m.set(k, v), removeItem: (k) => m.delete(k) })
})

describe('the gas note', () => {
  it('loads and shows only for a gas that no citizen sensor has', async () => {
    const { load, update, note } = setup()
    await update(coverage, 'P2')
    // Not a gas: the note's text would be wrong, whatever the coverage says.
    await update(coverage, 'humidity')
    await update({ 'sensor.community': { NO2: 1 } }, 'NO2')
    expect(load).not.toHaveBeenCalled()
    // Still true while the community network is silent or the count is missing.
    for (const c of [coverage, { 'sensor.community': {}, eea: { NO2: 17 } }, null]) {
      await update(c, 'NO2')
      expect(note().hidden).toBe(false)
      expect(note().querySelector('[role="status"]').textContent).toBe('Only official stations')
      await update(coverage, 'P2')
      expect(note().hidden).toBe(true)
    }
  })

  it('stays dismissed, for this map and the next visit', async () => {
    const first = setup()
    await first.update(coverage, 'NO2')
    const close = first.note().querySelector('button')
    expect(close.getAttribute('aria-label')).toBe('Close')
    close.click()
    expect(first.note().hidden).toBe(true)
    await first.update(coverage, 'O3')
    expect(first.note().hidden).toBe(true)
    const next = setup()
    await next.update(coverage, 'NO2')
    expect(next.load).not.toHaveBeenCalled()
  })

  // The layers menu holds the state it read at install and writes it back whole.
  it('is not forgotten when a layer is toggled afterwards', () => {
    const fieldset = document.createElement('fieldset')
    const ui = { fieldset, caption: document.createElement('p'), button: document.createElement('button'), el: document.createElement('div'), root: document.createElement('div') }
    installLayers({ getStyle: () => ({ layers: [] }) }, ui, { labels: {}, caption: '', views: [{ id: 'x', label: 'X', apply: (on) => on }] })
    writeState({ ...readState(), 'gas-note': false })
    document.body.replaceChildren(fieldset) // a detached checkbox fires no change event
    fieldset.querySelector('input').click()
    expect(readState()['view:x']).toBe(false)
    expect(readState()['gas-note']).toBe(false)
  })
})

describe('the gas diamonds', () => {
  const stations = [{ code: 'A' }]
  function wire(fetchJSON) {
    const set = vi.fn()
    const load = vi.fn(async () => ({ createGasDiamonds: () => ({ set }) }))
    const state = { window: '', replayOpen: false }
    const cfg = { metric: 'NO2' }
    return { set, load, state, cfg, draw: createGasDiamondsLazy({}, state, cfg, load, fetchJSON) }
  }

  it('asks for the stations only for a gas', async () => {
    const fetchJSON = vi.fn(async () => ({ stations }))
    const { cfg, load, set, draw } = wire(fetchJSON)
    cfg.metric = 'P2'
    await draw()
    expect(load).not.toHaveBeenCalled()
    expect(fetchJSON).not.toHaveBeenCalled()
    cfg.metric = 'NO2'
    await draw()
    expect(fetchJSON).toHaveBeenCalledWith('/api/v1/stations')
    expect(set).toHaveBeenLastCalledWith(stations)
  })

  // The answer holds the latest values and no replay frame or average.
  it('gives the hexagons back during a replay, for an average and for PM', async () => {
    const { cfg, state, set, draw } = wire(async () => ({ stations }))
    for (const [on, off] of [
      [() => { state.replayOpen = false }, () => { state.replayOpen = true }],
      [() => { state.window = '' }, () => { state.window = '24h' }],
      [() => { cfg.metric = 'NO2' }, () => { cfg.metric = 'P2' }],
    ]) {
      await draw()
      expect(set).toHaveBeenLastCalledWith(stations)
      off()
      // Not awaited: the grid must be back before a replay paints its first frame.
      draw()
      expect(set).toHaveBeenLastCalledWith(null)
      on()
    }
  })

  it('gives the hexagons back when the request fails or the answer is not a list', async () => {
    const error = vi.spyOn(console, 'error').mockImplementation(() => {})
    const answers = [{ stations }, new Error('503'), { stations }, {}]
    const { set, draw } = wire(async () => {
      const a = answers.shift()
      if (a instanceof Error) throw a
      return a
    })
    for (const want of [stations, null, stations, null]) {
      await draw()
      expect(set).toHaveBeenLastCalledWith(want)
    }
    expect(error).toHaveBeenCalledTimes(2)
    error.mockRestore()
  })

  it('drops an answer that lands after the metric changed', async () => {
    let land
    const { cfg, set, draw } = wire(() => new Promise((resolve) => { land = resolve }))
    const first = draw()
    await vi.waitFor(() => expect(land).toBeTruthy())
    cfg.metric = 'P2'
    await draw()
    land({ stations })
    await first
    expect(set).not.toHaveBeenCalledWith(stations)
  })

  it('ignores a failure that lands after a newer answer', async () => {
    const error = vi.spyOn(console, 'error').mockImplementation(() => {})
    let fail
    const answers = [new Promise((_, reject) => { fail = reject }), { stations }]
    const { set, draw } = wire(async () => answers.shift())
    const first = draw()
    await draw()
    fail(new Error('aborted'))
    await first
    expect(set).toHaveBeenLastCalledWith(stations)
    error.mockRestore()
  })
})
