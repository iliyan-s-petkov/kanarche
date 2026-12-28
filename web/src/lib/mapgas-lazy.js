// The gas note and the station diamonds load the first time they are wanted, so they stay out of the map chunk.
import { getJSON } from './api.js'
import { lazy } from './lazy.js'
import { readState } from './maplayers.js'
import { LIVE_WINDOW } from './mapwindow.js'
import { isGas } from './metricgroups.js'

// Kept with the layer menu's choices: it is one more thing on the map the reader switched off.
export const GAS_NOTE_STATE = 'gas-note'

const loadGas = lazy(() => import('./mapgas.js'))

export function createGasNoteLazy(map, cfg, load = loadGas) {
  let real = null
  let wanted = false
  return async (coverage, metric) => {
    wanted = isGas(metric) && !coverage?.['sensor.community']?.[metric] && readState()[GAS_NOTE_STATE] !== false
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

// Redraws after any change of metric, window, sources or replay. The stations answer holds only the latest values,
// so an average, a replay and a failed request keep the hexagons.
export function createGasDiamondsLazy(map, state, cfg, load = loadGas, fetchJSON = getJSON) {
  let real = null
  let turn = 0
  return async () => {
    const mine = ++turn
    if (!isGas(cfg.metric) || state.window !== LIVE_WINDOW || state.replayOpen) {
      real?.set(null)
      return
    }
    let stations = null
    try {
      const [mod, body] = await Promise.all([load(), fetchJSON('/api/v1/stations')])
      if (!Array.isArray(body?.stations)) throw new Error('stations: no list')
      if (mine !== turn) return
      real ??= mod.createGasDiamonds(map, state, cfg)
      stations = body.stations
    } catch (err) {
      console.error('gas stations:', err)
    }
    if (mine === turn) real?.set(stations)
  }
}
