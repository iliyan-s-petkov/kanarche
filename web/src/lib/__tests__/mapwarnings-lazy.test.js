import { describe, it, expect, vi } from 'vitest'
import { createWarningsLazy } from '../mapwarnings-lazy.js'

const setup = (load) => {
  const set = vi.fn((on) => on)
  const createWarnings = vi.fn(() => ({ set }))
  return { set, createWarnings, load: vi.fn(load ?? (async () => ({ createWarnings }))) }
}

describe('createWarningsLazy', () => {
  it('loads nothing until the layer is switched on', async () => {
    const { load } = setup()
    expect(await createWarningsLazy({}, {}, {}, load).set(false)).toBe(false)
    expect(load).not.toHaveBeenCalled()
  })

  it('creates the layer once and passes each change on', async () => {
    const { load, set, createWarnings } = setup()
    const map = {}, cfg = {}, chrome = {}
    const w = createWarningsLazy(map, cfg, chrome, load)
    expect(await w.set(true)).toBe(true)
    expect(await w.set(false)).toBe(false)
    expect(await w.set(true)).toBe(true)
    expect(createWarnings).toHaveBeenCalledTimes(1)
    expect(createWarnings).toHaveBeenCalledWith(map, cfg, chrome)
    expect(set.mock.calls).toEqual([[true], [false], [true]])
  })

  it('stays off when switched off during the load', async () => {
    const { load, set } = setup()
    const w = createWarningsLazy({}, {}, {}, load)
    const on = w.set(true)
    await w.set(false)
    await on
    expect(set).not.toHaveBeenCalledWith(true)
  })

  it('keeps the box ticked after a failed load and tries again on the next switch', async () => {
    const error = vi.spyOn(console, 'error').mockImplementation(() => {})
    const { createWarnings, set } = setup()
    const load = vi.fn().mockRejectedValueOnce(new Error('offline')).mockResolvedValue({ createWarnings })
    const w = createWarningsLazy({}, {}, {}, load)
    expect(await w.set(true)).toBe(true)
    expect(error).toHaveBeenCalled()
    await w.set(true)
    expect(set).toHaveBeenCalledWith(true)
    error.mockRestore()
  })
})
