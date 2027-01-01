// @vitest-environment jsdom
//
// jsdom for the renderLegend half: the swatch is built with createElementNS and
// the assertion that matters is on a real attribute, not on a string of markup.
import { readFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'
import { describe, it, expect, vi } from 'vitest'
import { LEGEND_CLASSES, buildPollenRows, buildSeaRows, buildWindRow, legendRows, legendTitle, rampGradient, renderLegend, setWindRow } from '../legend.js'

// Shaped like /api/v1/scales: ascending, upper INCLUSIVE, the top band open
// (upper === null), and both label languages present — internal/api/scales.go
// carries label and label_bg, and scales_test.go rejects an empty one. The
// legend therefore needs no catalogue entry for the ramp itself.
const BANDS = [
  { upper: 20, colour: '#3c9', label: 'Good', label_bg: 'Добро' },
  { upper: 50, colour: '#fc3', label: 'Moderate', label_bg: 'Умерено' },
  { upper: null, colour: '#c33', label: 'Poor', label_bg: 'Лошо' },
]

const WORDS = { upTo: 'до {to}', between: 'от {from} до {to}', above: 'над {from}' }
const OPTS = { noDataColour: '#999', noDataLabel: 'Недостатъчно данни', lang: 'bg', words: WORDS }

describe('legendRows', () => {
  it('separates the bands from the no-data row', () => {
    const { bands, noData } = legendRows(BANDS, OPTS)
    expect(bands).toHaveLength(3)
    expect(noData).toEqual({ colour: '#999', label: 'Недостатъчно данни' })
  })

  // The number drawn on a band is its own upper bound, because the bands run
  // highest-first and that bound is the boundary along its TOP edge — shared
  // with the band above it. The topmost band is open and has no such boundary.
  it('gives each band the boundary at its own top edge, and the open band none', () => {
    expect(legendRows(BANDS, OPTS).bands.map((b) => b.edge)).toEqual(['20', '50', ''])
  })

  // Without it the key stops at the last band boundary and never says what the
  // top of the bar means — a reader seeing the top colour cannot tell 60 from 400.
  it('prints the scale ceiling at the top of the bar when the top band carries one', () => {
    const withCeiling = BANDS.map((b, i) => (i === 2 ? { ...b, ceiling: 500 } : b))
    expect(legendRows(withCeiling, OPTS).bands.map((b) => b.edge)).toEqual(['20', '50', '500'])
  })

  // The edge numbers are aria-hidden, so the thresholds need their own text.
  it('gives each band its range as words, lowest band first', () => {
    expect(legendRows(BANDS, OPTS).bands.map((b) => b.range)).toEqual(['до 20', 'от 20 до 50', 'над 50'])
  })

  it('picks the Bulgarian label for bg and the English one otherwise', () => {
    expect(legendRows(BANDS, OPTS).bands[0].label).toBe('Добро')
    expect(legendRows(BANDS, { ...OPTS, lang: 'en' }).bands[0].label).toBe('Good')
  })

  // A metric with no band table (see metricNote/hasScale in map.js) still gets
  // a legend, because grey dots are still on the map and still need explaining.
  it('returns no bands but still a no-data row when the metric has none', () => {
    const { bands, noData } = legendRows([], OPTS)
    expect(bands).toEqual([])
    expect(noData.label).toBe('Недостатъчно данни')
  })

  it('tolerates a missing scales response', () => {
    expect(legendRows(null, OPTS).bands).toEqual([])
  })
})

describe('renderLegend', () => {
  const draw = (over = {}) => {
    // A <details> carrying the container classes, the way mountChrome builds
    // it: the element owns the fold, so the renderer never creates it.
    const el = document.createElement('details')
    el.className = LEGEND_CLASSES
    el.open = true
    renderLegend(el, {
      title: 'Качество на въздуха',
      toggleLabel: 'Легенда',
      ...legendRows(BANDS, OPTS),
      info: { label: 'Какво означават цветовете', onOpen: () => {} },
      bandsLabel: 'Нива за ФПЧ2.5, стойности в µg/m³',
      ...over,
    })
    return el
  }

  // The CSP has no 'unsafe-inline' for style-src, so a band colour written as
  // style="background:…" is dropped by the browser and the swatch renders
  // invisible — a failure no test that only checks for an element would catch.
  // An SVG fill is a presentation attribute, which style-src does not cover.
  it('paints swatches with an SVG fill attribute and never an inline style', () => {
    const el = draw()
    const fills = [...el.querySelectorAll('rect')].map((r) => r.getAttribute('fill'))
    expect(fills).toEqual(['#c33', '#fc3', '#3c9', '#999'])
    expect(el.querySelectorAll('[style]')).toHaveLength(0)
  })

  // A11Y-05: each band swatch carries its class outline, so the key and the map match without hue.
  // The weight and ink come from app.css, keyed on data-class.
  it('outlines each band swatch at its class weight, worst heaviest, and the no-data swatch not at all', () => {
    const el = draw()
    const bands = [...el.querySelectorAll('.scale__band-swatch rect')]
    expect(bands.map((r) => r.getAttribute('data-class'))).toEqual(['2', '1', '0'])
    for (const r of bands) {
      expect(r.classList.contains('class-outline')).toBe(true)
      expect(r.getAttribute('vector-effect')).toBe('non-scaling-stroke')
    }
    expect(el.querySelector('.scale__none rect').hasAttribute('stroke')).toBe(false)
  })

  // The order IS the meaning: the boundary numbers are positioned on the seam
  // at the top of each band, so a list built in the served (ascending) order
  // puts every number against the wrong pair of colours.
  it('runs the bands highest first, with the boundary on each band top', () => {
    const el = draw()
    expect([...el.querySelectorAll('.scale__band-name')].map((n) => n.textContent))
      .toEqual(['Лошо', 'Умерено', 'Добро'])
    expect([...el.querySelectorAll('.scale__band-edge')].map((n) => n.textContent))
      .toEqual(['', '50', '20'])
  })

  // Sighted readers get the thresholds from the edge numbers on the seams.
  // The numbers are aria-hidden, so each row carries its range as text the
  // reader hears after the band name.
  it('speaks each band name with its range, in the same row', () => {
    const rows = [...draw().querySelectorAll('.scale__band')]
    expect(rows.map((r) => r.querySelector('.scale__band-name').textContent + r.querySelector('.sr-only').textContent)).toEqual(['Лошо, над 50', 'Умерено, от 20 до 50', 'Добро, до 20'])
    for (const r of rows) expect(r.querySelector('.sr-only')).not.toBeNull()
  })

  // The unit is said once on the list, so rows do not repeat it.
  it('names the band list with the metric and its unit', () => {
    const list = draw().querySelector('.scale__bands')
    expect(list.getAttribute('aria-label')).toBe('Нива за ФПЧ2.5, стойности в µg/m³')
  })

  // Grey is not a step on the scale, it is the absence of one — so it sits
  // outside the bar rather than as a fourth segment welded to the bottom of it.
  it('keeps the no-data row out of the bar', () => {
    const el = draw()
    expect(el.querySelectorAll('.scale__bands--vertical .scale__band')).toHaveLength(3)
    expect(el.querySelector('.scale__none').textContent).toBe('Недостатъчно данни')
  })

  // Icon-only on desktop (app.css hides .scale__toggle-label there), and an
  // icon-only control still has to be announced as something — aria-label.
  // On a phone the same span becomes the folded pill's own visible name.
  it('names the fold by its visible text, and carries the metric label in a span for phones', () => {
    const toggle = draw().querySelector('summary')
    expect(toggle.hasAttribute('aria-label')).toBe(false)
    const label = toggle.querySelector('.scale__toggle-label')
    expect(label.textContent).toBe('Качество на въздуха')
  })

  // The bar is drawn, and it is drawn from THESE bands — the kit mockup's own
  // bar is a hardcoded six-stop EAQI gradient, which over a map painting any
  // other served scale would be showing colours the map does not use.
  it('draws the bar from the served colours and nothing else', () => {
    const el = draw()
    expect(el.querySelector('.scale__bar')).not.toBeNull()
    const ramp = el.style.getPropertyValue('--ramp')
    for (const band of BANDS) expect(ramp).toContain(band.colour)
    expect(ramp).not.toContain('#50f0e6') // the mockup's own first stop
  })

  it('turns the progressive bar on only when there is a ramp to draw', () => {
    expect(draw().classList.contains('scale--progressive')).toBe(true)
    const bare = draw({ ...legendRows([], OPTS) })
    expect(bare.classList.contains('scale--progressive')).toBe(false)
    expect(bare.querySelector('.scale__bar')).toBeNull()
    expect(bare.style.getPropertyValue('--ramp')).toBe('')
  })

  // The phone key lays the same bar left-to-right; --ramp-h carries that axis.
  it('sets a horizontal ramp alongside the vertical one', () => {
    const el = draw()
    const rampH = el.style.getPropertyValue('--ramp-h')
    expect(rampH.startsWith('linear-gradient(to right')).toBe(true)
    const bare = draw({ ...legendRows([], OPTS) })
    expect(bare.style.getPropertyValue('--ramp-h')).toBe('')
  })

  // The bar is not a band, and the rows underneath it are the accessible copy.
  it('hides the bar from a screen reader', () => {
    expect(draw().querySelector('.scale__bar').getAttribute('aria-hidden')).toBe('true')
  })

  // The number beside a colour is what makes the bar a scale rather than a
  // "more is worse" arrow, so the rows keep their edges under the bar too.
  it('keeps the boundary numbers when the bar goes on', () => {
    expect([...draw().querySelectorAll('.scale__band-edge')].map((n) => n.textContent))
      .toEqual(['', '50', '20'])
  })

  // The legend is styled by the design kit, so every kit class it emits has to
  // be a class the kit actually defines. A misspelt BEM name is the worst kind
  // of failure here: nothing errors, no test that only looks for the element
  // fails, and the row simply renders unstyled. Read from components.css rather
  // than restated, so the kit renaming a class breaks this and not production.
  it('emits only kit classes that components.css defines', () => {
    // join(dirname(fileURLToPath(...))), not new URL(..., import.meta.url) —
    // see panel.test.js: Vite turns the latter into an asset import and then
    // rejects the path for being outside the project root.
    const here = dirname(fileURLToPath(import.meta.url))
    // The kit plus the app's own sheet: the (i) is not a kit control — the kit
    // has no notion of a scale citing an authority — and app.css is where the
    // app's own BEM classes live (.gauge__dial and the rest).
    const css = readFileSync(
      join(here, '..', '..', '..', '..', 'design-kit', 'components.css'), 'utf8')
      + readFileSync(join(here, '..', '..', '..', '..', 'internal', 'web', 'static', 'app.css'), 'utf8')
    const emitted = new Set(LEGEND_CLASSES.split(' '))
    const el = draw()
    // The container's own classes too: renderLegend adds one to it, and a
    // modifier the kit does not define is the same silent failure there.
    for (const c of el.classList) emitted.add(c)
    for (const node of el.querySelectorAll('*')) {
      // Both separators: the modifiers are what switch this from a block under
      // the map to an overlay on it, and are as easy to misspell as the parts.
      for (const c of node.classList) if (c.includes('__') || c.includes('--')) emitted.add(c)
    }
    expect([...emitted].sort()).toEqual([
      'legend__label', 'legend__row',
      'scale', 'scale--named', 'scale--onmap', 'scale--progressive', 'scale--vertical',
      'scale__band', 'scale__band-edge', 'scale__band-name', 'scale__band-swatch',
      'scale__bands', 'scale__bands--vertical', 'scale__bar', 'scale__info',
      'scale__label', 'scale__none', 'scale__toggle', 'scale__toggle-label',
    ])
    for (const c of emitted) {
      expect(css, `components.css defines no .${c}`).toMatch(new RegExp(`\\.${c}\\b`))
    }
  })

  // showLegend is called on every refresh, including passes that fetch nothing.
  it('replaces its contents rather than appending on every repaint', () => {
    const el = draw()
    renderLegend(el, { title: 'x', toggleLabel: 'y', ...legendRows(BANDS, OPTS) })
    expect(el.querySelectorAll('.scale__bands')).toHaveLength(1)
    expect(el.querySelectorAll('summary')).toHaveLength(1)
  })

  // A repaint must not detach the focused toggle: a detached node drops focus to body.
  it('keeps keyboard focus on the toggle across a repaint', () => {
    const el = draw()
    document.body.appendChild(el)
    const toggle = el.querySelector(':scope > .scale__toggle')
    toggle.tabIndex = 0
    toggle.focus()
    expect(document.activeElement).toBe(toggle)
    renderLegend(el, { title: 'x', toggleLabel: 'y', ...legendRows(BANDS, OPTS) })
    expect(el.firstElementChild).toBe(toggle)
    expect(document.activeElement).toBe(toggle)
    el.remove()
  })

  it('gives a kept (i) the new title, name and handler, and drops it with the scale', () => {
    const el = draw()
    const paint = (title, info) => renderLegend(el, { title, toggleLabel: 'y', info, ...legendRows(BANDS, OPTS) })
    const first = vi.fn()
    const second = vi.fn()
    paint('one', { label: 'a', onOpen: first })
    paint('two', { label: 'b', onOpen: second })
    const buttons = el.querySelectorAll('.scale__info')
    expect(buttons).toHaveLength(1)
    buttons[0].click()
    expect(first).not.toHaveBeenCalled()
    expect(second).toHaveBeenCalledOnce()
    expect(buttons[0].getAttribute('aria-label')).toBe('b')
    expect(el.querySelector('.scale__label').textContent).toBe('two')
    paint('three', null)
    expect(el.querySelector('.scale__info')).toBeNull()
  })

  // A reader who folded the key away must not have it reopened under them by
  // the next refresh. The state lives on the <details>, which the renderer does
  // not touch — this is the assertion that keeps it that way.
  it('leaves the fold as the reader left it', () => {
    const el = draw()
    el.open = false
    renderLegend(el, { title: 'x', toggleLabel: 'y', ...legendRows(BANDS, OPTS) })
    expect(el.open).toBe(false)
  })
})

describe('rampGradient', () => {
  // The bar is a blend now, and the map is too. One position per stop, never a
  // pair: a pair is a hard step, and a stepped key over a blended map would
  // hide every distinction the hexes draw.
  it('gives every stop one position, so the colours run together', () => {
    expect(rampGradient(BANDS)).toBe(
      'linear-gradient(to top, #3c9 0.000%, #3c9 16.667%, #fc3 50.000%, #c33 83.333%, #c33 100.000%)',
    )
  })

  // The rows are 34px each whatever their bands span, so the anchors have to be
  // evenly spaced. Spaced by value, every boundary number would sit against the
  // wrong pair of colours.
  it('spaces the anchors by row, not by how much value a band covers', () => {
    const wide = [
      { upper: 1, colour: '#a' },
      { upper: 500, colour: '#b' },
      { upper: null, colour: '#c' },
    ]
    expect(rampGradient(wide)).toBe(rampGradient(BANDS).replace(/#3c9|#fc3|#c33/g,
      (c) => ({ '#3c9': '#a', '#fc3': '#b', '#c33': '#c' })[c]))
  })

  // Bottom to top, matching the list above it, which runs highest-first.
  it('reads upward, the way the numbers beside it do', () => {
    expect(rampGradient(BANDS).startsWith('linear-gradient(to top, #3c9')).toBe(true)
  })

  it('draws nothing for a scale that is not one', () => {
    expect(rampGradient([])).toBe('')
    expect(rampGradient(null)).toBe('')
  })
})

// The caption of the key. "Air quality" is the same phrase for every metric
// and is wrong outright once the map paints temperature.
describe('legendTitle', () => {
  it('names the metric and what it is measured in', () => {
    expect(legendTitle({ label: 'ФПЧ2.5', unit: 'µg/m³', fallback: 'x' })).toBe('ФПЧ2.5, µg/m³')
  })

  // A key with no unit still says something; a key with only a unit does not.
  it('degrades to the name alone with no unit', () => {
    expect(legendTitle({ label: 'ФПЧ2.5', unit: '', fallback: 'x' })).toBe('ФПЧ2.5')
    expect(legendTitle({ label: 'ФПЧ2.5', fallback: 'x' })).toBe('ФПЧ2.5')
  })

  it('falls back only when the metric has no name', () => {
    expect(legendTitle({ label: '', unit: 'µg/m³', fallback: 'Air quality' })).toBe('Air quality')
    expect(legendTitle({ fallback: 'Air quality' })).toBe('Air quality')
  })

  it('never renders the empty string as a name', () => {
    expect(legendTitle({ label: '   ', unit: 'µg/m³', fallback: 'Air quality' })).toBe('Air quality')
    expect(legendTitle({})).toBe('')
  })

  it('trims both halves', () => {
    expect(legendTitle({ label: ' PM2.5 ', unit: ' µg/m³ ' })).toBe('PM2.5, µg/m³')
  })
})

// The (i) is the only route to the guideline behind the colours, so it has to
// survive a repaint — and it must not appear before a scale has loaded, when it
// would open a dialog with nothing in it.
describe('the scale info button', () => {
  const drawWith = (info) => {
    const el = document.createElement('details')
    renderLegend(el, { title: 't', toggleLabel: 'l', ...legendRows(BANDS, OPTS), info })
    return el
  }

  it('is named, icon-only, and calls back on click', () => {
    const onOpen = vi.fn()
    const button = drawWith({ label: 'Какво означават цветовете', onOpen }).querySelector('.scale__info')
    expect(button.textContent).toBe('')
    expect(button.getAttribute('aria-label')).toBe('Какво означават цветовете')
    expect(button.type).toBe('button')
    button.click()
    expect(onOpen).toHaveBeenCalledTimes(1)
  })

  it('is absent while there is no scale to describe', () => {
    expect(drawWith(null).querySelector('.scale__info')).toBeNull()
  })
})


// The legend and the refresh cluster share the bottom bar. Stacked absolutely in
// one corner, the folded legend once vanished under the cluster; in the bar's
// flex row they sit side by side instead.
describe('the on-map legend and the refresh cluster', () => {
  const appCSS = () => {
    const here = dirname(fileURLToPath(import.meta.url))
    return readFileSync(join(here, '..', '..', '..', '..', 'internal', 'web', 'static', 'app.css'), 'utf8')
  }

  it('lays the folded legend and the cluster out in the bar row, not stacked', () => {
    const css = appCSS()
    expect(css).toMatch(/\.map-bar \{[^}]*display:\s*flex/)
    const legend = /\n\.map-shell \.scale--onmap \{([^}]*)\}/.exec(css)
    expect(legend, '.map-shell .scale--onmap rule missing').not.toBeNull()
    expect(legend[1]).toMatch(/position:\s*relative/)
    const cluster = /\n\.map-freshness \{([^}]*)\}/.exec(css)
    expect(cluster, '.map-freshness rule missing').not.toBeNull()
    expect(cluster[1]).not.toMatch(/position:\s*absolute/)
    expect(cluster[1]).toMatch(/margin-inline-start:\s*0/)
  })
})

