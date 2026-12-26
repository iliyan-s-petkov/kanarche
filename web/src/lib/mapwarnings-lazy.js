// The warning layers are added with the map, for their place in the order. The triangles, the card and
// the refreshes load on the first switch-on, so they stay out of the map chunk.
import { lazy } from './lazy.js'
import { emptyCollection } from './mapfeatures.js'
import { readThemeVar } from './mappollen.js'

export const WARNINGS_SOURCE_ID = 'kanarche-warnings'
export const WARNINGS_CASING_LAYER_ID = 'kanarche-warnings-casing'
export const WARNINGS_LINE_LAYER_ID = 'kanarche-warnings-line'

export function addWarningLayers(map, read = readThemeVar) {
  const colour = (name) => read(name).trim()
  map.addSource(WARNINGS_SOURCE_ID, { type: 'geojson', data: emptyCollection() })
  const layer = (id, paint) => map.addLayer({
    id,
    type: 'line',
    source: WARNINGS_SOURCE_ID,
    // On a shared border the higher level is drawn last.
    layout: { visibility: 'none', 'line-join': 'round', 'line-sort-key': ['get', 'level'] },
    paint,
  })
  layer(WARNINGS_CASING_LAYER_ID, { 'line-color': colour('--weather-ink'), 'line-width': 5 })
  layer(WARNINGS_LINE_LAYER_ID, {
    'line-color': ['match', ['get', 'level'], 4, colour('--weather-red'), 3, colour('--weather-orange'), colour('--weather-yellow')],
    'line-width': 3,
  })
}

const loadWarnings = lazy(() => import('./mapwarnings.js'))

export function createWarningsLazy(map, cfg, chrome, load = loadWarnings) {
  let real = null
  let wanted = false
  return {
    async set(on) {
      wanted = on
      if (!real) {
        if (!on) return on
        try {
          const mod = await load()
          real ??= mod.createWarnings(map, cfg, chrome)
        } catch (err) {
          console.error('weather warnings failed to load:', err)
          return on
        }
        // Switched off during the load.
        if (!wanted) return on
      }
      real.set(on)
      return on
    },
  }
}
