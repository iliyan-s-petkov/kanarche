// The gas note loads the first time it is wanted, so it stays out of the map chunk.
import { lazy } from './lazy.js'
import { readState } from './maplayers.js'

// Kept with the layer menu's choices: it is one more thing on the map the reader switched off.
export const GAS_NOTE_STATE = 'gas-note'

const loadGas = lazy(() => import('./mapgas.js'))

export function createGasNoteLazy(map, cfg, load = loadGas) {
  let real = null
  let wanted = false
  return async (coverage, metric) => {
    // An empty or missing count says nothing about what citizen sensors measure.
    const citizen = coverage?.['sensor.community']
    wanted = !!citizen && Object.keys(citizen).length > 0 && !citizen[metric] &&
      readState()[GAS_NOTE_STATE] !== false
    if (!real) {
      if (!wanted) return
      try {
        const mod = await load()
        real ??= mod.createGasNote(map, cfg)
      } catch (err) {
        console.error('gas note failed to load:', err)
        return
      }
    }
    // Read after the load: the metric may have changed during it.
    real.set(wanted)
  }
}
