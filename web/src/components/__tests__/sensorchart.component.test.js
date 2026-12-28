// @vitest-environment jsdom
import { describe, it, expect, vi, afterEach } from 'vitest'
import { mount, unmount } from 'svelte'
import { SvelteMap } from 'svelte/reactivity'
import SensorChart from '../SensorChart.svelte'
import { clearCache } from '../../lib/api.js'
import { setScales, setSensors } from '../../lib/sensors.svelte.js'
import { flushSync } from 'svelte'
import { createCompare } from '../../lib/compare.svelte.js'
import { createFreshness } from '../../lib/freshness.svelte.js'
import { createPanelLink } from '../../lib/panellink.svelte.js'
import { createViewState } from '../../lib/viewstate.svelte.js'

// Same stub as chart.component.test.js: uPlot needs layout jsdom has not got,
// and what this suite is about is which URL was asked for and which series
// reached the constructor.
const uplotCalls = []
vi.mock('uplot', () => ({
  default: vi.fn(function (opts, data, el) {
    uplotCalls.push({ opts, data, el })
    this.setSize = vi.fn()
    this.setData = vi.fn()
    this.scales = { x: { min: data[0][0], max: data[0][data[0].length - 1] } }
  }),
}))

const OPTIONS = [
  { metric: 'P2', label: 'ФПЧ2.5' },
  { metric: 'P1', label: 'ФПЧ10' },
  { metric: 'temperature', label: 'Температура' },
]

// The axis rule is per unit, so the units are what the component reads.
const SCALES = [
  { metric: 'P2', unit: 'µg/m³' },
  { metric: 'P1', unit: 'µg/m³' },
  { metric: 'temperature', unit: '°C' },
]

const props = {
  stationId: 42,
  // The station's two boxes: particulate on 42, climate on 43. Distinct ids
  // because charting temperature against the STATION id would silently ask the
  // particulate box for a reading it never took.
  sources: { P2: 42, P1: 42, temperature: 43 },
  options: OPTIONS,
  periods: ['24h', '7d'],
  periodLabels: ['24 часа', '7 дни'],
  initialPeriod: '24h',
  initialMetric: 'P2',
  metricLegend: 'Показател',
  periodLegend: 'Период',
  customLabel: 'Избран период',
  fromLabel: 'От',
  toLabel: 'До',
  nowLabel: 'Now',
  resetLabel: 'Върни изгледа',
  rangeInvalid: 'Изберете начало и край.',
  colours: ['rgb(1, 2, 3)', 'rgb(4, 5, 6)', 'rgb(7, 8, 9)'],
  timeLabel: 'Време',
  empty: 'Няма измервания.',
  unavailable: 'Данните не са налични.',
  text: {
    summary: '{metric}, {period}: latest {latest}, lowest {min}, highest {max}.',
    none: '{metric}, {period}: no readings.',
    captionHourly: 'Hourly averages for {metric}, {period}',
    captionDaily: 'Daily averages for {metric}, {period}',
  },
}

let component
afterEach(() => {
  clearCache()
  if (component) unmount(component)
  vi.restoreAllMocks()
  uplotCalls.length = 0
  setScales(null)
})

function seriesResponse() {
  return new Response(JSON.stringify({ t: ['2026-08-14T00:00:00Z', '2026-08-14T01:00:00Z'], v: [12.3, 13.1] }), { status: 200 })
}

function render(extra) {
  setScales(SCALES)
  vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} })
  const fetched = []
  vi.spyOn(globalThis, 'fetch').mockImplementation((url) => {
    fetched.push(String(url))
    return Promise.resolve(seriesResponse())
  })
  const target = document.createElement('div')
  document.body.appendChild(target)
  // Descriptors, not a spread: a spread would read a getter once and freeze it.
  component = mount(SensorChart, { target, props: Object.defineProperties({ ...props }, Object.getOwnPropertyDescriptors(extra ?? {})) })
  return { target, fetched }
}

function tick(target, metric) {
  const box = target.querySelector(`input[name="panel-metric"][value="${metric}"]`)
  box.checked = !box.checked
  box.dispatchEvent(new Event('change', { bubbles: true }))
}

function setValue(el, value) {
  el.value = value
  el.dispatchEvent(new Event('change', { bubbles: true }))
}

const periodSelect = (target) => target.querySelector('#panel-period-select')

// The two range inputs are only rendered once the select says custom.
async function chooseCustom(target) {
  setValue(periodSelect(target), 'custom')
  await vi.waitFor(() => expect(target.querySelector('#panel-period-from')).not.toBeNull())
}

