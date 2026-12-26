// @vitest-environment jsdom
import { describe, it, expect, vi, afterEach } from 'vitest'
import { mount, unmount } from 'svelte'
import { SvelteMap } from 'svelte/reactivity'
import Chart from '../Chart.svelte'
import { clearCache } from '../../lib/api.js'
import { contrastRatio, legibleStroke } from '../../lib/axiscolour.js'

const WHITE_BG = 'rgb(255, 255, 255)' // Chart.svelte's fallback for --bg

// uPlot needs layout the jsdom environment does not provide, so it is stubbed:
// this test is about which BRANCH runs and what text the reader ends up with,
// which is exactly the part uPlot cannot tell us.
//
// The mock also records the constructor's own arguments (opts, data, el) —
// ported from the old islands/__tests__/chart.test.js "reaches uPlot
// construction" case (J5, review round 2): without this, a mutation that
// swapped `stroke: lineColour` for `stroke: title` (or vice versa) would pass
// every other assertion here.
const uplotCalls = []
vi.mock('uplot', () => ({
  default: vi.fn(function (opts, data, el) {
    uplotCalls.push({ opts, data, el })
    this.setSize = vi.fn()
    this.setData = vi.fn()
    this.scales = { x: { min: data[0][0], max: data[0][data[0].length - 1] } }
    uplotCalls.at(-1).instance = this
  }),
}))

const props = {
  url: '/api/v1/area/sofia/series?metric=P2&period=24h',
  lineColour: '#2563eb',
  title: 'PM2.5',
  valueLabel: 'µg/m³',
  empty: 'No readings in this window.',
  unavailable: 'Data is unavailable right now.',
}

let component
afterEach(() => {
  // lib/api.js caches by URL for the page's lifetime, and a module cache
  // outlives a test: without this, a later case asking for a URL an earlier
  // case fetched is answered from the cache and never reaches its own mock.
  clearCache()
  if (component) unmount(component)
  vi.restoreAllMocks()
  uplotCalls.length = 0
})

function render(extra) {
  const target = document.createElement('div')
  document.body.appendChild(target)
  // Descriptors, so a test can hand a bound prop as a getter and setter.
  component = mount(Chart, { target, props: Object.defineProperties({ ...props }, Object.getOwnPropertyDescriptors(extra ?? {})) })
  return target
}

