// @vitest-environment jsdom
import { describe, it, expect, beforeEach, vi } from 'vitest'
import { createViewState } from '../viewstate.svelte.js'
import {
  CITIZEN_SOURCE, OFFICIAL_SOURCE, getSources, setSourceEnabled, resetSourceFilterForTests,
} from '../sourcefilter.svelte.js'

const opts = { metrics: ['P1', 'P2', 'temperature'], defaultMetric: 'P2' }

beforeEach(() => {
  history.replaceState(null, '', '/area/sofia')
  resetSourceFilterForTests()
})

describe('createViewState', () => {
  it('adopts the hash present at construction', () => {
    history.replaceState(null, '', '/area/sofia#metric=P1&sensor=42')
    const vs = createViewState(opts)
    expect(vs.metric).toBe('P1')
    expect(vs.sensorId).toBe(42)
    vs.destroy()
  })

  // A metric switch is a view setting, not a destination: five toggles must not
  // put five entries in the back stack for the visitor to press Back through.
  it('switches metric without growing the history stack', () => {
    const vs = createViewState(opts)
    const before = history.length
    vs.setMetric('P1')
    vs.setMetric('temperature')
    expect(history.length).toBe(before)
    expect(location.hash).toBe('#metric=temperature')
    vs.destroy()
  })

  // Opening a sensor IS a destination: Back must close the panel.
  it('pushes a history entry when a sensor opens', () => {
    const vs = createViewState(opts)
    const before = history.length
    vs.openSensor(42)
    expect(history.length).toBe(before + 1)
    expect(location.hash).toBe('#sensor=42')
    vs.destroy()
  })

  it('clears the hash entirely when returning to the default state', () => {
    const vs = createViewState(opts)
    vs.setMetric('P1')
    vs.setMetric('P2')
    expect(location.hash).toBe('')
    vs.destroy()
  })

  it('follows an external hash change', () => {
    const vs = createViewState(opts)
    history.replaceState(null, '', '#metric=temperature')
    dispatchEvent(new HashChangeEvent('hashchange'))
    expect(vs.metric).toBe('temperature')
    vs.destroy()
  })

  it('stops listening after destroy', () => {
    const vs = createViewState(opts)
    vs.destroy()
    history.replaceState(null, '', '#metric=temperature')
    dispatchEvent(new HashChangeEvent('hashchange'))
    expect(vs.metric).toBe('P2')
  })

  // Real browsers never fire hashchange synchronously from pushState/
  // replaceState, so jsdom can't exercise the `writing` re-entrancy guard the
  // way the rest of this file does. This fake `win` (the injection seam
  // createViewState accepts specifically so callers aren't stuck with real
  // `window`) stands in for a platform that *does* echo synchronously, and
  // does so with the hash still holding its OLD value — the worst case the
  // guard exists to make harmless. Without the guard, that reentrant call
  // would re-parse the stale hash and revert `metric` mid-write.
  it('ignores a reentrant hashchange fired synchronously from its own write', () => {
    let listener
    const win = {
      location: { pathname: '/area/sofia', search: '', hash: '' },
      addEventListener: (_type, fn) => { listener = fn },
      removeEventListener: () => { listener = null },
      history: {
        pushState: (_state, _title, url) => applyUrl(url),
        replaceState: (_state, _title, url) => applyUrl(url),
      },
    }
    function applyUrl(url) {
      if (listener) listener() // reentrant echo, hash not yet updated
      const i = url.indexOf('#')
      win.location.hash = i === -1 ? '' : url.slice(i)
    }

    const vs = createViewState({ ...opts, win })
    vs.setMetric('P1')
    expect(vs.metric).toBe('P1')
    vs.destroy()
  })

  // Real browsers enforce a pushState/replaceState rate limit and can throw
  // SecurityError. If `writing` were left true after a throw, the store would
  // silently stop reacting to every future hashchange — Back/Forward and
  // external hash links going dead with nothing surfaced. This fake `win`
  // makes replaceState throw to prove the guard is still cleared afterwards.
  it('keeps listening after a history write throws', () => {
    let listener
    const win = {
      location: { pathname: '/area/sofia', search: '', hash: '' },
      addEventListener: (_type, fn) => { listener = fn },
      removeEventListener: () => { listener = null },
      history: {
        pushState: () => { throw new DOMException('rate limited', 'SecurityError') },
        replaceState: () => { throw new DOMException('rate limited', 'SecurityError') },
      },
    }

    const vs = createViewState({ ...opts, win })
    expect(() => vs.setMetric('P1')).toThrow()

    // An external hash change after the throw must still be observed — proof
    // that `writing` was cleared, not left stuck true.
    win.location.hash = '#metric=temperature'
    listener()
    expect(vs.metric).toBe('temperature')
    vs.destroy()
  })

  it('adopts the hash-restored sources on init', () => {
    history.replaceState(null, '', '/area/sofia#layers=official')
    const vs = createViewState(opts)
    expect(getSources()).toEqual(new Set([OFFICIAL_SOURCE]))
    vs.destroy()
  })

  // One flow, matching the brief: init restricted to official, disabling it
  // reaches the empty set (written as 'none'), then an external hashchange
  // to community must update sources WITHOUT writing the hash a second time.
  it('writes replaceState for a toggle, and does not echo a hash-driven source change', () => {
    history.replaceState(null, '', '/area/sofia#layers=official')
    const vs = createViewState(opts)

    setSourceEnabled(OFFICIAL_SOURCE, false)
    expect(location.hash).toBe('#layers=none')

    const replaceSpy = vi.spyOn(history, 'replaceState')
    history.replaceState(null, '', '/area/sofia#layers=community')
    replaceSpy.mockClear() // ignore the setup call above, only count the store's own writes
    dispatchEvent(new HashChangeEvent('hashchange'))
    expect(getSources()).toEqual(new Set([CITIZEN_SOURCE]))
    expect(replaceSpy).not.toHaveBeenCalled()
    expect(location.hash).toBe('#layers=community')

    replaceSpy.mockRestore()
    vs.destroy()
  })
})