describe('SensorChart.svelte', () => {
  it('asks the device that recorded the metric, not the station', async () => {
    const { target, fetched } = render()
    await vi.waitFor(() => expect(fetched).toHaveLength(1))
    expect(fetched[0]).toContain('/api/v1/sensor/42/series')

    tick(target, 'temperature')
    await vi.waitFor(() => expect(fetched).toHaveLength(2))
    expect(fetched[1]).toContain('/api/v1/sensor/43/series')
    expect(fetched[1]).toContain('metric=temperature')
  })

  it('refetches the series when the refresh stamp moves', async () => {
    const stamp = new SvelteMap([['at', 1]])
    const { fetched } = render({ get stamp() { return stamp.get('at') } })
    await vi.waitFor(() => expect(fetched).toHaveLength(1))
    clearCache()
    stamp.set('at', 2)
    await vi.waitFor(() => expect(fetched).toHaveLength(2))
    expect(fetched[1]).toBe(fetched[0])
  })

  it('falls back to the station id for a metric with no source of its own', async () => {
    const { fetched } = render({ sources: null })
    await vi.waitFor(() => expect(fetched).toHaveLength(1))
    expect(fetched[0]).toContain('/api/v1/sensor/42/series')
  })

  it('re-requests the same metric over the window the reader picked', async () => {
    const { target, fetched } = render()
    await vi.waitFor(() => expect(fetched).toHaveLength(1))
    expect(fetched[0]).toContain('period=24h')

    setValue(periodSelect(target), '7d')
    await vi.waitFor(() => expect(fetched).toHaveLength(2))
    expect(fetched[1]).toContain('period=7d')
    expect(fetched[1]).toContain('metric=P2')
  })

  it('opens on the server default metric', async () => {
    const { target } = render()
    await vi.waitFor(() => expect(uplotCalls).toHaveLength(1))
    expect(target.querySelector('input[name="panel-metric"][value="P2"]').checked).toBe(true)
  })

  // A climate-only address does not measure the map's default. Seeding the
  // switcher with it would open the panel on an empty frame for a station that
  // has data to show.
  it('opens on a metric the station measures when it does not measure the default', async () => {
    const { fetched } = render({
      options: [OPTIONS[2]],
      sources: { temperature: 43 },
      initialMetric: 'P2',
    })
    await vi.waitFor(() => expect(fetched).toHaveLength(1))
    expect(fetched[0]).toContain('metric=temperature')
  })

  it('draws a second metric of another unit on its own scale, in its own colour', async () => {
    const { target, fetched } = render()
    await vi.waitFor(() => expect(fetched).toHaveLength(1))

    tick(target, 'temperature')
    await vi.waitFor(() => expect(fetched).toHaveLength(2))
    await vi.waitFor(() => expect(uplotCalls.at(-1).opts.series).toHaveLength(3))
    const { series } = uplotCalls.at(-1).opts
    expect(series[1].scale).toBe('y')
    expect(series[1].stroke).toBe(props.colours[0])
    expect(series[2].scale).toBe('y2')
    expect(series[2].stroke).toBe(props.colours[1])
  })

  // Two metrics counted in micrograms are the same quantity: two scales would
  // draw them against two different ranges and make the smaller look the larger.
  it('keeps two metrics of the same unit on one scale', async () => {
    const { target } = render()
    await vi.waitFor(() => expect(uplotCalls).toHaveLength(1))

    tick(target, 'P1')
    await vi.waitFor(() => expect(uplotCalls.at(-1).opts.series).toHaveLength(3))
    const { series } = uplotCalls.at(-1).opts
    expect(series[1].scale).toBe('y')
    expect(series[2].scale).toBe('y')
  })

  // A chart with no series is an empty frame the reader cannot get out of
  // except by finding the tick again.
  it('refuses to untick the last metric', async () => {
    const { target } = render()
    await vi.waitFor(() => expect(uplotCalls).toHaveLength(1))

    tick(target, 'P2')
    await Promise.resolve()
    expect(target.querySelector('input[name="panel-metric"][value="P2"]').checked).toBe(true)
    expect(uplotCalls.at(-1).opts.series).toHaveLength(2)
  })

  it('asks for the custom window only once both ends are set, earliest first', async () => {
    const { target, fetched } = render()
    await vi.waitFor(() => expect(fetched).toHaveLength(1))

    await chooseCustom(target)
    setValue(target.querySelector('#panel-period-from'), '2026-08-14T00:00')
    await Promise.resolve()
    expect(fetched).toHaveLength(1)
    expect(target.querySelector('.chart-message').textContent).toContain(props.rangeInvalid)

    setValue(target.querySelector('#panel-period-to'), '2026-08-15T00:00')
    await vi.waitFor(() => expect(fetched).toHaveLength(2))
    expect(fetched[1]).toContain('period=custom')
    expect(fetched[1]).toContain('from=')
    expect(fetched[1]).toContain('to=')
  })

  // Typing "2026-08-14T00:00" by hand is the thing the reader should never have
  // to do: the browser has a calendar and a clock dial behind showPicker(), and
  // clicking anywhere on the field is what opens it.
  it('opens the browser calendar when a range field is clicked', async () => {
    const { target } = render()
    await chooseCustom(target)

    const opened = []
    for (const id of ['#panel-period-from', '#panel-period-to']) {
      const input = target.querySelector(id)
      input.showPicker = () => opened.push(id)
      input.click()
    }
    expect(opened).toEqual(['#panel-period-from', '#panel-period-to'])
  })

  // A field the reader has to fill in with the current time by hand is a field
  // they will fill in wrong: the end of a range is "now" far more often than it
  // is any other instant.
  it('fills the end of the range with the current time on request', async () => {
    vi.useFakeTimers()
    vi.setSystemTime(new Date(2026, 8, 8, 9, 30))
    try {
      const { target, fetched } = render()
      await vi.waitFor(() => expect(fetched).toHaveLength(1))

      await chooseCustom(target)
      setValue(target.querySelector('#panel-period-from'), '2026-09-07T09:30')
      target.querySelector('.chart-range__now').click()

      await vi.waitFor(() => expect(target.querySelector('#panel-period-to').value)
        .toBe('2026-09-08T09:30'))
      await vi.waitFor(() => expect(fetched.at(-1)).toContain('period=custom'))
    } finally {
      vi.useRealTimers()
    }
  })

  it('says nothing can be drawn when the range runs backwards', async () => {
    const { target, fetched } = render()
    await vi.waitFor(() => expect(fetched).toHaveLength(1))

    await chooseCustom(target)
    setValue(target.querySelector('#panel-period-from'), '2026-08-15T00:00')
    setValue(target.querySelector('#panel-period-to'), '2026-08-14T00:00')
    await Promise.resolve()
    expect(fetched).toHaveLength(1)
    expect(target.querySelector('.chart-message').textContent).toContain(props.rangeInvalid)
  })

  // Icon alone, so the row does not carry a fourth sentence beside three
  // controls that already read as sentences. The name still has to reach a
  // reader who cannot see the glyph (DESIGN.md §5.2a).
  it('resets from an icon that still states what it does', () => {
    const { target } = render()
    const btn = target.querySelector('.chart-reset')
    expect(btn.textContent.trim()).toBe('')
    expect(btn.getAttribute('aria-label')).toBe(props.resetLabel)
    expect(btn.getAttribute('title')).toBe(props.resetLabel)
    expect(btn.querySelector('svg').getAttribute('aria-hidden')).toBe('true')
  })

  it('reset returns the metric and the window to the view the panel opened on', async () => {
    const { target, fetched } = render()
    await vi.waitFor(() => expect(fetched).toHaveLength(1))

    tick(target, 'temperature')
    setValue(periodSelect(target), '7d')
    await vi.waitFor(() => expect(fetched.at(-1)).toContain('period=7d'))

    target.querySelector('.chart-reset').click()
    await vi.waitFor(() => expect(uplotCalls.at(-1).opts.series).toHaveLength(2))
    // No new request: the opening view is still in the cache. What reset owes
    // the reader is that view back, so the controls are what this asserts.
    expect(periodSelect(target).value).toBe('24h')
    expect(target.querySelector('input[name="panel-metric"][value="P2"]').checked).toBe(true)
    expect(target.querySelector('input[name="panel-metric"][value="temperature"]').checked).toBe(false)
  })

  it('rewrites the image summary and the table when the reader picks another period', async () => {
    const { target } = render()
    await vi.waitFor(() => expect(target.querySelector('[role="img"]')).not.toBeNull())
    expect(target.querySelector('[role="img"]').getAttribute('aria-label')).toContain('ФПЧ2.5, 24 часа: latest 13.1 µg/m³')
    expect(target.querySelector('table caption').textContent).toBe('Hourly averages for ФПЧ2.5, 24 часа')

    setValue(periodSelect(target), '7d')
    await vi.waitFor(() => expect(target.querySelector('[role="img"]')?.getAttribute('aria-label')).toContain('ФПЧ2.5, 7 дни:'))
    expect(target.querySelector('table caption').textContent).toBe('Hourly averages for ФПЧ2.5, 7 дни')
  })

  it('summarises every ticked metric in one image label', async () => {
    const { target } = render()
    await vi.waitFor(() => expect(target.querySelector('[role="img"]')).not.toBeNull())
    tick(target, 'temperature')
    await vi.waitFor(() => expect(target.querySelector('[role="img"]')?.getAttribute('aria-label')).toContain('Температура, 24 часа:'))
    expect(target.querySelector('[role="img"]').getAttribute('aria-label')).toContain('ФПЧ2.5, 24 часа:')
    expect([...target.querySelectorAll('table thead th')].map((h) => h.textContent))
      .toEqual(['Време', 'ФПЧ2.5 (µg/m³)', 'Температура (°C)'])
  })

  it('drops the image role while the next period loads, so a stale summary is never read out', async () => {
    const { target } = render()
    await vi.waitFor(() => expect(target.querySelector('[role="img"]')).not.toBeNull())
    // The next request never answers.
    globalThis.fetch.mockImplementation(() => new Promise(() => {}))
    setValue(periodSelect(target), '7d')
    await vi.waitFor(() => expect(target.querySelector('[role="img"]')).toBeNull())
    expect(target.querySelector('table')).toBeNull()
  })
})

