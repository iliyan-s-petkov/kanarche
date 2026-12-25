// Pure builders for the UV layer; mapuv.js drives the map with them.
import { isPhoneInline } from './hexes.js'

export const UV_SOURCE_ID = 'uv-areas'
export const UV_NUMBER_SOURCE_ID = 'uv-numbers'
export const UV_FILL_LAYER_ID = 'uv-fill'
export const UV_LINE_LAYER_ID = 'uv-line'
export const UV_NUMBER_LAYER_ID = 'uv-number'

// Levels 0..4; the same as uvColours in internal/web/uv.go.
export const UV_COLOURS = ['#3f9b2f', '#e8c200', '#f07818', '#d3232f', '#7a52c7']
const FILL_OPACITY = 0.55

// No-data provinces stay unfilled but still take the click.
export function uvFillPaint(noData) {
  const byLevel = (pick, other) => ['match', ['coalesce', ['get', 'level'], -1], ...UV_COLOURS.flatMap((c, i) => [i, pick(c)]), other]
  return {
    'fill-color': byLevel((c) => c, noData),
    'fill-opacity': byLevel(() => FILL_OPACITY, 0),
  }
}

export function uvNumberLayout(inlineSize) {
  return {
    'text-field': ['to-string', ['get', 'value']],
    'text-font': ['Noto Sans Medium'],
    'text-size': isPhoneInline(inlineSize) ? 13 : 17,
    'text-allow-overlap': true,
  }
}

const GRID = 24

// The grid point inside the largest polygon that is farthest from its edges. A centroid can fall outside.
export function interiorPoint(geometry) {
  const polygons = geometry.type === 'MultiPolygon' ? geometry.coordinates : [geometry.coordinates]
  const area = ([ring]) => Math.abs(ring.reduce((sum, [x, y], i) => {
    const [nx, ny] = ring[(i + 1) % ring.length]
    return sum + x * ny - nx * y
  }, 0))
  const rings = polygons.reduce((a, b) => (area(b) > area(a) ? b : a))
  const xs = rings[0].map((p) => p[0])
  const ys = rings[0].map((p) => p[1])
  const [west, east, south, north] = [Math.min(...xs), Math.max(...xs), Math.min(...ys), Math.max(...ys)]
  // A degree of longitude is shorter than one of latitude; compare distances on one scale.
  const k = Math.cos((((south + north) / 2) * Math.PI) / 180)
  let best = rings[0][0]
  let clearance = -1
  for (let i = 1; i < GRID; i++) {
    for (let j = 1; j < GRID; j++) {
      const x = west + ((east - west) * i) / GRID
      const y = south + ((north - south) * j) / GRID
      let inside = false
      let nearest = Infinity
      // Even-odd across the outer ring and the holes.
      for (const ring of rings) {
        for (let a = 0, b = ring.length - 1; a < ring.length; b = a++) {
          const [ax, ay] = ring[a]
          const [bx, by] = ring[b]
          if ((ay > y) !== (by > y) && x < ((bx - ax) * (y - ay)) / (by - ay) + ax) inside = !inside
          const px = (ax - x) * k
          const py = ay - y
          const dx = (bx - ax) * k
          const dy = by - ay
          const t = Math.max(0, Math.min(1, -(px * dx + py * dy) / (dx * dx + dy * dy || 1)))
          nearest = Math.min(nearest, (px + t * dx) ** 2 + (py + t * dy) ** 2)
        }
      }
      if (inside && nearest > clearance) {
        clearance = nearest
        best = [x, y]
      }
    }
  }
  return best
}

// One point per province that has a forecast, carrying its number.
export function uvPoints(boundaries, payload) {
  const values = new Map((payload?.areas ?? []).map((a) => [a.slug, a.value]))
  const features = (boundaries?.features ?? [])
    .filter((f) => values.has(f.properties?.slug))
    .map((f) => ({
      type: 'Feature',
      geometry: { type: 'Point', coordinates: interiorPoint(f.geometry) },
      properties: { slug: f.properties.slug, value: values.get(f.properties.slug) },
    }))
  return { type: 'FeatureCollection', features }
}

// The data-t-uv-* attributes, grouped. Missing ones read as ''.
export function readUVTexts(d) {
  const s = (k) => d[k] || ''
  return {
    toggle: s('tUvToggle'),
    legend: s('tUvLegend'),
    credit: s('tUvCredit'),
    // The hyphen stays in the dataset key: a digit follows it.
    levels: UV_COLOURS.map((_, i) => s(`tUvLevel-${i}`)),
    info: {
      label: s('tUvInfoLabel'),
      title: s('tUvInfoTitle'),
      body: s('tUvInfoBody'),
      note: s('tUvInfoNote'),
      link: s('tUvInfoLink'),
    },
  }
}