describe('sea legend rows', () => {
  const colours = { excellent: '#0b4f9c', good: '#3a8fd9', sufficient: '#8cc5e8', poor: '#8e3a9c', not_classified: '#9ca3af' }
  const t = { legend: 'Bathing water', classes: { excellent: 'Excellent', good: 'Good', sufficient: 'Sufficient', poor: 'Poor', not_classified: 'Not classified' } }

  it('names every class beside its marker colour, and starts hidden', () => {
    const el = buildSeaRows(t, colours)
    expect(el.hidden).toBe(true)
    expect(el.classList.contains('scale__sea')).toBe(true)
    expect(el.textContent).toContain('Bathing water')
    const rows = [...el.querySelectorAll('.legend__row')]
    expect(rows.map((r) => r.textContent)).toEqual(['Excellent', 'Good', 'Sufficient', 'Poor', 'Not classified'])
    expect(rows.map((r) => r.querySelector('rect').getAttribute('fill'))).toEqual(Object.values(colours))
  })
})

describe('pollen legend rows', () => {
  const t = {
    legend: 'Pollen forecast',
    levels: { low: 'Low', moderate: 'Moderate', high: 'High' },
  }

  it('names the three levels in rank order, each with its own swatch class, and starts hidden', () => {
    const el = buildPollenRows(t)
    expect(el.hidden).toBe(true)
    expect(el.classList.contains('scale__pollen')).toBe(true)
    expect(el.querySelector('.scale__pollen-head').textContent).toBe('Pollen forecast')
    const rows = [...el.querySelectorAll('.legend__row')]
    expect(rows.map((r) => r.textContent)).toEqual(['Low', 'Moderate', 'High'])
    expect(rows.map((r) => r.querySelector('svg').getAttribute('class'))).toEqual([
      'legend-swatch legend-swatch--pollen legend-swatch--pollen-low',
      'legend-swatch legend-swatch--pollen legend-swatch--pollen-moderate',
      'legend-swatch legend-swatch--pollen legend-swatch--pollen-high',
    ])
  })
})