describe('SensorChart comparing sensors', () => {
  const BODY = (p2 = 3) => ({
    sensors: {
      id: [42, 43, 50, 60, 70, 80], station: [42, 42, 50, 60, 70, 80],
      P2: [p2, null, 5, 6, 7, 8], P1: [1, null, null, null, null, null], temperature: [null, 9, null, null, null, null],
      measures: [['P2', 'P1'], ['temperature'], ['P2'], ['P2'], ['P2'], ['P2']],
      lon: [23.30, 23.30, 23.31, 23.32, 23.33, 23.34], lat: [42.7, 42.7, 42.7, 42.7, 42.7, 42.7],
    },
  })
  const compareLabels = {
    start: 'Compare', add: 'Add a sensor', nearest: 'Nearest', end: 'End', hint: 'Choose', remove: 'Remove sensor {id}', noData: 'No data', km: '{n} km', sensor: 'Sensor',
  }
  const compareColours = ['rgb(1, 2, 3)', 'rgb(4, 5, 6)', 'rgb(7, 8, 9)', 'rgb(10, 11, 12)']
  let vs, freshness, compare
  afterEach(() => { compare.destroy(); vs.destroy(); freshness.destroy(); setSensors(null) })

  function open(hash, extra = {}) {
    setSensors(BODY(), 'sofia')
    history.replaceState(null, '', `/${hash}`)
    vs = createViewState({ metrics: ['P2', 'P1', 'temperature'], defaultMetric: 'P2' })
    freshness = createFreshness({ now: () => 0 })
    compare = createCompare({ vs, fetchJSON: async () => ({}), freshness })
    const out = render({ compare, compareLabels, compareColours, ...extra })
    flushSync()
    return out
  }
  const last = () => uplotCalls.at(-1)
  const press = async (el) => { el.click(); for (let i = 0; i < 4; i++) await Promise.resolve(); flushSync(); await new Promise((r) => setTimeout(r)) }
  const plain = (url) => url.replace(/&.*/, '')

  it('draws a line per sensor on one axis, in the comparison colours and with no key', async () => {
    const { target, fetched } = open('#sensor=42&compare=50,60')
    await vi.waitFor(() => expect(uplotCalls.length).toBeGreaterThan(0))
    expect(new Set(fetched.map(plain))).toEqual(new Set([
      '/api/v1/sensor/42/series?metric=P2', '/api/v1/sensor/50/series?metric=P2', '/api/v1/sensor/60/series?metric=P2',
    ]))
    const { opts } = last()
    expect(opts.series.slice(1).map((s) => s.label)).toEqual(['Sensor 42', 'Sensor 50', 'Sensor 60'])
    expect(opts.series.slice(1).map((s) => s.scale)).toEqual(['y', 'y', 'y'])
    expect(opts.legend.show).toBe(false)
    expect(target.querySelectorAll('.compare-chip')).toHaveLength(3)
  })

  it('starts from the button: one metric, no nearby lines, and focus on the next step', async () => {
    const link = createPanelLink()
    link.metrics = ['P2', 'temperature']
    link.nearby = ['median']
    const { target } = open('#sensor=42', { link })
    expect(target.querySelector('#panel-nearby-menu')).not.toBeNull()
    await press(target.querySelector('.compare-start'))
    expect(link.metrics).toEqual(['P2'])
    expect(link.nearby).toEqual(['median'])
    expect(target.querySelector('.compare-start')).toBeNull()
    expect(target.querySelector('#panel-nearby-menu')).toBeNull()
    expect(document.activeElement.classList.contains('compare-add')).toBe(true)
    await vi.waitFor(() => expect(last().opts.series).toHaveLength(2))
    expect(target.querySelector('input[name="panel-metric"]').type).toBe('radio')
  })

  it('offers the nearest sensors that are not on the chart, and takes the list away at four', async () => {
    const { target } = open('#sensor=42&compare=50')
    await press(target.querySelector('#panel-compare'))
    const rows = [...target.querySelectorAll('#panel-compare-panel .compare-row')]
    expect(rows.map((r) => r.textContent)).toEqual(['Sensor 60 · 1.6 km', 'Sensor 70 · 2.5 km', 'Sensor 80 · 3.3 km'])
    await press(rows[0])
    expect(compare.stations.map((s) => s.id)).toEqual([42, 50, 60])
    await press(target.querySelector('#panel-compare'))
    await press(target.querySelector('#panel-compare-panel .compare-row'))
    expect(target.querySelector('.compare-add')).toBeNull()
    expect(document.activeElement.getAttribute('aria-label')).toBe('Remove sensor 70')
  })

  it('keeps the plot when a refresh moves only the current values', async () => {
    open('#sensor=42&compare=50')
    await vi.waitFor(() => expect(last()?.opts.series).toHaveLength(3))
    const drawn = uplotCalls.length
    setSensors(BODY(99), 'sofia')
    flushSync()
    await new Promise((r) => setTimeout(r, 20))
    expect(uplotCalls).toHaveLength(drawn)
  })

  it('asks nothing for a sensor without the metric and says so on its chip', async () => {
    const link = createPanelLink()
    link.metrics = ['temperature']
    const { target, fetched } = open('#sensor=42&compare=50', { link })
    await vi.waitFor(() => expect(uplotCalls.length).toBeGreaterThan(0))
    expect([...new Set(fetched.map(plain))]).toEqual(['/api/v1/sensor/43/series?metric=temperature'])
    expect(target.querySelectorAll('.compare-chip')[1].textContent).toContain('No data')
  })

  it('resets the metric and the period but not the comparison or the nearby choice', async () => {
    const link = createPanelLink()
    link.nearby = ['median']
    const { target } = open('#sensor=42&compare=50', { link })
    link.metrics = ['P1']
    link.period = '7d'
    flushSync()
    await press(target.querySelector('.chart-reset'))
    expect([link.metrics, link.period, link.nearby]).toEqual([['P2'], '24h', ['median']])
    expect(compare.active).toBe(true)
  })

  it('has it in the phone menu, only while no comparison is on and only where there is one', async () => {
    const items = async (target) => {
      await press(target.querySelector('.panel-more'))
      return [...target.querySelectorAll('.panel-menu__item')].map((b) => b.textContent.trim())
    }
    const { target } = open('#sensor=42', { nearbyLegend: 'Nearby', customLabel: 'Custom' })
    const off = await items(target)
    expect(off.findIndex((t) => t.startsWith('Nearby'))).toBe(0)
    expect(off[1]).toBe('Compare')
    await press(target.querySelectorAll('.panel-menu__item')[1])
    expect(compare.active).toBe(true)
    const on = await items(target)
    expect(on[0]).toBe('Custom…')
    expect(on).not.toContain('Compare')
  })

  it('offers nothing without a comparison store, as in the embed', () => {
    const { target } = open('#sensor=42', { compare: null })
    expect(target.querySelector('.compare-start')).toBeNull()
  })
})

describe('a station that does not measure the chosen metric', () => {
  const opts = (...ms) => ms.map((metric) => ({ metric, label: metric }))
  const shown = (options) => render({ options, initialMetric: 'SO2' }).target.querySelector('input[name="panel-metric"]:checked').value

  it('opens on PM2.5, then PM10, then the first in menu order', () => {
    expect(shown(opts('C6H6', 'P1', 'P2'))).toBe('P2')
    unmount(component)
    expect(shown(opts('C6H6', 'P1'))).toBe('P1')
    unmount(component)
    expect(shown(opts('C6H6', 'NO2', 'humidity'))).toBe('NO2')
  })
})