describe('Chart.svelte', () => {
  // In the dock the frame is clipped to the plot area, so a message rendered
  // after it falls outside the clip and the reader sees an empty box.
  it.each([
    ['unavailable', () => vi.spyOn(globalThis, 'fetch').mockRejectedValue(new Error('boom')), props.unavailable],
    ['empty', () => vi.spyOn(globalThis, 'fetch').mockResolvedValue(new Response(JSON.stringify({ times: [], values: [] }))), props.empty],
  ])('draws the %s message inside the fill frame', async (_, arrange, text) => {
    arrange()
    vi.spyOn(console, 'error').mockImplementation(() => {})
    const target = render({ url: '/api/v1/area/inframe/series', fill: true })
    await vi.waitFor(() => expect(target.textContent).toContain(text))
    expect(target.querySelector('.chart-frame .chart-message')?.textContent).toBe(text)
  })

  it('says the data is unavailable when the fetch fails', async () => {
    vi.spyOn(globalThis, 'fetch').mockRejectedValue(new Error('boom'))
    // Ported from the old island suite: the console.error is kept
    // deliberately (a developer still needs the cause), so its call is
    // still proven here even though the visible behaviour is the text.
    const errors = vi.spyOn(console, 'error').mockImplementation(() => {})
    const target = render({ url: '/api/v1/area/fail/series' })
    await vi.waitFor(() => expect(target.textContent).toContain(props.unavailable))
    expect(errors).toHaveBeenCalled()
  })

  // Ported from the old island suite's "also explains a 429 the retry could
  // not clear": lib/api.js's own retry-cap logic is that module's test
  // responsibility, but this proves the component's catch branch still
  // stringifies whatever getJSON throws, 429-shaped or not, into the same
  // 'unavailable' text — not a distinct branch that could silently regress.
  it('says the data is unavailable when a 429 exceeds the retry cap', async () => {
    vi.spyOn(globalThis, 'fetch').mockResolvedValue(
      new Response(null, { status: 429, headers: { 'Retry-After': '86400' } }),
    )
    vi.spyOn(console, 'error').mockImplementation(() => {})
    const target = render({ url: '/api/v1/area/limited/series' })
    await vi.waitFor(() => expect(target.textContent).toContain(props.unavailable))
  })

  // An empty frame with no words on an air-quality page reads as "nothing to
  // report", i.e. as clean air. It must say why instead.
  it('says the window is empty rather than drawing an empty frame', async () => {
    vi.spyOn(globalThis, 'fetch').mockResolvedValue(
      new Response(JSON.stringify({ t: [], v: [] }), { status: 200 }),
    )
    const target = render({ url: '/api/v1/area/empty/series' })
    await vi.waitFor(() => expect(target.textContent).toContain(props.empty))
  })

  // uPlot draws one reading as a full plot: axes, legend, a lone dot. On an
  // air-quality page that reads as a trend the reader can follow, when all the
  // page knows is a single number. The empty state says which it is.
  it('says the window is empty rather than plotting a single reading as a trend', async () => {
    vi.spyOn(globalThis, 'fetch').mockResolvedValue(
      new Response(JSON.stringify({ t: ['2026-08-14T00:00:00Z'], v: [12.3] }), { status: 200 }),
    )
    vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} })
    const target = render({ url: '/api/v1/area/thin/series' })
    await vi.waitFor(() => expect(target.textContent).toContain(props.empty))
    expect(uplotCalls).toHaveLength(0)
  })

  // Ported from the old island suite's "reaches uPlot construction" case
  // (J5, review round 2): lineColour must land on the series stroke and
  // title on the chart title — not swapped. Deliberately distinct values so
  // a mutation swapping them fails this instead of coincidentally matching.
  it('passes lineColour as the series stroke and title as the chart title, not swapped', async () => {
    vi.spyOn(globalThis, 'fetch').mockResolvedValue(
      new Response(JSON.stringify({ t: ['2026-08-14T00:00:00Z', '2026-08-14T01:00:00Z'], v: [12.3, 13.1] }), { status: 200 }),
    )
    vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} })
    render({ title: 'PM2.5, Sofia', lineColour: '#2563eb' })

    await vi.waitFor(() => expect(uplotCalls).toHaveLength(1))
    expect(uplotCalls[0].opts.title).toBe('PM2.5, Sofia')
    expect(uplotCalls[0].opts.series[1].stroke).toBe('#2563eb')
  })

  // The x series carried no label, so uPlot supplied its own built-in English
  // "Time" — visible in the hover readout (the legend above IS that readout) on
  // an otherwise Bulgarian page. A default in someone else's library is still a
  // string this site shows its readers, so it comes from the catalogue.
  it('labels the time axis from the catalogue rather than letting uPlot default to English', async () => {
    vi.spyOn(globalThis, 'fetch').mockResolvedValue(
      new Response(JSON.stringify({ t: ['2026-08-14T00:00:00Z', '2026-08-14T01:00:00Z'], v: [12.3, 13.1] }), { status: 200 }),
    )
    vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} })
    render({ timeLabel: 'Време' })

    await vi.waitFor(() => expect(uplotCalls).toHaveLength(1))
    expect(uplotCalls[0].opts.series[0].label).toBe('Време')
  })

  // The map's panel has no height to spare: its x axis loses the title row, the hover readout keeps the name.
  it('a fill chart drops the time axis title but keeps it in the hover readout', async () => {
    vi.spyOn(globalThis, 'fetch').mockResolvedValue(
      new Response(JSON.stringify({ t: ['2026-08-14T00:00:00Z', '2026-08-14T01:00:00Z'], v: [12.3, 13.1] }), { status: 200 }),
    )
    vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} })
    render({ timeLabel: 'Време', fill: true })

    await vi.waitFor(() => expect(uplotCalls).toHaveLength(1))
    expect(uplotCalls[0].opts.axes[0].label).toBeUndefined()
    expect(uplotCalls[0].opts.axes[0].size).toBeLessThan(50)
    expect(uplotCalls[0].opts.series[0].label).toBe('Време')
  })

  it('a chart under the map keeps the time axis title and uPlot s axis size', async () => {
    vi.spyOn(globalThis, 'fetch').mockResolvedValue(
      new Response(JSON.stringify({ t: ['2026-08-14T00:00:00Z', '2026-08-14T01:00:00Z'], v: [12.3, 13.1] }), { status: 200 }),
    )
    vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} })
    render({ timeLabel: 'Време' })

    await vi.waitFor(() => expect(uplotCalls).toHaveLength(1))
    expect(uplotCalls[0].opts.axes[0].label).toBe('Време')
    expect('size' in uplotCalls[0].opts.axes[0]).toBe(false)
  })

  // Two metrics on one plot is the panel's whole reason for this prop. Each
  // line keeps its own colour and its own y scale — with one shared scale,
  // °C is a flat line along the bottom of a µg/m³ range.
  it('draws one line per source, each on the scale it names', async () => {
    vi.spyOn(globalThis, 'fetch').mockImplementation((input) =>
      Promise.resolve(new Response(JSON.stringify(
        String(input).includes('temperature')
          ? { t: ['2026-08-14T00:00:00Z', '2026-08-14T01:00:00Z'], v: [21, 22] }
          : { t: ['2026-08-14T00:00:00Z', '2026-08-14T01:00:00Z'], v: [12.3, 13.1] },
      ), { status: 200 })))
    vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} })
    render({
      url: undefined,
      timeLabel: 'Време',
      sources: [
        { url: '/api/v1/sensor/1/series?metric=P2', label: 'ФПЧ2.5', colour: '#111', scale: 'y' },
        { url: '/api/v1/sensor/2/series?metric=temperature', label: '°C', colour: '#f90', scale: 'y2' },
      ],
    })

    await vi.waitFor(() => expect(uplotCalls).toHaveLength(1))
    const { opts, data } = uplotCalls[0]
    expect(opts.series.map((s) => s.label)).toEqual(['Време', 'ФПЧ2.5', '°C'])
    expect(opts.series[1].scale).toBe('y')
    expect(opts.series[2].scale).toBe('y2')
    expect(opts.series[2].stroke).toBe('#f90')
    // x, then one y column per source — and the values not swapped between them.
    expect(data).toEqual([[1786665600, 1786669200], [12.3, 13.1], [21, 22]])
    // A second axis on the right, so the second unit has its own numbers.
    expect(opts.axes.map((a) => a.side)).toEqual([undefined, 3, 1])
  })

  // uPlot's own default axis colour is black — on the dark theme's #161616
  // surface that is a 1.16:1 contrast, unreadable. Ticks and the time axis
  // stroke take --fg-2; grid lines take the subtler --border-faint, or they
  // read as a loud mesh at --fg-2's full 11:1 strength.
  it('gives every axis an explicit stroke, ticks from --fg-2 and grid from --border-faint', async () => {
    document.documentElement.style.setProperty('--fg-2', '#c6c6c6')
    document.documentElement.style.setProperty('--border-faint', '#393939')
    vi.spyOn(globalThis, 'fetch').mockResolvedValue(
      new Response(JSON.stringify({ t: ['2026-08-14T00:00:00Z', '2026-08-14T01:00:00Z'], v: [12.3, 13.1] }), { status: 200 }),
    )
    vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} })
    render({ timeLabel: 'Време', valueUnit: 'µg/m³', lineColour: '#111111' })

    await vi.waitFor(() => expect(uplotCalls).toHaveLength(1))
    const { opts } = uplotCalls[0]

    expect(opts.axes[0].stroke).toBe('#c6c6c6')
    expect(opts.axes[0].ticks.stroke).toBe('#c6c6c6')
    expect(opts.axes[0].grid.stroke).toBe('#393939')
    expect(opts.axes[1].ticks.stroke).toBe('#c6c6c6')
    expect(opts.axes[1].grid.stroke).toBe('#393939')

    document.documentElement.style.removeProperty('--fg-2')
    document.documentElement.style.removeProperty('--border-faint')
  })

  // The line's own colour (server config, frontend.chart_*_colour — see
  // islands/chart.js and islands/panel.js) is picked once for both themes, so
  // #2563eb reads only 3.6:1 on dark's #161616. legibleStroke lifts it toward
  // white until it clears 4.5:1, keeping the hue.
  it('lifts a y-axis line colour that fails 4.5:1 against dark --bg, and leaves one that already passes', async () => {
    document.documentElement.style.setProperty('--bg', '#161616')
    vi.spyOn(globalThis, 'fetch').mockResolvedValue(
      new Response(JSON.stringify({ t: ['2026-08-14T00:00:00Z', '2026-08-14T01:00:00Z'], v: [12.3, 13.1] }), { status: 200 }),
    )
    vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} })
    render({ valueUnit: 'µg/m³', lineColour: '#2563eb' })

    await vi.waitFor(() => expect(uplotCalls).toHaveLength(1))
    const stroke = uplotCalls[0].opts.axes[1].stroke
    expect(stroke).not.toBe('#2563eb')
    expect(contrastRatio(stroke, '#161616')).toBeGreaterThanOrEqual(4.5)

    document.documentElement.style.removeProperty('--bg')
  })

  // Distinct colours and units, so a swapped mapping cannot pass.
  it('paints each y axis in its own line s colour and labels it with that line s unit', async () => {
    vi.spyOn(globalThis, 'fetch').mockImplementation((input) =>
      Promise.resolve(new Response(JSON.stringify(
        String(input).includes('temperature')
          ? { t: ['2026-08-14T00:00:00Z', '2026-08-14T01:00:00Z'], v: [21, 22] }
          : { t: ['2026-08-14T00:00:00Z', '2026-08-14T01:00:00Z'], v: [12.3, 13.1] },
      ), { status: 200 })))
    vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} })
    render({
      url: undefined,
      timeLabel: 'Време',
      sources: [
        { url: '/api/v1/sensor/1/series?metric=P2', label: 'ФПЧ2.5', colour: '#111', scale: 'y', unit: 'µg/m³' },
        { url: '/api/v1/sensor/2/series?metric=temperature', label: 'Температура', colour: '#f90', scale: 'y2', unit: '°C' },
      ],
    })

    await vi.waitFor(() => expect(uplotCalls).toHaveLength(1))
    const { opts } = uplotCalls[0]
    // The time axis has no line of its own to borrow a colour from, so it
    // falls back to the --fg-2 token (unset here, so the light-theme default).
    // The line colours run through legibleStroke against the light --bg
    // fallback, same as the component, rather than being asserted verbatim.
    expect(opts.axes.map((a) => a.stroke)).toEqual([
      'rgb(82, 82, 82)',
      legibleStroke('#111', WHITE_BG),
      legibleStroke('#f90', WHITE_BG),
    ])
    expect(opts.axes.map((a) => a.label)).toEqual(['Време', 'µg/m³', '°C'])
  })

  // The area page's path: its unit arrives as a prop, not in a sources list.
  it('labels the y axis of a one-line chart from valueUnit', async () => {
    vi.spyOn(globalThis, 'fetch').mockResolvedValue(
      new Response(JSON.stringify({ t: ['2026-08-14T00:00:00Z', '2026-08-14T01:00:00Z'], v: [12.3, 13.1] }), { status: 200 }),
    )
    vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} })
    render({ valueUnit: 'µg/m³', lineColour: '#2563eb' })

    await vi.waitFor(() => expect(uplotCalls).toHaveLength(1))
    expect(uplotCalls[0].opts.axes[1].label).toBe('µg/m³')
    expect(uplotCalls[0].opts.axes[1].stroke).toBe('#2563eb')
  })

  // No unit in the scales table must not print an empty label box.
  it('leaves the axis unlabelled when the metric has no unit', async () => {
    vi.spyOn(globalThis, 'fetch').mockResolvedValue(
      new Response(JSON.stringify({ t: ['2026-08-14T00:00:00Z', '2026-08-14T01:00:00Z'], v: [12.3, 13.1] }), { status: 200 }),
    )
    vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} })
    render({ valueUnit: '' })

    await vi.waitFor(() => expect(uplotCalls).toHaveLength(1))
    expect(uplotCalls[0].opts.axes[1].label).toBeUndefined()
  })

  // A metric whose request fails must not leave a plot that looks complete
  // with one line silently missing.
  it('says the data is unavailable when one of several sources fails', async () => {
    vi.spyOn(globalThis, 'fetch').mockImplementation((input) =>
      String(input).includes('temperature')
        ? Promise.reject(new Error('boom'))
        : Promise.resolve(new Response(JSON.stringify({ t: ['2026-08-14T00:00:00Z'], v: [12.3] }), { status: 200 })))
    vi.spyOn(console, 'error').mockImplementation(() => {})
    const target = render({
      url: undefined,
      sources: [
        { url: '/api/v1/sensor/1/series?metric=P2', label: 'ФПЧ2.5', colour: '#111', scale: 'y' },
        { url: '/api/v1/sensor/2/series?metric=temperature', label: '°C', colour: '#f90', scale: 'y2' },
      ],
    })
    await vi.waitFor(() => expect(target.textContent).toContain(props.unavailable))
  })

  // The hover reading is the tooltip plugin's card; the legend is only a static key.
  it('hands the hover reading to the tooltip plugin and keeps the legend values off', async () => {
    vi.spyOn(globalThis, 'fetch').mockResolvedValue(
      new Response(JSON.stringify({ t: ['2026-08-14T00:00:00Z', '2026-08-14T01:00:00Z'], v: [12.3, 13.1] }), { status: 200 }),
    )
    vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} })
    render({ metricLabel: 'PM2.5' })

    await vi.waitFor(() => expect(uplotCalls).toHaveLength(1))
    const { opts } = uplotCalls[0]
    expect(opts.plugins).toHaveLength(1)
    expect(typeof opts.plugins[0].hooks.setCursor).toBe('function')
    expect(opts.legend.live).toBe(false)
    // One line needs no key to tell it from another.
    expect(opts.legend.show).toBe(false)
  })

  it('keeps a series key when several lines share the plot', async () => {
    vi.spyOn(globalThis, 'fetch').mockImplementation(() => Promise.resolve(
      new Response(JSON.stringify({ t: ['2026-08-14T00:00:00Z', '2026-08-14T01:00:00Z'], v: [12.3, 13.1] }), { status: 200 })))
    vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} })
    render({
      url: undefined,
      sources: [
        { url: '/api/v1/sensor/1/series?metric=P2', label: 'PM2.5', colour: '#111', scale: 'y' },
        { url: '/api/v1/sensor/2/series?metric=temperature', label: 'Temp', colour: '#f90', scale: 'y2' },
      ],
    })
    await vi.waitFor(() => expect(uplotCalls).toHaveLength(1))
    expect(uplotCalls[0].opts.legend).toEqual({ show: true, live: false })
  })

  // Three lines off one banded body must cost ONE request. The band is served
  // from the database (the snapshot's precomputed body has no spread in it), so
  // asking three times is three area queries for one chart.
  it('fetches a url once however many lines read from it', async () => {
    const fetched = []
    vi.spyOn(globalThis, 'fetch').mockImplementation((url) => {
      fetched.push(String(url))
      return Promise.resolve(new Response(JSON.stringify({
        t: ['2026-08-14T00:00:00Z', '2026-08-14T01:00:00Z'], v: [12.3, 13.1], lo: [4, 5], hi: [40, 41],
      }), { status: 200 }))
    })
    vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} })

    const band = '/api/v1/area/sofia/series?metric=P2&period=24h&band=1'
    render({ sources: [
      { url: band, label: 'low', colour: '#111', scale: 'y', unit: 'x', column: 'lo', dash: [2, 4] },
      { url: band, label: 'median', colour: '#111', scale: 'y', unit: 'x' },
      { url: band, label: 'high', colour: '#111', scale: 'y', unit: 'x', column: 'hi' },
    ] })

    await vi.waitFor(() => expect(uplotCalls).toHaveLength(1))
    expect(fetched).toEqual([band])

    // Each line reads its own column: all three reading "v" would draw the
    // median three times and label two of them the extremes.
    const { opts, data } = uplotCalls[0]
    expect([data[1][0], data[2][0], data[3][0]]).toEqual([4, 12.3, 40])
    // The dash is how the reader tells them apart; the median keeps none.
    expect(opts.series[1].dash).toEqual([2, 4])
    expect(opts.series[2].dash).toBeUndefined()
  })

  describe('text alternative', () => {
    const text = {
      summary: '{metric}, {period}: latest {latest}, lowest {min}, highest {max}.',
      none: '{metric}, {period}: no readings.',
      captionHourly: 'Hourly averages for {metric}, {period}',
      captionDaily: 'Daily averages for {metric}, {period}',
    }
    const alt = { metricLabel: 'PM2.5', valueUnit: 'µg/m³', periodLabel: '24 hours', timeLabel: 'Time', text }
    const body = { t: ['2026-08-14T00:00:00Z', '2026-08-14T01:00:00Z'], v: [12.3, 13.1] }

    it('labels the plot as an image with a one-line summary', async () => {
      vi.spyOn(globalThis, 'fetch').mockResolvedValue(new Response(JSON.stringify(body), { status: 200 }))
      vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} })
      const target = render({ url: '/api/v1/area/alt/series', ...alt })
      await vi.waitFor(() => expect(target.querySelector('[role="img"]')).not.toBeNull())
      expect(target.querySelector('[role="img"]').getAttribute('aria-label'))
        .toBe('PM2.5, 24 hours: latest 13.1 µg/m³, lowest 12.3 µg/m³, highest 13.1 µg/m³.')
    })

    it('speaks the unit in the summary when the page publishes spoken units', async () => {
      document.head.innerHTML = '<meta name="spoken-units" content=\'{"µg/m³":"micrograms per cubic metre"}\'>'
      vi.spyOn(globalThis, 'fetch').mockResolvedValue(new Response(JSON.stringify(body), { status: 200 }))
      vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} })
      const target = render({ url: '/api/v1/area/alt-spoken/series', ...alt })
      await vi.waitFor(() => expect(target.querySelector('[role="img"]')).not.toBeNull())
      document.head.innerHTML = ''
      expect(target.querySelector('[role="img"]').getAttribute('aria-label'))
        .toContain('latest 13.1 micrograms per cubic metre')
    })

    it('holds the readings in a visually hidden table beside the image, not inside it', async () => {
      vi.spyOn(globalThis, 'fetch').mockResolvedValue(new Response(JSON.stringify(body), { status: 200 }))
      vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} })
      const target = render({ url: '/api/v1/area/alt2/series', ...alt })
      await vi.waitFor(() => expect(target.querySelector('table')).not.toBeNull())
      const table = target.querySelector('table')
      expect(table.closest('.sr-only')).not.toBeNull()
      // role=img makes its children presentational, so the table must sit outside it.
      expect(table.closest('[role="img"]')).toBeNull()
      expect(table.querySelector('caption').textContent).toBe('Hourly averages for PM2.5, 24 hours')
      expect([...table.querySelectorAll('thead th')].map((h) => [h.textContent, h.getAttribute('scope')]))
        .toEqual([['Time', 'col'], ['PM2.5 (µg/m³)', 'col']])
      const rows = table.querySelectorAll('tbody tr')
      expect(rows).toHaveLength(2)
      expect(rows[0].querySelector('th').getAttribute('scope')).toBe('row')
      expect([...rows[1].querySelectorAll('td')].map((c) => c.textContent)).toEqual(['13.1'])
    })

    it('says there are no readings, with no table, for an empty window', async () => {
      vi.spyOn(globalThis, 'fetch').mockResolvedValue(new Response(JSON.stringify({ t: [], v: [] }), { status: 200 }))
      const target = render({ url: '/api/v1/area/alt3/series', ...alt })
      await vi.waitFor(() => expect(target.querySelector('[role="img"]')).not.toBeNull())
      const label = target.querySelector('[role="img"]').getAttribute('aria-label')
      expect(label).toBe('PM2.5, 24 hours: no readings.')
      expect(label).not.toMatch(/NaN/)
      expect(target.querySelector('table')).toBeNull()
    })

    it('has no image role while loading or when the data is unavailable', async () => {
      vi.spyOn(globalThis, 'fetch').mockRejectedValue(new Error('boom'))
      vi.spyOn(console, 'error').mockImplementation(() => {})
      const target = render({ url: '/api/v1/area/alt4/series', ...alt })
      expect(target.querySelector('[role="img"]')).toBeNull()
      await vi.waitFor(() => expect(target.textContent).toContain(props.unavailable))
      expect(target.querySelector('[role="img"]')).toBeNull()
      expect(target.querySelector('table')).toBeNull()
    })
  })

  describe('CSV button', () => {
    const csv = { text: { csv: 'Download CSV' }, metricLabel: 'PM2.5', valueUnit: 'µg/m³', timeLabel: 'Time' }
    const answer = (v) => vi.spyOn(globalThis, 'fetch').mockResolvedValue(new Response(JSON.stringify(
      { t: ['2026-08-14T00:00:00Z', '2026-08-14T01:00:00Z'].slice(0, v.length), v }), { status: 200 }))

    it('saves the plotted readings under a name for the area', async () => {
      answer([12.3, 13.1])
      vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} })
      let blob
      URL.createObjectURL = vi.fn((b) => { blob = b; return 'blob:x' })
      URL.revokeObjectURL = vi.fn()
      const saved = []
      vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function () { saved.push([this.href, this.download]) })
      const target = render({ url: '/api/v1/area/csv/series', ...csv })
      await vi.waitFor(() => expect(target.querySelector('.chart-csv')).not.toBeNull())
      target.querySelector('.chart-csv').click()
      expect(saved).toEqual([['blob:x', 'kanarche-area-csv-2026-08-14.csv']])
      expect(blob.type).toBe('text/csv;charset=utf-8')
      expect(await blob.text()).toContain('2026-08-14T01:00:00Z,13.1')
    })

    it('has no button in the map dock, where the menu holds it', async () => {
      answer([12.3, 13.1])
      vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} })
      const target = render({ url: '/api/v1/area/dockcsv/series', ...csv, fill: true })
      await vi.waitFor(() => expect(uplotCalls.length).toBe(1))
      expect(target.querySelector('.chart-csv')).toBeNull()
    })

    it('has no button when the window is empty', async () => {
      answer([])
      const target = render({ url: '/api/v1/area/nocsv/series', ...csv })
      await vi.waitFor(() => expect(target.textContent).toContain(props.empty))
      expect(target.querySelector('.chart-csv')).toBeNull()
    })
  })

  describe('refresh stamp', () => {
    const body = (v) => new Response(JSON.stringify({ t: ['2026-08-14T00:00:00Z', '2026-08-14T01:00:00Z'], v }), { status: 200 })

    // Descriptors, not a spread: a spread would read the getter once and freeze it.
    function renderStamped(stamp) {
      vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} })
      const target = document.createElement('div')
      document.body.appendChild(target)
      component = mount(Chart, { target, props: Object.defineProperties({ ...props }, { stamp: { get: () => stamp.get('at') } }) })
      return target
    }

    it('swaps new data into the plot already on screen, without a rebuild', async () => {
      const fetches = vi.spyOn(globalThis, 'fetch')
        .mockImplementationOnce(async () => body([1, 2]))
        .mockImplementationOnce(async () => body([5, 6]))
      const stamp = new SvelteMap([['at', 1]])
      renderStamped(stamp)
      await vi.waitFor(() => expect(uplotCalls).toHaveLength(1))

      clearCache()
      stamp.set('at', 2)
      await vi.waitFor(() => expect(uplotCalls[0].instance.setData).toHaveBeenCalledTimes(1))
      expect(fetches).toHaveBeenCalledTimes(2)
      expect(uplotCalls).toHaveLength(1)
      expect(uplotCalls[0].instance.setData.mock.calls[0][0][1]).toEqual([5, 6])
    })

    it('keeps a zoomed x range and lets an unzoomed one follow the data', async () => {
      vi.spyOn(globalThis, 'fetch').mockImplementation(async () => body([5, 6]))
      const stamp = new SvelteMap([['at', 1]])
      renderStamped(stamp)
      await vi.waitFor(() => expect(uplotCalls).toHaveLength(1))
      const plot = uplotCalls[0].instance

      clearCache()
      stamp.set('at', 2)
      await vi.waitFor(() => expect(plot.setData).toHaveBeenCalledTimes(1))
      expect(plot.setData.mock.calls[0][1]).toBe(true)

      plot.scales.x.min += 1
      clearCache()
      stamp.set('at', 3)
      await vi.waitFor(() => expect(plot.setData).toHaveBeenCalledTimes(2))
      expect(plot.setData.mock.calls[1][1]).toBe(false)
    })

    it('loads again from nothing when the first answer was empty', async () => {
      const fetches = vi.spyOn(globalThis, 'fetch')
        .mockImplementationOnce(async () => new Response(JSON.stringify({ t: [], v: [] }), { status: 200 }))
        .mockImplementationOnce(async () => body([5, 6]))
      const stamp = new SvelteMap([['at', 1]])
      renderStamped(stamp)
      await vi.waitFor(() => expect(fetches).toHaveBeenCalledTimes(1))

      clearCache()
      stamp.set('at', 2)
      await vi.waitFor(() => expect(uplotCalls).toHaveLength(1))
    })
  })
})

