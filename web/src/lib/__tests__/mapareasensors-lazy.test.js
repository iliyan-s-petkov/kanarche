import { describe, it, expect, vi } from 'vitest'
import { installAreaSensorsLazy } from '../mapareasensors-lazy.js'

const settle = () => new Promise((r) => setTimeout(r, 0))

describe('installAreaSensorsLazy', () => {
  it('installs after the load and forwards stop', async () => {
    const stop = vi.fn()
    const mod = { installAreaSensors: vi.fn(() => stop) }
    const opts = {}
    const dispose = installAreaSensorsLazy(opts, async () => mod)
    await settle()
    expect(mod.installAreaSensors).toHaveBeenCalledWith(opts)
    dispose()
    expect(stop).toHaveBeenCalledTimes(1)
  })

  it('installs nothing when stopped during the load', async () => {
    const mod = { installAreaSensors: vi.fn() }
    installAreaSensorsLazy({}, async () => mod)()
    await settle()
    expect(mod.installAreaSensors).not.toHaveBeenCalled()
  })

  it('logs a failed load', async () => {
    const err = vi.spyOn(console, 'error').mockImplementation(() => {})
    installAreaSensorsLazy({}, async () => { throw new Error('404') })
    await settle()
    expect(err).toHaveBeenCalled()
    err.mockRestore()
  })
})
