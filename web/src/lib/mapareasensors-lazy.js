// The area page's sensor table loads after the map, keeping its component out of the map chunk; / never fetches it.
// Same shape as installAreaSensors: returns the stop function.
import { lazy } from './lazy.js'

const loadTable = lazy(() => import('./mapareasensors.js'))

export function installAreaSensorsLazy(opts, load = loadTable) {
  let stop = null
  let stopped = false
  load().then((mod) => {
    if (!stopped) stop = mod.installAreaSensors(opts)
  }).catch((err) => console.error('area sensor table failed to load:', err))
  return () => {
    stopped = true
    stop?.()
  }
}
