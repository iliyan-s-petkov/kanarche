// The map-driving seam for the pollen layer; pollen.js holds the pure builders.
import { getJSON } from './api.js'
import { hideLayers } from './mapgrid.js'
import {
  GAS_LABEL_LAYER_ID, GAS_LAYER_ID,
  HEX_LAYER_ID, HEX_OUTLINE_LAYER_ID, HEX_EXTRUSION_LAYER_ID, HEX_POINT_LAYER_ID, HEX_LABEL_LAYER_ID,
} from './mapids.js'
import {
  POLLEN_FILL_LAYER_ID, POLLEN_LINE_LAYER_ID, POLLEN_SOURCE_ID, pollenColours, pollenFeatures, pollenFillPaint,
} from './pollen.js'

// The grid paints air readings; under the pollen fill it would read as a second, unrelated colour key.
export const POLLEN_HIDES = [HEX_LAYER_ID, HEX_OUTLINE_LAYER_ID, HEX_EXTRUSION_LAYER_ID, HEX_POINT_LAYER_ID, HEX_LABEL_LAYER_ID, GAS_LAYER_ID, GAS_LABEL_LAYER_ID]
const POLLEN_LAYERS = [POLLEN_FILL_LAYER_ID, POLLEN_LINE_LAYER_ID]

// The theme's computed custom property, so the map follows the area page and the dark theme.
export function readThemeVar(name) {
  return getComputedStyle(document.documentElement).getPropertyValue(name)
}

// Same shape as setSea: fetch once, show or hide, return the state reached.
export function setPollen(map, cfg, chrome, st, on, fetchJSON = getJSON, read = readThemeVar) {
  return setProvinceLayer(map, st, on, {
    layers: POLLEN_LAYERS,
    legend: (shown) => chrome.showPollen(shown),
    load: async () => {
      const [boundaries, pollen] = await Promise.all([fetchJSON('/api/v1/boundaries'), fetchJSON('/api/v1/pollen')])
      return pollenFeatures(boundaries, pollen)
    },
    draw: (body) => {
      map.getSource?.(POLLEN_SOURCE_ID)?.setData(body)
      // Read at each toggle: the theme can change between one and the next.
      if (!map.getLayer?.(POLLEN_FILL_LAYER_ID)) return
      const paint = pollenFillPaint(pollenColours(read, cfg.noDataColour), cfg.noDataColour)
      for (const [k, v] of Object.entries(paint)) map.setPaintProperty(POLLEN_FILL_LAYER_ID, k, v)
    },
  })
}

// A layer that fills the provinces in place of the grid; pollen and UV share it.
export async function setProvinceLayer(map, st, on, { layers, legend, load, draw }) {
  // The last choice, which a fetch still in flight has to obey when it lands.
  st.want = on
  if (!on) {
    st.on = false
    show(map, layers, false)
    legend(false)
    return false
  }
  if (!st.body) {
    try {
      st.pending ??= load().finally(() => { st.pending = null })
      st.body = await st.pending
    } catch {
      // Switched off meanwhile: the grid may now be hidden by the other layer, so leave it.
      if (st.want) {
        show(map, layers, false)
        legend(false)
      }
      return false
    }
    if (!st.want) return false
  }
  draw(st.body)
  show(map, layers, true)
  st.on = true
  legend(true)
  return true
}

// On hides the grid and shows the provinces; off restores the grid.
function show(map, layers, on) {
  for (const id of layers) setVisibility(map, id, on ? 'visible' : 'none')
  hideLayers(map, 'provinces', POLLEN_HIDES, on)
}

function setVisibility(map, id, visibility) {
  if (map.getLayer?.(id)) map.setLayoutProperty(id, 'visibility', visibility)
}
