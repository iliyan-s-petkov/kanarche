// @vitest-environment jsdom
import { describe, it, expect, vi, afterEach } from 'vitest'
import { createSensorFramesLazy } from '../sensorframes-lazy.js'
import { setSensorCard } from '../sensorcard.js'
import { panelDock } from '../paneldock.svelte.js'

function fakeModule() {
  const make = () => ({ setFull: vi.fn(), sync: vi.fn(), follow: vi.fn(() => vi.fn()), onLayout: vi.fn(() => vi.fn()) })
  const sheet = make()
  const dock = make()
  return { sheet, dock, mod: { createSensorSheet: vi.fn(() => sheet), createSideDock: vi.fn(() => dock) } }
}

// A MediaQueryList the test can flip.
function viewport(wide) {
  const mq = Object.assign(new EventTarget(), { matches: wide })
  window.matchMedia = () => mq
  return (next) => { mq.matches = next; mq.dispatchEvent(new Event('change')) }
}

const settle = () => new Promise((r) => setTimeout(r, 0))
const vs = { sensorId: 101 }

describe('createSensorFramesLazy', () => {
  afterEach(() => {
    delete window.matchMedia
    setSensorCard(null)
    delete panelDock.reveal
  })

  it('loads nothing while no sensor card is open, or on a narrow screen outside fullscreen', async () => {
    const load = vi.fn()
    viewport(true)
    createSensorFramesLazy(document.createElement('div'), {}, {}, load).dock.follow(vs, () => null)
    viewport(false)
    setSensorCard({ open: true })
    createSensorFramesLazy(document.createElement('div'), {}, {}, load).dock.follow(vs, () => null)
    await settle()
    expect(load).not.toHaveBeenCalled()
  })

  it('creates both once, hands on follow and onLayout, and does not scroll for a deep link', async () => {
    viewport(true)
    setSensorCard({ open: true })
    const { sheet, dock, mod } = fakeModule()
    panelDock.reveal = vi.fn()
    const f = createSensorFramesLazy(document.createElement('div'), {}, {}, async () => mod)
    const onHeight = vi.fn()
    f.dock.onLayout(onHeight)
    f.sheet.follow(vs, () => null)
    f.dock.follow(vs, () => null)
    await settle()
    expect(mod.createSideDock).toHaveBeenCalledTimes(1)
    expect(dock.onLayout).toHaveBeenCalledWith(onHeight)
    expect(sheet.follow).toHaveBeenCalledTimes(1)
    expect(dock.follow).toHaveBeenCalledTimes(1)
    expect(panelDock.reveal).not.toHaveBeenCalled()
  })

  it('runs the missed scroll when the sensor was picked after the page opened', async () => {
    const widen = viewport(false)
    const { mod } = fakeModule()
    panelDock.reveal = vi.fn()
    const f = createSensorFramesLazy(document.createElement('div'), {}, {}, async () => mod)
    const state = { sensorId: null }
    f.dock.follow(state, () => null)
    state.sensorId = 101
    setSensorCard({ open: true })
    widen(true)
    await settle()
    expect(panelDock.reveal).toHaveBeenCalledTimes(1)
  })

  it('keeps fullscreen off when it was left again during the load', async () => {
    viewport(false)
    setSensorCard({ open: true })
    const { sheet, dock, mod } = fakeModule()
    let release
    const f = createSensorFramesLazy(document.createElement('div'), {}, {}, () => new Promise((r) => { release = () => r(mod) }))
    f.sheet.setFull(true)
    f.sheet.setFull(false)
    release()
    await settle()
    expect(sheet.setFull).not.toHaveBeenCalled()
    expect(dock.setFull).not.toHaveBeenCalled()
  })

  it('logs a failed load and tries again on the next trigger', async () => {
    viewport(false)
    setSensorCard({ open: true })
    const err = vi.spyOn(console, 'error').mockImplementation(() => {})
    const { sheet, mod } = fakeModule()
    const load = vi.fn().mockRejectedValueOnce(new Error('404')).mockResolvedValue(mod)
    const f = createSensorFramesLazy(document.createElement('div'), {}, {}, load)
    f.sheet.setFull(true)
    await settle()
    expect(err).toHaveBeenCalled()
    f.sheet.setFull(true)
    await settle()
    expect(sheet.setFull).toHaveBeenCalledWith(true)
    err.mockRestore()
  })
})
