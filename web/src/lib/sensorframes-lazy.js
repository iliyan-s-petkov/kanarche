// Stands in for the desktop dock and the fullscreen sheet until a sensor first needs one of them.
// Returns { sheet, dock } with the call shapes chrome.js and map.js use on the real ones.
import { tick } from 'svelte'
import { lazy } from './lazy.js'
import { panelDock, DOCK_WIDE } from './paneldock.svelte.js'
import { getSensorCard } from './sensorcard.js'

const loadFrames = lazy(() => import('./sensorframes.js'))

export function createSensorFramesLazy(frame, sheetOpts, dockOpts, load = loadFrames) {
  const doc = frame.ownerDocument
  const wide = doc.defaultView?.matchMedia?.(DOCK_WIDE) ?? null
  const docks = !doc.body.classList.contains('embed')
  const follows = {}
  const layouts = new Map()
  let real = null
  let full = false
  // The sensor already named when the page was followed: a deep link, which must not scroll.
  let initialId = null
  // A new map frame starts with nothing lent: a frame torn down with its page never said it had gone.
  panelDock.on = false
  panelDock.sheet = false

  async function ensure() {
    // Below the dock's width only fullscreen draws a sensor, so a phone never fetches this until then.
    if (real || !getSensorCard()?.open || !(full || (docks && wide?.matches))) return
    let mod
    try {
      mod = await load()
    } catch (err) {
      // The card under the map stays; the next pick, fullscreen or resize tries again.
      console.error('sensor panel failed to load:', err)
      return
    }
    if (real) return
    real = { sheet: mod.createSensorSheet(frame, sheetOpts), dock: mod.createSideDock(frame, dockOpts) }
    if (full) {
      real.dock.setFull(true)
      real.sheet.setFull(true)
    }
    for (const fn of layouts.keys()) layouts.set(fn, real.dock.onLayout(fn))
    for (const [name, f] of Object.entries(follows)) f.stop = real[name].follow(f.vs, f.findSensor)
    const follow = follows.dock ?? follows.sheet
    if (follow && follow.vs.sensorId === initialId) return
    // The panel opened before the dock existed, so its scroll-to-dock found nothing: run it now.
    await tick()
    real.dock.sync()
    panelDock.reveal?.()
  }
  wide?.addEventListener?.('change', ensure)
  // The panel's own DOM is the trigger, as for the dock itself: a throw in another island aborts the
  // shared Svelte effect flush, and a sensor must still dock then.
  const host = doc.querySelector('[data-island="panel"]')
  const Observer = doc.defaultView?.MutationObserver
  const watcher = host && Observer ? new Observer(() => { if (real) watcher.disconnect(); else ensure() }) : null
  watcher?.observe(host, { childList: true, subtree: true })

  const part = (name) => ({
    sync() { real?.[name].sync() },
    measure() { real?.[name].measure?.() },
    setFull(on) {
      full = on
      if (real) real[name].setFull(on)
      else ensure()
    },
    follow(vs, findSensor) {
      initialId = vs.sensorId
      const f = (follows[name] = { vs, findSensor, stop: real?.[name].follow(vs, findSensor) })
      // The panel may have rendered this sensor before the map followed it.
      ensure()
      return () => {
        f.stop?.()
        delete follows[name]
      }
    },
  })

  return {
    sheet: part('sheet'),
    dock: {
      ...part('dock'),
      onLayout(fn) {
        layouts.set(fn, real?.dock.onLayout(fn))
        return () => {
          layouts.get(fn)?.()
          layouts.delete(fn)
        }
      },
    },
  }
}
