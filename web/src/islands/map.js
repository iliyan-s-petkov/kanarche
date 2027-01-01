// MapLibre GL JS 6.x ships no default export — only named ones (Map,
// AttributionControl, ...) — so `import maplibregl from 'maplibre-gl'` builds
// under Vitest (which does not check the export list) but fails a real Rollup
// build with MISSING_EXPORT. Importing the one class actually used avoids the
// mismatch entirely.
import { Map as MapLibreMap } from 'maplibre-gl'
import 'maplibre-gl/dist/maplibre-gl.css'
import { installZoom, installOrientation } from '../lib/mapcontrols.js'
import { getJSON } from '../lib/api.js'
import { getViewState } from '../lib/viewstate.svelte.js'
import { getCompare } from '../lib/compare.svelte.js'
import { readWindow } from '../lib/mapwindow.js'
import { provideAreaSelect, provideAddressPin } from '../lib/mapareas.svelte.js'
import { createAddressPin } from '../lib/addresspin.js'
import { BOUNDARY_FILL_LAYER_ID, boundsOf, findBoundary } from '../lib/boundaries.js'
import { LAYER_ID, FAULTY_LAYER_ID, GAS_LABEL_LAYER_ID, GAS_LAYER_ID, HEX_LAYER_ID, HEX_EXTRUSION_LAYER_ID, HEX_POINT_LAYER_ID, HEX_SOURCE_ID, PAINT_EVENT } from '../lib/mapids.js'
import { MIN_ZOOM, readConfig } from '../lib/mapconfig.js'
import { POINT_TIER_MIN_ZOOM } from '../lib/hexes.js'
import { registerProtocols, mapStyle, installErrorHandler } from '../lib/mapstyle.js'
import { paintWind } from '../lib/mapwind-lazy.js'
import {
  hit, boundaryChoice, highlightBoundary, cellArea, BOUNDARY_FIT_PADDING,
} from '../lib/mapboundaries.js'
import {
  MOVE_DEBOUNCE_MS, refresh, refreshHexes, showArea, debounce,
} from '../lib/mapdata.js'
import { openDeepLinkedSensor, locateMe } from '../lib/placement.js'
import { trackLastView } from '../lib/lastview.js'
import { installLocateHint } from '../lib/locatehint.js'
import { mountChrome } from '../lib/chrome.js'
import { motion } from '../lib/mapmotion.js'
import { installPanelPadding } from '../lib/panelpadding.js'
import { installMapLoad } from '../lib/mapload.js'
import { findSensor } from '../lib/sensors.svelte.js'
import { createSeaPanelLazy } from '../lib/seapanel-lazy.js'
import { SEA_LAYER_ID } from '../lib/sea.js'
import { POLLEN_FILL_LAYER_ID, pollenHref } from '../lib/pollen.js'
import { UV_FILL_LAYER_ID } from '../lib/uv.js'
import { ringCentroid } from '../lib/geometry.js'
import { bandsFor } from '../lib/mappaint.js'
import { describeReading } from '../lib/nearbylist.js'
import { createHexTip } from '../lib/hextip.js'
import { installNearbyList } from '../lib/mapnearby.svelte.js'
import { installAreaSensorsLazy } from '../lib/mapareasensors-lazy.js'
import { watchViewedCategory } from '../lib/announce.js'
import { getFreshness } from '../lib/freshness.svelte.js'

// The flat cells and their tilted columns: one feature, two ways of drawing it.
const HEX_CELL_LAYERS = [HEX_LAYER_ID, HEX_EXTRUSION_LAYER_ID]
const GAS_LAYERS = [GAS_LAYER_ID, GAS_LABEL_LAYER_ID]


// Empty strings are dropped so MapLibre keeps its English default for them.
function mapLibreLocale(t) {
  const strings = {
    'Map.Title': t.mapTitle,
    'AttributionControl.ToggleAttribution': t.attributionToggle,
  }
  return Object.fromEntries(Object.entries(strings).filter(([, v]) => v))
}

