// The map-driving seam for the weather warnings: province borders, triangles and the card a triangle opens.
import { Marker } from 'maplibre-gl'
import { getJSON } from './api.js'
import { createCard } from './mapcard.js'
import { WARNINGS_CASING_LAYER_ID, WARNINGS_LINE_LAYER_ID, WARNINGS_SOURCE_ID } from './mapwarnings-lazy.js'
import { interiorPoint } from './uv.js'
import { borderFeatures, byProvince, provinceName, warningBox, warningIcon, warningTitle, watchWarnings } from './warnings.js'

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
      pin.content = () => warnings.map((w) => warningBox(w, cfg.t.warnings, cfg.lang))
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
