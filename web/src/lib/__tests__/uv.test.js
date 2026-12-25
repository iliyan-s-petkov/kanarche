// @vitest-environment jsdom
import { describe, it, expect, beforeEach } from 'vitest'
import { readFileSync } from 'node:fs'
import {
  UV_COLOURS, UV_FILL_LAYER_ID, interiorPoint, uvPoints, uvFillPaint, uvNumberLayout, readUVTexts,
} from '../uv.js'
import { pollenFeatures, pollenHref } from '../pollen.js'
import { uvInfoContent, createInfoDialog } from '../infodialog.js'
import { mountChrome } from '../chrome.js'
import { readConfig } from '../mapconfig.js'

const oblasti = JSON.parse(readFileSync('../data/boundaries/oblasti.geojson', 'utf8'))
const geometry = (slug) => oblasti.features.find((f) => f.properties.slug === slug).geometry

// Even-odd over every ring, holes included.
const inside = ([x, y], geom) => {
  const polys = geom.type === 'MultiPolygon' ? geom.coordinates : [geom.coordinates]
  return polys.some((rings) => rings.reduce((odd, ring) => {
    for (let i = 0, j = ring.length - 1; i < ring.length; j = i++) {
      const [ax, ay] = ring[i]
      const [bx, by] = ring[j]
      if ((ay > y) !== (by > y) && x < ((bx - ax) * (y - ay)) / (by - ay) + ax) odd = !odd
    }
    return odd
  }, false))
}

// Degrees of latitude from p to the nearest vertex or edge.
const edgeDistance = ([x, y], geom) => {
  const polys = geom.type === 'MultiPolygon' ? geom.coordinates : [geom.coordinates]
  const k = Math.cos((y * Math.PI) / 180)
  let best = Infinity
  for (const ring of polys.flat()) {
    for (let i = 1; i < ring.length; i++) {
      const ax = (ring[i - 1][0] - x) * k
      const ay = ring[i - 1][1] - y
      const dx = (ring[i][0] - x) * k - ax
      const dy = ring[i][1] - y - ay
      const t = Math.max(0, Math.min(1, -(ax * dx + ay * dy) / (dx * dx + dy * dy || 1)))
      best = Math.min(best, Math.hypot(ax + t * dx, ay + t * dy))
    }
  }
  return best
}