export function mount(el) {
  const cfg = readConfig(el)
  registerProtocols()
  const chrome = mountChrome(el, cfg)

  // Shared with the switcher island through the module-level singleton (see
  // getViewState's own doc comment) — the same store, so a metric picked
  // there is the metric this map follows.
  const vs = getViewState({ metrics: cfg.metrics, defaultMetric: cfg.metric })
  chrome.sheet.follow(vs, findSensor)
  chrome.dock.follow(vs, findSensor)

  const map = new MapLibreMap({
    container: el,
    // An unset style URL is not fatal: the map renders data markers over a
    // plain background, so local development needs no tile artefacts.
    style: mapStyle(cfg),
    center: [cfg.lon, cfg.lat],
    zoom: cfg.zoom,
    minZoom: MIN_ZOOM,
    attributionControl: { compact: true },
    // MapLibre's built-in strings are English; only keys we have a string for.
    locale: mapLibreLocale(cfg.t),
  })

  installErrorHandler(map)

  // E2E-only map handle for queryRenderedFeatures; stripped from a plain
  // build since VITE_E2E_MAP_HANDLE is unset (see ci.yml's e2e job).
  if (import.meta.env.VITE_E2E_MAP_HANDLE) {
    el.__map = map
  }

  // Compact attribution starts expanded on load; collapse it to the (i) so it
  // does not sit open over the map on first paint. No private API beyond the
  // class MapLibre itself toggles.
  map.on('load', () => {
    document.querySelector('.maplibregl-ctrl-attrib.maplibregl-compact-show')
      ?.classList.remove('maplibregl-compact-show')
  })

  // The zoom stack is built by mountChrome (before this map exists) and wired
  // here, to the camera it drives. `home` is the view the server rendered this
  // page at — the country fit on /, the area's own centre on /area/{slug} — so
  // reset needs no branch on which page it is standing in.
  installPanelPadding(map, chrome.dock, vs)
  installZoom(map, chrome.zoomButtons, { centre: [cfg.lon, cfg.lat], zoom: cfg.zoom })
  installOrientation(map, chrome.orient)

  // On /area/{slug} the slug is fixed, one area, ever. On / it starts empty and
  // is only ever set by a deliberate click — never derived from the viewport.
  // Deriving it would turn the area endpoints into a rectangle query, which is
  // what they are built not to answer. The hex layer below does follow the
  // viewport; it is allowed to because it serves aggregates, not areas.
  //
  // areas: the raw {slug, lon, lat, zoom, ...} area payload (see refresh's own
  // comment on why it must be the raw body, not the lossy GeoJSON features
  // areaFeatures produces), retained here for locateMe below. null until the
  // first country/city-tier response lands — on an area page opened straight
  // at the sensor tier (fixed data-slug), that may never happen unless the
  // visitor zooms out, so locateMe's "outside coverage" branch can fire
  // before there is anything to compare against. Accepted: fetching the
  // overview solely to populate this would be the extra request the brief
  // rules out ("no new request").
  // hexUrl/hexBody are the hex layer's own dedup and cache: the grid follows
  // the viewport, so it changes on passes where tier and slug do not.
  // sensorBody is the last sensor-tier payload, held so a filter change can
  // redraw from it without a refresh cycle. Null on the area tiers, unlike the
  // sensors registry, which is deliberately left standing when a visitor zooms
  // out (see refresh) — this one drives what is PAINTED, and painting stale
  // sensors over area dots is the failure that distinction prevents.
  const state = {
    slug: cfg.slug, ready: false, tier: null, scales: null, areas: null,
    hexUrl: null, hexBody: null, hexAbort: null, sensorBody: null,
    // Read from storage rather than defaulting to live: a reader who picked a
    // week's average is asking a question about this map, not about this visit,
    // and re-picking it on every page is the map disagreeing with its own
    // selector for one paint. An unknown stored name degrades to live.
    window: readWindow(),
  }

  // The wind overlay's own state, separate from `state` above: it is on by
  // default and never follows the viewport, the tier, or the metric — one
  // fetch for the whole country, cached for the page's life, because the
  // payload is a single forecast hour and does not change while the visitor
  // pans. See docs/wind-overlay.md.
  const windState = { on: false, body: null, loading: false }

  // The province outlines' own state, on the same one-fetch-per-page terms as
  // the wind: the borders do not move, so the collection is fetched once and
  // kept. Starts false only because nothing is drawn yet; the layer menu turns
  // it on at build time (no defaultOff, see mapload.js's boundaryView), unlike
  // the wind, because the outlines are part of the map a reader is shown
  // rather than an overlay they ask for.
  const boundaryState = { on: false, body: null, loading: false }

  // The bathing sites: one fetch per page like the wind, and a card of their own beside the sensor panel.
  const seaPanel = createSeaPanelLazy(el, cfg)
  const seaState = { on: false, body: null, loading: false, closePanel: seaPanel.close }
  // The pollen provinces: one fetch per page, home map only (cfg.pollenLayer).
  const pollenState = { on: false, body: null }
  const uvState = { on: false, body: null }

  chrome.locateButton.addEventListener('click', () => locateMe(map, state, cfg, chrome))
  installLocateHint(map, chrome.locateButton, cfg, {
    text: cfg.t.locateHint,
    onActivate: () => locateMe(map, state, cfg, chrome),
  })

  // The finder island is beside this one, not inside it: it names an area and
  // this map is what moves. Registered here, where the camera is.
  const unselect = provideAreaSelect((area) => showArea(map, state, cfg, chrome, area))
  const addressPin = createAddressPin(map, cfg.t.addressPin)
  const unprovidePin = provideAddressPin(addressPin)

  // Declared before the 'load' handler that cancels it: a jumpTo taken during
  // the opening placement queues a moveend the handler has already answered.
  // Markers and grid answer at different latencies; painting each on arrival is
  // the map visibly redrawing itself twice per zoom. Load both, paint both.
  const onMoveEnd = debounce(async () => {
    // Before the layers exist a paint is dropped but refresh still records the tier as loaded.
    if (!state.ready) return
    const paints = await Promise.all([
      refresh(map, state, cfg, chrome, false, { defer: true }),
      refreshHexes(map, state, cfg, getJSON, { defer: true }),
    ])
    for (const paint of paints) paint?.()
    // Only while the layer is on: the arrow lattice is sized to the viewport,
    // so a move that changes the zoom changes which arrows exist.
    if (windState.on) paintWind(map, windState)
  }, MOVE_DEBOUNCE_MS)

  // The four teardowns are assigned inside installMapLoad (lib/mapload.js) and
  // read by the returned `stop`. No call site in this app ever invokes `stop`
  // today — islands mount once at page load and are never explicitly unmounted
  // (there is no SPA router, see main.js's runIsland) — so this subscription is
  // intentionally page-lifetime. Exposed anyway, the same way $effect.root's
  // teardown would be, for test hygiene and in case that ever changes.
  // One object rather than four `let`s because the handler is async: by the
  // time it runs, mount() has returned and cannot receive them.
  const subs = {}
  installMapLoad({ map, state, cfg, chrome, vs, windState, boundaryState, seaState, pollenState, uvState, onMoveEnd, subs })

  map.on('moveend', onMoveEnd)
  trackLastView(map, cfg)
  // Phone-only inside chrome.closeLegend: an open key drawn over the sensor
  // the reader just panned to. movestart, not moveend — close as the pan
  // begins, not after the debounced repaint above.
  map.on('movestart', () => chrome.closeLegend())

  // One layer, two kinds of feature (see sensorFeatures/areaFeatures): an
  // aggregate marker carries `slug` and clicking it is what selects an area
  // — the deliberate act the enumeration budget is denominated in. A sensor
  // marker carries `id` instead and clicking it opens the panel via the
  // shared viewstate; the map does not render the panel itself (see
  // islands/panel.js), only publishes the click as a destination.
  const compare = getCompare(vs)
  // While the panel compares sensors, a picked one joins it. A hidden panel (its sensor is not loaded) compares nothing.
  const comparing = () => compare.active && !!findSensor(vs.sensorId)
  const onMarkerClick = (e) => {
    const props = e.features?.[0]?.properties
    if (!props) return
    if (hit(map, e.point, [SEA_LAYER_ID]).length) return
    seaPanel.close()
    if (props.slug) {
      state.slug = props.slug
      refresh(map, state, cfg, chrome)
      return
    }
    // Number(): the click path already carries a number in production (see
    // sensorFeatures, which sets properties.id = ids[i] straight from the
    // JSON int64 column), but GeoJSON feature properties are not guaranteed
    // by the spec to preserve type across every producer, and
    // lib/sensors.svelte.js's own lookup applies the same coercion — so this
    // stays a defensive match to that contract rather than an assumption
    // about MapLibre's internals.
    if (props.id === undefined) return
    if (comparing()) compare.add(Number(props.id))
    else vs.openSensor(Number(props.id))
  }
  map.on('click', LAYER_ID, onMarkerClick)
  map.on('click', FAULTY_LAYER_ID, onMarkerClick)

  // The one way a cell's sensor opens, shared by the cell click and the nearby list.
  const openCellSensor = (id) => {
    if (comparing()) {
      compare.add(Number(id))
      return
    }
    vs.openSensor(Number(id))
    // The hash alone is not the panel: it reads the registry, which a map
    // with no area selected never fills.
    openDeepLinkedSensor(map, state, cfg, chrome, vs, getJSON, { move: false })
  }

  // A diamond, or the value beside it, opens its station.
  map.on('click', GAS_LAYERS, (e) => {
    const id = e.features?.[0]?.properties?.id
    if (id === undefined || hit(map, e.point, [SEA_LAYER_ID]).length) return
    seaPanel.close()
    openCellSensor(id)
  })

  // The cells inherit that click wherever the markers have stepped aside.
  // A cell naming one station opens the panel; a bin of several has none to
  // name, so it selects the area its centre falls nearest instead.
  // Both cell layers in one listener: a tilted click lands on the column, a flat one on the fill.
  map.on('click', HEX_CELL_LAYERS, (e) => {
    if (hit(map, e.point, [SEA_LAYER_ID]).length) return
    seaPanel.close()
    const id = e.features?.[0]?.properties?.sensorId
    if (id !== undefined && id !== null) {
      openCellSensor(id)
      return
    }
    // cellArea returns null once an area is already selected — that must not
    // block the zoom-in, only the area selection it would otherwise carry.
    const slug = cellArea(state, e.lngLat)
    if (slug) state.slug = slug
    // A bin naming several stations has no single one to open, so the click
    // zooms in toward the point tier instead of selecting an area outright.
    const geom = e.features?.[0]?.geometry
    const center = geom?.type === 'Polygon' ? ringCentroid(geom.coordinates[0]) : [e.lngLat.lng, e.lngLat.lat]
    const target = Math.min(map.getZoom() + 2, POINT_TIER_MIN_ZOOM)
    if (target > map.getZoom()) {
      // moveend (already wired above) repaints markers and hexes once the
      // camera settles — a refresh here would just be repainted over.
      map.easeTo(motion({ center, zoom: target }))
      return
    }
    if (slug) refresh(map, state, cfg, chrome)
  })

  // A bathing site sits on top of whatever is under it, so it claims the click outright.
  map.on('click', SEA_LAYER_ID, (e) => {
    const id = e.features?.[0]?.properties?.id
    if (!id) return
    vs.closeSensor()
    seaPanel.open(String(id))
  })
  map.on('mouseenter', SEA_LAYER_ID, () => { map.getCanvas().style.cursor = 'pointer' })
  map.on('mouseleave', SEA_LAYER_ID, () => { map.getCanvas().style.cursor = '' })

  // A click that opens neither a marker nor a named cell closes the open panel.
  // Registered after the layer handlers, which claim clicks that open something.
  map.on('click', (e) => {
    if (vs.sensorId == null || comparing()) return
    const feats = hit(map, e.point, [LAYER_ID, ...GAS_LAYERS, ...HEX_CELL_LAYERS, SEA_LAYER_ID])
    if (feats.some((f) => f.properties?.id != null || f.properties?.sensorId != null)) return
    vs.closeSensor()
  })

  // The hover highlight. Tracked explicitly rather than left to mouseleave:
  // sliding from a cell straight onto a point circle fires no leave, and a
  // refresh can replace the source under a cell the pointer never left.
  let hoveredHexId = null
  // The reading card for the hovered or list-focused cell.
  const tip = createHexTip(map.getContainer())
  const tipText = (reading) => `${cfg.metricLabels[cfg.metric] || cfg.metric}: ${reading}`
  const clearHexHover = () => {
    tip.hide()
    if (hoveredHexId === null) return
    map.setFeatureState({ source: HEX_SOURCE_ID, id: hoveredHexId }, { hover: false })
    hoveredHexId = null
  }
  const markHex = (id) => {
    clearHexHover()
    hoveredHexId = id
    map.setFeatureState({ source: HEX_SOURCE_ID, id }, { hover: true })
  }
  const hoverHex = (e) => {
    const feature = e.features?.[0]
    const id = feature?.id
    if (id === undefined || id === hoveredHexId) return
    markHex(id)
    showReading(feature.properties?.value, e.point)
  }
  const showReading = (value, point) => {
    if (typeof value !== 'number') return
    const reading = describeReading(value, {
      bands: bandsFor(state.scales, cfg.metric),
      names: cfg.bandNames,
      unit: cfg.metricUnits[cfg.metric] ?? '',
      lang: cfg.lang,
    })
    tip.show(tipText(reading), point)
  }
  // A list item stands in for the pointer: same highlight and card. Nothing is announced,
  // the focused button already reads its own text.
  const previewCell = (item) => {
    if (item.featureId !== undefined) markHex(item.featureId)
    tip.show(tipText(item.reading), map.project([item.lon, item.lat]))
  }
  // Both layers: a feature is a polygon or a point, never both. The cell layers share one
  // listener so moving from a ground footprint onto its column is not a leave.
  for (const id of [HEX_CELL_LAYERS, HEX_POINT_LAYER_ID]) {
    map.on('mousemove', id, hoverHex)
    map.on('mouseenter', id, () => { map.getCanvas().style.cursor = 'pointer' })
    map.on('mouseleave', id, () => {
      map.getCanvas().style.cursor = ''
      clearHexHover()
    })
  }
  map.on('mousemove', GAS_LAYERS, (e) => {
    map.getCanvas().style.cursor = 'pointer'
    showReading(e.features?.[0]?.properties?.value, e.point)
  })
  map.on('mouseleave', GAS_LAYERS, () => {
    map.getCanvas().style.cursor = ''
    tip.hide()
  })
  // A refresh replaces the source wholesale, so a held id can land on an
  // unrelated new cell. Reuses the paint event the e2e specs already listen for.
  map.getContainer?.()?.addEventListener?.(PAINT_EVENT, (e) => {
    if (e.detail?.source === HEX_SOURCE_ID) clearHexHover()
  })

  const nearbyEl = document.querySelector('[data-nearby]')
  const stopNearby = nearbyEl
    ? installNearbyList({ map, el: nearbyEl, cfg, state, onopen: (item) => openCellSensor(item.id), onpreview: previewCell, onunpreview: clearHexHover })
    : () => {}
  const sensorsEl = cfg.slug ? document.querySelector('[data-area-sensors]') : null
  const stopAreaSensors = sensorsEl
    ? installAreaSensorsLazy({ map, el: sensorsEl, cfg, onopen: openCellSensor })
    : () => {}
  const stopCategoryWatch = watchViewedCategory({ fresh: getFreshness(), vs, cfg })

  // The province outlines answer a click the two handlers above did not.
  //
  // Registered on the map rather than on the outline layer, and asking first
  // whether anything else was hit: the hit fill covers the whole country at
  // every zoom, so a layer-bound handler would fire on top of the marker and
  // cell handlers and select a second area for one click. Those two are the
  // more specific claim — a dot is a station, a cell is a bin — and this is
  // what the ground between them means.
  map.on('click', (e) => {
    if (!boundaryState.on || pollenState.on || uvState.on) return
    if (hit(map, e.point, [LAYER_ID, ...GAS_LAYERS, ...HEX_CELL_LAYERS, SEA_LAYER_ID]).length) return
    const slug = boundaryChoice(state, hit(map, e.point, [BOUNDARY_FILL_LAYER_ID])[0])
    if (!slug) return
    state.slug = slug
    highlightBoundary(map, slug)
    refresh(map, state, cfg, chrome)
    const bounds = boundsOf(findBoundary(boundaryState.body, slug))
    if (bounds) map.fitBounds(bounds, motion({ padding: BOUNDARY_FIT_PADDING }))
  })

  // With pollen or UV on, a province opens its area page; a marker or bathing site still claims its own click.
  map.on('click', (e) => {
    const layer = (pollenState.on && POLLEN_FILL_LAYER_ID) || (uvState.on && UV_FILL_LAYER_ID)
    if (!layer) return
    if (hit(map, e.point, [LAYER_ID, FAULTY_LAYER_ID, SEA_LAYER_ID]).length) return
    const href = pollenHref(hit(map, e.point, [layer])[0], cfg.langPrefix)
    if (href) window.location.assign(href)
  })
  for (const id of [POLLEN_FILL_LAYER_ID, UV_FILL_LAYER_ID]) {
    map.on('mouseenter', id, () => { map.getCanvas().style.cursor = 'pointer' })
    map.on('mouseleave', id, () => { map.getCanvas().style.cursor = '' })
  }

  return {
    map,
    chrome,
    stop: () => { subs.unsubscribe?.(); subs.unhashsensor?.(); subs.unprovide?.(); subs.unfilter?.(); subs.unfilterSource?.(); subs.unfilterFaulty?.(); subs.uncontrast?.(); subs.stopWarnings?.(); subs.stopFires?.(); unselect(); unprovidePin(); addressPin.clear(); stopNearby(); stopAreaSensors(); stopCategoryWatch(); tip.destroy() },
  }
}
