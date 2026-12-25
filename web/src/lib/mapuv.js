// The map-driving seam for the UV layer; uv.js holds the pure builders.
import { getJSON } from './api.js'
import { setProvinceLayer } from './mappollen.js'
import { pollenFeatures } from './pollen.js'
import {
  UV_FILL_LAYER_ID, UV_LINE_LAYER_ID, UV_NUMBER_LAYER_ID, UV_SOURCE_ID, UV_NUMBER_SOURCE_ID, uvFillPaint, uvPoints,
} from './uv.js'

export function setUV(map, cfg, chrome, st, on, fetchJSON = getJSON) {
  return setProvinceLayer(map, st, on, {
    layers: [UV_FILL_LAYER_ID, UV_LINE_LAYER_ID, UV_NUMBER_LAYER_ID],
    legend: (shown) => chrome.showUV(shown),
    load: async () => {
      const [boundaries, uv] = await Promise.all([fetchJSON('/api/v1/boundaries'), fetchJSON('/api/v1/uv')])
      // The fill joins on slug and level, the same as pollen's.
      return { areas: pollenFeatures(boundaries, uv), numbers: uvPoints(boundaries, uv) }
    },
    draw: ({ areas, numbers }) => {
      map.getSource?.(UV_SOURCE_ID)?.setData(areas)
      map.getSource?.(UV_NUMBER_SOURCE_ID)?.setData(numbers)
      if (!map.getLayer?.(UV_FILL_LAYER_ID)) return
      for (const [k, v] of Object.entries(uvFillPaint(cfg.noDataColour))) map.setPaintProperty(UV_FILL_LAYER_ID, k, v)
    },
  })
}