describe('wind legend row', () => {
  it('carries the label and a glyph, and starts hidden', () => {
    const row = buildWindRow('Wind: direction and strength')
    expect(row.textContent).toBe('Wind: direction and strength')
    expect(row.hidden).toBe(true)
    expect(row.querySelector('svg')).not.toBeNull()
  })

  it('does not reuse the no-data class, which other code selects on', () => {
    const row = buildWindRow('Wind')
    expect(row.classList.contains('scale__none')).toBe(false)
    expect(row.classList.contains('scale__wind')).toBe(true)
  })

  it('draws 2-3 curved streaks in the streak blue in streaks mode', () => {
    const row = buildWindRow('Wind')
    setWindRow(row, { on: true, mode: 'streaks' })
    const paths = row.querySelectorAll('svg path')
    expect(paths.length).toBeGreaterThanOrEqual(2)
    expect(paths.length).toBeLessThanOrEqual(3)
    for (const p of paths) {
      expect(p.getAttribute('d')).toMatch(/[QCqc]/)
      expect(p.getAttribute('stroke')).toBe('currentColor')
    }
    expect(row.querySelector('svg').dataset.mode).toBe('streaks')
  })

  it('draws an arrow in arrows mode', () => {
    const row = buildWindRow('Wind')
    setWindRow(row, { on: true, mode: 'arrows' })
    expect(row.querySelector('svg').dataset.mode).toBe('arrows')
    expect(row.querySelectorAll('svg path')).toHaveLength(1)
  })

  it('is hidden again when wind goes off', () => {
    const row = buildWindRow('Wind')
    setWindRow(row, { on: true, mode: 'streaks' })
    expect(row.hidden).toBe(false)
    setWindRow(row, { on: false, mode: 'streaks' })
    expect(row.hidden).toBe(true)
  })
})

// jsdom does not resolve logical border properties, so this reads the sheet; e2e/pollen-layer.spec.js checks the computed rule.
describe('legend section separators', () => {
  const css = readFileSync(join(dirname(fileURLToPath(import.meta.url)), '..', '..', '..', '..', 'internal', 'web', 'static', 'app.css'), 'utf8')

  it('restores the rule on a pollen-mode section that follows a visible one', () => {
    for (const next of ['.scale__sea', '.scale__pollen', '.scale__uv']) {
      const re = new RegExp(`\\.scale--pollen > [^{]*:not\\(\\[hidden\\]\\) ~ \\.scale__${next.slice(8)}(?![\\w-])[^{]*\\{[^}]*border-block-start:\\s*1px solid`)
      expect(re.test(css), `no separator restored above ${next}`).toBe(true)
    }
  })
})