describe('UV colours', () => {
  it('are the same as the UV page', () => {
    const go = readFileSync('../internal/web/uv.go', 'utf8')
    const list = go.match(/var uvColours = \[5\]string\{([^}]*)\}/)[1]
    expect(UV_COLOURS).toEqual(list.match(/#[0-9a-f]{6}/g))
  })

  it('fills each level at 0.55 and leaves a province without a forecast unfilled', () => {
    const paint = uvFillPaint('#ccc')
    expect(paint['fill-color']).toEqual(['match', ['coalesce', ['get', 'level'], -1],
      0, '#3f9b2f', 1, '#e8c200', 2, '#f07818', 3, '#d3232f', 4, '#7a52c7', '#ccc'])
    expect(paint['fill-opacity'].slice(2)).toEqual([0, 0.55, 1, 0.55, 2, 0.55, 3, 0.55, 4, 0.55, 0])
  })
})

describe('where the number goes', () => {
  it('is inside its own province, away from the edge, for all 28', () => {
    expect(oblasti.features).toHaveLength(28)
    for (const f of oblasti.features) {
      const p = interiorPoint(f.geometry)
      expect([f.properties.slug, inside(p, f.geometry)]).toEqual([f.properties.slug, true])
      expect([f.properties.slug, edgeDistance(p, f.geometry) > 0.05]).toEqual([f.properties.slug, true])
    }
  })

  // Sofiyska wraps around the city: its centroid is outside it.
  it('keeps Sofia province clear of the city', () => {
    const province = interiorPoint(geometry('sofiyska-oblast'))
    const city = interiorPoint(geometry('sofia-grad-oblast'))
    expect(inside(province, geometry('sofiyska-oblast'))).toBe(true)
    expect(inside(province, geometry('sofia-grad-oblast'))).toBe(false)
    expect(Math.hypot(province[0] - city[0], province[1] - city[1])).toBeGreaterThan(0.25)
  })

  it('takes the largest polygon and stays out of its hole', () => {
    const square = (x, y, s) => [[x, y], [x + s, y], [x + s, y + s], [x, y + s], [x, y]]
    const geom = { type: 'MultiPolygon', coordinates: [[square(10, 0, 1)], [square(0, 0, 4), square(1, 1, 2)]] }
    const p = interiorPoint(geom)
    expect(inside(p, geom)).toBe(true)
    expect(p[0]).toBeLessThan(5)
    expect(edgeDistance(p, geom)).toBeGreaterThan(0.3)
  })
})

const two = {
  type: 'FeatureCollection',
  features: ['varna-oblast', 'vidin-oblast'].map((slug) => ({ type: 'Feature', geometry: geometry(slug), properties: { slug } })),
}
const payload = { areas: [{ slug: 'varna-oblast', value: 0, level: 0 }] }

// A province with no forecast: no fill, no number, still clickable.
describe('a province without a forecast', () => {
  it('has a null level and no number, while a zero keeps both', () => {
    expect(pollenFeatures(two, payload).features.map((f) => f.properties.level)).toEqual([0, null])
    expect(uvPoints(two, payload).features.map((f) => f.properties)).toEqual([{ slug: 'varna-oblast', value: 0 }])
    expect(uvPoints(two, payload).features[0].geometry.type).toBe('Point')
  })

  it('still leads to its area page', () => {
    expect(pollenHref(pollenFeatures(two, payload).features[1], '/en')).toBe('/en/area/vidin-oblast')
  })
})

describe('the number layer', () => {
  it('is 17px, 13px on phones, and may overlap', () => {
    expect(uvNumberLayout(1200)).toEqual({
      'text-field': ['to-string', ['get', 'value']], 'text-font': ['Noto Sans Medium'],
      'text-size': 17, 'text-allow-overlap': true,
    })
    expect(uvNumberLayout(390)['text-size']).toBe(13)
    expect(UV_FILL_LAYER_ID).toBe('uv-fill')
  })
})

const attributes = {
  uvLayer: 'true', uvHref: '/en/uv', tLegend: 'Air quality', tUvToggle: 'UV index',
  tUvLegend: 'UV index, highest today', tUvCredit: 'credit', tUvInfoLabel: 'About the UV index',
  tUvInfoTitle: 'UV index, forecast for today', tUvInfoBody: 'body', tUvInfoNote: 'note',
  tUvInfoLink: 'What the UV index means',
}

function mapElement() {
  const el = document.createElement('div')
  el.className = 'map'
  Object.assign(el.dataset, attributes)
  // A digit after the hyphen is not camel-cased, so set these as the template writes them.
  for (let i = 0; i < 5; i++) el.setAttribute(`data-t-uv-level-${i}`, `row ${i}`)
  return el
}

describe('the data attributes', () => {
  it('are read into the config', () => {
    const cfg = readConfig(mapElement())
    expect(cfg.uvLayer).toBe(true)
    expect(cfg.uvHref).toBe('/en/uv')
    expect(cfg.t.uv).toEqual(readUVTexts(mapElement().dataset))
    expect(cfg.t.uv).toEqual({
      toggle: 'UV index', legend: 'UV index, highest today', credit: 'credit',
      levels: ['row 0', 'row 1', 'row 2', 'row 3', 'row 4'],
      info: { label: 'About the UV index', title: 'UV index, forecast for today', body: 'body', note: 'note', link: 'What the UV index means' },
    })
    expect(readConfig(document.createElement('div')).uvLayer).toBe(false)
  })
})

describe('the UV dialog', () => {
  it('shows title, body, note and a same-tab link to the UV page', () => {
    HTMLDialogElement.prototype.showModal ??= function () { this.open = true }
    const dialog = createInfoDialog(document, { closeLabel: 'Close' })
    dialog.show(uvInfoContent(readConfig(mapElement()).t.uv.info, '/en/uv'))
    expect(dialog.el.querySelector('h2').textContent).toBe('UV index, forecast for today')
    expect([...dialog.el.querySelectorAll('p')].map((p) => p.textContent)).toEqual(['body', 'note'])
    const a = dialog.el.querySelector('a')
    expect([a.textContent, a.getAttribute('href'), a.getAttribute('target')]).toEqual(['What the UV index means', '/en/uv', null])
  })
})

describe('the UV key', () => {
  beforeEach(() => { document.body.innerHTML = '' })
  const mount = () => {
    const shell = document.createElement('div')
    shell.className = 'map-shell'
    const el = mapElement()
    shell.appendChild(el)
    const tier = document.createElement('p')
    tier.className = 'legend__tier map-tier'
    tier.textContent = 'cells'
    document.body.append(shell, tier)
    const c = mountChrome(el, readConfig(el))
    const legend = document.querySelector('.scale--onmap')
    return { el, c, tier, legend, key: () => document.querySelector('.scale__uv'), pill: () => legend.querySelector('.scale__toggle-label').textContent }
  }

  it('has five rows in the level colours', () => {
    const { key } = mount()
    expect([...key().querySelectorAll('.legend__label')].map((e) => e.textContent)).toEqual(['row 0', 'row 1', 'row 2', 'row 3', 'row 4'])
    expect([...key().querySelectorAll('rect')].map((r) => r.getAttribute('fill'))).toEqual(UV_COLOURS)
    expect(key().hidden).toBe(true)
  })

  // Metric, window or theme changes repaint the legend; a starting replay shows the player. UV stays.
  it('replaces the metric key through repaints and replay, and gives it back', () => {
    const { c, tier, legend, key, pill } = mount()
    const metric = pill()
    c.showUV(true)
    // Before any repaint: the toggle itself hides the caption.
    expect(tier.hidden).toBe(true)
    for (const m of ['pm25', 'P1']) c.showLegend({ bands: [], tier: 'country', metric: m, scale: null })
    c.player.show(3)
    expect(key().hidden).toBe(false)
    expect(legend.classList.contains('scale--pollen')).toBe(true)
    expect(legend.querySelector(':scope > .scale__label').hidden).toBe(true)
    expect(pill()).toBe('UV index, highest today')
    expect(tier.hidden).toBe(true)
    c.showUV(false)
    expect(key().hidden).toBe(true)
    expect(legend.classList.contains('scale--pollen')).toBe(false)
    expect(pill()).not.toBe('UV index, highest today')
    expect(metric).toBe('Air quality')
  })

  it('opens the dialog from its (i)', () => {
    const { c } = mount()
    c.showUV(true)
    document.querySelector('.scale__uv .scale__info').click()
    expect(document.querySelector('dialog a[href="/en/uv"]')).not.toBeNull()
  })

  it('is absent from a map that does not offer the layer', () => {
    const el = document.createElement('div')
    el.className = 'map'
    document.body.appendChild(el)
    mountChrome(el, readConfig(el))
    expect(document.querySelector('.scale__uv')).toBeNull()
  })
})
