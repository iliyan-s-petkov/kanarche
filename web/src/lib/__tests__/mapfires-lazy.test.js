// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { createFiresLazy } from '../mapfires-lazy.js'

const cfg = { t: { fires: { unavailable: 'No fire data', none: 'No signals', note: 'Note' } } }
let chrome, panel
const setup = (load) => {
  const set = vi.fn((on) => on)
  const createFires = vi.fn(() => ({ set }))
  return { set, createFires, load: vi.fn(load ?? (async () => ({ createFires }))) }
}
const lazy = (load) => createFiresLazy({}, {}, cfg, chrome, load)

beforeEach(() => {
  panel = document.createElement('div')
  panel.innerHTML = '<p class="map-layers__warnings"></p>'
  chrome = { layersUI: { panel } }
})

describe('createFiresLazy', () => {
  it('loads nothing until the layer is switched on', async () => {
    const { load } = setup()
    expect(await lazy(load).set(false)).toBe(false)
    expect(load).not.toHaveBeenCalled()
  })

  it('creates the layer once and passes each change on', async () => {
    const { load, set, createFires } = setup()
    const f = lazy(load)
    for (const on of [true, false, true]) expect(await f.set(on)).toBe(on)
    expect(createFires).toHaveBeenCalledTimes(1)
    expect(set.mock.calls).toEqual([[true], [false], [true]])
  })

  it('stays off when switched off during the load', async () => {
    const { load, set } = setup()
    const f = lazy(load)
    const on = f.set(true)
    await f.set(false)
    await on
    expect(set).not.toHaveBeenCalledWith(true)
  })

  it('says there is no data after a failed load, and tries again on the next switch', async () => {
    const error = vi.spyOn(console, 'error').mockImplementation(() => {})
    const { createFires, set } = setup()
    const f = lazy(vi.fn().mockRejectedValueOnce(new Error('offline')).mockResolvedValue({ createFires }))
    expect(await f.set(true)).toBe(true)
    expect(panel.firstElementChild.textContent).toBe('No fire data')
    await f.set(false)
    expect(panel.firstElementChild.textContent).toBe('')
    await f.set(true)
    expect(set).toHaveBeenCalledWith(true)
    error.mockRestore()
  })
})
