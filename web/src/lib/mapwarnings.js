// The map-driving seam for the weather warnings: province borders, triangles and the card a triangle opens.
import { Marker } from 'maplibre-gl'
import { getJSON } from './api.js'
import { emptyCollection } from './mapfeatures.js'
import { readThemeVar } from './mappollen.js'
import { interiorPoint } from './uv.js'
import { borderFeatures, byProvince, provinceName, warningBox, warningIcon, warningTitle, watchWarnings } from './warnings.js'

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

// Card distances in px: from the province's point, and from the map edges. The right edge leaves room for the button rail.
const GAP = 22
const EDGE = 12
const RAIL = 48

function createCard(map, cfg) {
  const box = map.getContainer()
  const doc = box.ownerDocument
  const el = doc.createElement('div')
  el.className = 'warning-card'
  el.setAttribute('role', 'dialog')
  el.tabIndex = -1
  el.hidden = true
  const head = doc.createElement('div')
  head.className = 'warning-card__head'
  const name = doc.createElement('p')
  name.className = 'warning-card__name'
  const x = doc.createElement('button')
  x.type = 'button'
  x.className = 'warning-card__close'
  x.setAttribute('aria-label', cfg.t.close)
  x.textContent = '✕'
  head.append(name, x)
  const body = doc.createElement('div')
  el.append(head, body)
  box.append(el)

  let from = null

  const place = () => {
    const at = map.project(from.at)
    const clamp = (v, max) => Math.max(EDGE, Math.min(v, max))
    const above = at.y - GAP - el.offsetHeight
    el.style.left = `${clamp(at.x - el.offsetWidth / 2, box.clientWidth - RAIL - el.offsetWidth)}px`
    el.style.top = `${clamp(above >= EDGE ? above : at.y + GAP, box.clientHeight - EDGE - el.offsetHeight)}px`
  }
  const onKey = (e) => {
    if (e.key === 'Escape' && !e.defaultPrevented) close()
  }
  const fill = () => {
    el.setAttribute('aria-label', from.name)
    name.textContent = from.name
    body.replaceChildren(...from.warnings.map((w) => warningBox(w, cfg.t.warnings, cfg.lang)))
  }
  function close() {
    if (!from) return
    const { button } = from
    const held = el.contains(doc.activeElement)
    from = null
    el.hidden = true
    button.setAttribute('aria-expanded', 'false')
    map.off('move', place)
    map.off('click', close)
    doc.removeEventListener('keydown', onKey)
    // Focus elsewhere is the visitor's own and stays there.
    if (held) (button.isConnected ? button : map.getCanvas()).focus()
  }
  x.addEventListener('click', close)

  return {
    close,
    isFor: (pin) => from === pin,
    open(pin) {
      close()
      from = pin
      fill()
      el.hidden = false
      el.scrollTop = 0
      place()
      pin.button.setAttribute('aria-expanded', 'true')
      map.on('move', place)
      map.on('click', close)
      doc.addEventListener('keydown', onKey)
      el.focus({ preventScroll: true })
    },
    refresh() {
      const held = el.contains(doc.activeElement)
      fill()
      place()
      if (held && !el.contains(doc.activeElement)) el.focus({ preventScroll: true })
    },
  }
}

// set(on) starts or stops the refreshes and returns the state asked for: a failure is not a reason to untick the layer.
export function createWarnings(map, cfg, chrome, { load, fetchJSON = getJSON } = {}) {
  const card = createCard(map, cfg)
  const pins = new Map()
  let boundaries = null
  let stop = null
  let turn = 0

  const pinFor = (feature) => {
    const slug = feature.properties.slug
    if (pins.has(slug)) return pins.get(slug)
    const button = document.createElement('button')
    button.type = 'button'
    button.className = 'warning-pin'
    button.setAttribute('aria-haspopup', 'dialog')
    button.setAttribute('aria-expanded', 'false')
    const pin = {
      button,
      at: interiorPoint(feature.geometry),
      name: provinceName(cfg.t.warnings, slug, feature.properties[`name_${cfg.lang}`] || feature.properties.name_en),
    }
    button.addEventListener('click', (e) => {
      // Not a click on the map: the province or sensor under the triangle must not open.
      e.stopPropagation()
      if (card.isFor(pin)) card.close()
      else card.open(pin)
    })
    pin.marker = new Marker({ element: button }).setLngLat(pin.at).addTo(map)
    pins.set(slug, pin)
    return pin
  }

  const draw = (groups) => {
    for (const [slug, pin] of pins) {
      if (groups.has(slug)) continue
      pin.marker.remove()
      pins.delete(slug)
      if (card.isFor(pin)) card.close()
    }
    for (const feature of boundaries?.features ?? []) {
      const warnings = groups.get(feature.properties?.slug)
      if (!warnings) continue
      const pin = pinFor(feature)
      pin.warnings = warnings
      const label = `${warningTitle(cfg.t.warnings, warnings[0].level)}, ${pin.name}`
      pin.button.setAttribute('aria-label', label)
      pin.button.title = label
      pin.button.replaceChildren(warningIcon(warnings[0].level))
      if (card.isFor(pin)) card.refresh()
    }
    map.getSource(WARNINGS_SOURCE_ID)?.setData(borderFeatures(boundaries, groups))
    for (const id of [WARNINGS_CASING_LAYER_ID, WARNINGS_LINE_LAYER_ID]) {
      map.setLayoutProperty(id, 'visibility', groups.size ? 'visible' : 'none')
    }
  }

  const update = async (list) => {
    const mine = ++turn
    chrome.showWarningsNote(list?.length === 0)
    if (list?.length && !boundaries) {
      const body = await fetchJSON('/api/v1/boundaries')
      boundaries = body
      if (mine !== turn) return
    }
    draw(byProvince(list ?? []))
  }

  return {
    set(on) {
      if (on && !stop) stop = watchWarnings(update, load)
      if (!on && stop) {
        stop()
        stop = null
        update(null)
      }
      return on
    },
  }
}
