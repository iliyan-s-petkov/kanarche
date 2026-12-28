// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { createGasNoteLazy } from '../mapgas-lazy.js'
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