// The chart of compared sensors: the page names the lines, and one sensor may be gone.
describe('Chart.svelte with lines the page names itself', () => {
  const line = (n, extra) => ({ url: `/s/${n}`, label: `Sensor ${n}`, colour: n === 1 ? 'rgb(37, 99, 235)' : 'rgb(217, 119, 6)', scale: 'y', unit: 'µg/m³', ...extra })
  const T = ['2026-08-14T00:00:00Z', '2026-08-14T01:00:00Z', '2026-08-14T02:00:00Z']
  const serve = (answers) => vi.spyOn(globalThis, 'fetch').mockImplementation((url) => Promise.resolve(answers[String(url)]()))
  const ok = (v) => () => new Response(JSON.stringify({ t: T, v }), { status: 200 })
  const status = (code) => () => new Response('', { status: code })

  it('draws the other lines when a tolerant one is gone', async () => {
    serve({ '/s/1': ok([1, 2, 3]), '/s/2': status(404) })
    const target = render({ sources: [line(1, { tolerant: true }), line(2, { tolerant: true })] })
    await vi.waitFor(() => expect(uplotCalls).toHaveLength(1))
    const [, first, second] = uplotCalls[0].data
    expect(first).toEqual([1, 2, 3])
    expect(second.every((v) => v == null)).toBe(true)
    expect(target.textContent).not.toContain(props.unavailable)
  })

  it.each([
    ['a missing line that is not tolerant', 404, false],
    ['a failure that is not a missing line', 400, true],
  ])('says the data is unavailable for %s', async (_, code, tolerant) => {
    serve({ '/s/1': ok([1, 2, 3]), '/s/2': status(code) })
    vi.spyOn(console, 'error').mockImplementation(() => {})
    const target = render({ sources: [line(1), line(2, { tolerant })] })
    await vi.waitFor(() => expect(target.textContent).toContain(props.unavailable))
    expect(uplotCalls).toHaveLength(0)
  })

  it('has no key and a neutral value axis when the page names the lines', async () => {
    serve({ '/s/1': ok([1, 2, 3]), '/s/2': ok([4, 5, 6]) })
    const sources = [line(1), line(2)]
    render({ sources, legend: false })
    await vi.waitFor(() => expect(uplotCalls).toHaveLength(1))
    const { opts } = uplotCalls[0]
    expect(opts.legend.show).toBe(false)
    expect(opts.axes[1].stroke).toBe(opts.axes[0].stroke)

    unmount(component)
    render({ sources })
    await vi.waitFor(() => expect(uplotCalls).toHaveLength(2))
    expect(uplotCalls[1].opts.legend.show).toBe(true)
    expect(uplotCalls[1].opts.axes[1].stroke).not.toBe(uplotCalls[1].opts.axes[0].stroke)
  })

  it('reports per line whether it has readings', async () => {
    serve({ '/s/1': ok([1, 2, 3]), '/s/2': ok([null, null, null]), '/s/3': status(404) })
    let filled = 'unset'
    render({
      sources: [line(1), line(2), line(3, { tolerant: true })],
      get filled() { return filled }, set filled(v) { filled = v },
    })
    await vi.waitFor(() => expect(filled).toEqual([true, false, false]))
  })
})
