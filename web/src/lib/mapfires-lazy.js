// The heat detections load on the first switch-on, so they stay out of the map chunk.
import { Marker } from 'maplibre-gl'
import { lazy } from './lazy.js'

const loadFires = lazy(() => import('./mapfires.js'))

export function createFiresLazy(map, state, cfg, chrome, load = loadFires) {
  const notes = document.createElement('div')
  notes.className = 'map-layers__fires'
  chrome.layersUI.panel.querySelector('.map-layers__warnings').before(notes)
  const say = (...lines) => notes.replaceChildren(...lines.map((text) => {
    const p = document.createElement('p')
    p.textContent = text
    return p
  }))
  let real = null
  let wanted = false
  return {
    async set(on) {
      wanted = on
      if (!real) {
        say()
        if (!on) return on
        try {
          const mod = await load()
          real ??= mod.createFires(map, state, cfg, say, Marker)
        } catch (err) {
          console.error('fires layer failed to load:', err)
          // Silence here would read as "no fires".
          if (wanted) say(cfg.t.fires.unavailable)
          return on
        }
        // Switched off during the load.
        if (!wanted) return on
      }
      return real.set(on)
    },
  }
}
