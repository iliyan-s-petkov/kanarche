import { bandIndex } from './classoutline.js'
import { hideLayers, isHidden } from './mapgrid.js'
import { GAS_NOTE_STATE } from './mapgas-lazy.js'
import {
  GAS_LABEL_LAYER_ID, GAS_LAYER_ID, HEX_EXTRUSION_LAYER_ID, HEX_LABEL_LAYER_ID, HEX_LAYER_ID, HEX_OUTLINE_LAYER_ID,
  HEX_POINT_LAYER_ID, LABEL_LAYER_ID, LAYER_ID, OFFICIAL_LAYER_ID,
} from './mapids.js'
import { readState, writeState } from './maplayers.js'
import { MARKER_PIXEL_RATIO, bandsFor, hexLabelLayout, labelPaint, officialLayout, officialPaint } from './mappaint.js'
import { DIAMOND_RADIUS_PX } from './markericon.js'
import { rampColour } from './ramp.js'
import { SEA_LAYER_ID } from './sea.js'
import { OFFICIAL_SOURCE, getSources } from './sourcefilter.svelte.js'

const GAS_SOURCE_ID = 'kanarche-gas'
// The grid, and the markers that would draw a station a second time.
const GAS_HIDES = [
  HEX_LAYER_ID, HEX_OUTLINE_LAYER_ID, HEX_EXTRUSION_LAYER_ID, HEX_POINT_LAYER_ID, HEX_LABEL_LAYER_ID,
  LAYER_ID, OFFICIAL_LAYER_ID, LABEL_LAYER_ID,
]
const RADIUS_PX = 10

export function gasFeatures(stations, metric, bands, noDataColour, sources) {
  if (!sources.has(OFFICIAL_SOURCE)) return []
  return stations.filter((s) => s.values?.[metric]).map((s) => {
    const { value, sensor_id: id } = s.values[metric]
    return {
      type: 'Feature',
      geometry: { type: 'Point', coordinates: [s.lon, s.lat] },
      properties: { id, value, colour: rampColour(value, bands, noDataColour), band: bandIndex(value, bands) },
    }
  })
}

export function createGasDiamonds(map, state, cfg) {
  const visibility = (id) => (isHidden(map, id) ? 'none' : 'visible')
  map.addSource(GAS_SOURCE_ID, { type: 'geojson', data: { type: 'FeatureCollection', features: [] } })
  map.addLayer({
    id: GAS_LAYER_ID,
    type: 'symbol',
    source: GAS_SOURCE_ID,
    layout: {
      ...officialLayout(),
      'icon-size': (RADIUS_PX * MARKER_PIXEL_RATIO) / DIAMOND_RADIUS_PX,
      // Every diamond shows, and each keeps the values of its neighbours off itself.
      'icon-ignore-placement': false,
      'icon-padding': 0,
      'symbol-sort-key': ['get', 'value'],
      visibility: visibility(GAS_LAYER_ID),
    },
    paint: officialPaint(cfg),
  }, map.getLayer(SEA_LAYER_ID) ? SEA_LAYER_ID : undefined)
  // A layer of its own under the diamonds: MapLibre places from the top layer down, so the values make way.
  const label = hexLabelLayout(cfg, 0)
  delete label['text-anchor']
  map.addLayer({
    id: GAS_LABEL_LAYER_ID,
    type: 'symbol',
    source: GAS_SOURCE_ID,
    layout: {
      ...label,
      // Under the diamond first. MapLibre takes 0.3 em off the upright offsets, so those are the longer ones.
      'text-variable-anchor-offset': ['top', [0, 1.6], 'bottom', [0, -1.6], 'left', [1.3, 0], 'right', [-1.3, 0]],
      'text-padding': 0,
      // Where only one value fits, the highest one.
      'symbol-sort-key': ['-', ['get', 'value']],
      visibility: visibility(GAS_LABEL_LAYER_ID),
    },
    paint: labelPaint(cfg),
  }, GAS_LAYER_ID)

  let drawn = '[]'
  return {
    // null puts the hexagons back.
    set(stations) {
      const features = gasFeatures(stations ?? [], cfg.metric, bandsFor(state.scales, cfg.metric), cfg.noDataColour, getSources())
      const next = JSON.stringify(features)
      // A pan asks again with the same stations; a repaint would make the values blink.
      if (next !== drawn) map.getSource(GAS_SOURCE_ID).setData({ type: 'FeatureCollection', features })
      drawn = next
      hideLayers(map, 'gas', GAS_HIDES, stations !== null)
      state.onDiamonds?.(stations !== null)
    },
  }
}

// The note saying why a gas map is almost empty. On the frame, not the shell, so full screen keeps it.

export function createGasNote(map, cfg) {
  const el = document.createElement('div')
  el.className = 'map-gas-note'
  const text = document.createElement('p')
  text.setAttribute('role', 'status')
  text.textContent = cfg.t.gasNote
  const close = document.createElement('button')
  close.type = 'button'
  close.className = 'map-gas-note__close'
  close.setAttribute('aria-label', cfg.t.close)
  close.textContent = '×'
  close.addEventListener('click', () => {
    el.hidden = true
    writeState({ ...readState(), [GAS_NOTE_STATE]: false })
    // The focused button is gone; leave a keyboard reader on the map.
    map.getCanvas().focus()
  })
  el.append(text, close)
  map.getContainer().appendChild(el)
  return { set(on) { el.hidden = !on } }
}