// A sensor that arrives through the hash (pasted link, Back/Forward) must reach
// the map island, which has to load it before the panel can open. Our own
// openSensor/closeSensor writes must not, or a marker click would resolve twice.
describe('onHashSensorChange', () => {
  const hashTo = (hash) => {
    history.replaceState(null, '', '/' + hash)
    dispatchEvent(new HashChangeEvent('hashchange'))
  }

  it('reports a sensor that a hash change names', () => {
    const vs = createViewState(opts)
    const fn = vi.fn()
    vs.onHashSensorChange(fn)
    hashTo('#sensor=2888')
    expect(fn).toHaveBeenCalledTimes(1)
    expect(fn).toHaveBeenCalledWith(2888)
    vs.destroy()
  })

  it('reports a cleared sensor as null', () => {
    history.replaceState(null, '', '/#sensor=7')
    const vs = createViewState(opts)
    const fn = vi.fn()
    vs.onHashSensorChange(fn)
    hashTo('')
    expect(fn).toHaveBeenCalledWith(null)
    expect(vs.sensorId).toBeNull()
    vs.destroy()
  })

  it('stays silent when the sensor did not change', () => {
    history.replaceState(null, '', '/#sensor=7')
    const vs = createViewState(opts)
    const fn = vi.fn()
    vs.onHashSensorChange(fn)
    hashTo('#sensor=7&metric=P1')
    expect(fn).not.toHaveBeenCalled()
    vs.destroy()
  })

  it('stays silent for the store own writes', () => {
    const vs = createViewState(opts)
    const fn = vi.fn()
    vs.onHashSensorChange(fn)
    vs.openSensor(5)
    vs.closeSensor()
    vs.setMetric('P1')
    expect(fn).not.toHaveBeenCalled()
    vs.destroy()
  })

  it('unsubscribes', () => {
    const vs = createViewState(opts)
    const fn = vi.fn()
    vs.onHashSensorChange(fn)()
    hashTo('#sensor=9')
    expect(fn).not.toHaveBeenCalled()
    vs.destroy()
  })
})

describe('visitSensor', () => {
  it('tells the listeners only when the sensor is the open one, which changes no hash', () => {
    history.replaceState(null, '', '/#sensor=5')
    const vs = createViewState(opts)
    const seen = vi.fn()
    vs.onHashSensorChange(seen)
    vs.visitSensor(6)
    expect(seen).not.toHaveBeenCalled()
    vs.visitSensor(5)
    expect(seen).toHaveBeenCalledExactlyOnceWith(5)
    vs.destroy()
  })
})

describe('compared sensors', () => {
  it('replaces the history entry', () => {
    history.replaceState(null, '', '/#sensor=5')
    const vs = createViewState(opts)
    const before = history.length
    vs.setCompare([7, 5, 8])
    expect(vs.compareIds).toEqual([7, 8])
    expect(decodeURIComponent(location.hash)).toBe('#sensor=5&compare=7,8')
    expect(history.length).toBe(before)
    vs.destroy()
  })

  it('goes when another sensor opens and when the panel closes', () => {
    history.replaceState(null, '', '/#sensor=5&compare=7')
    const vs = createViewState(opts)
    vs.openSensor(6)
    expect(vs.compareIds).toEqual([])
    expect(location.hash).toBe('#sensor=6')
    vs.setCompare([7])
    vs.closeSensor()
    expect(vs.compareIds).toEqual([])
    expect(location.hash).toBe('')
    vs.destroy()
  })

  it('follows a pasted link and Back', () => {
    const vs = createViewState(opts)
    history.replaceState(null, '', '/#sensor=5&compare=7')
    window.dispatchEvent(new HashChangeEvent('hashchange'))
    expect(vs.compareIds).toEqual([7])
    vs.destroy()
  })
})
