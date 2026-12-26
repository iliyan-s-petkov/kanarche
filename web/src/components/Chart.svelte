<script>
  import { untrack } from 'svelte'
  import uPlot from 'uplot'
  import 'uplot/dist/uPlot.min.css'
  import { mergeSeries } from '../lib/series.js'
  import { tickSpace, tickValues } from '../lib/timeaxis.js'
  import { getJSON } from '../lib/api.js'
  import { legibleStroke } from '../lib/axiscolour.js'
  import { chartTooltip } from '../lib/charttooltip.js'
  import { chartText } from '../lib/charttext.js'
  import { spokenUnit } from '../lib/spokenunit.js'
  import { chartCSV, csvName } from '../lib/chartcsv.js'

  // Two ways in, one way through. `url`/`lineColour`/`valueLabel` describe a
  // single line — the area chart, which has only ever had one — and `sources`
  // describes a list of them, which is what the sensor panel needs to draw
  // temperature against PM2.5. Everything below the normalisation works on the
  // list, so there is no second code path to keep in step.
  //
  // A source is { url, label, colour, scale, unit, column, dash }. scale names
  // the y axis the line is measured against: two metrics in the same unit share
  // one, and µg/m³ against °C must not, or one of them is flattened into the
  // other's range. unit is what that axis's numbers are counted in — without it
  // a plot of two metrics shows two columns of bare numbers and leaves the
  // reader to guess which quantity each one belongs to.
  //
  // column names which array of its url's payload the line reads, defaulting to
  // "v". It is what lets one banded response draw three lines, and dash is how
  // those three are told apart: the sensor is solid, its surroundings dashed.
  //
  // periodLabel and text ({ summary, none, caption } templates) feed the text alternative: the canvas gets
  // role=img with a one-line summary, and the readings sit in a hidden table beside it.
  //
  // metricLabel names the single line in the hover card; valueLabel is the unit there, so it is the fallback.
  //
  // fill sizes the plot to whatever height its container gives the frame, with no drag handle:
  // the sensor panel over the map hands the chart the room left after its header and gauges.
  //
  // legend false: the page names the lines elsewhere, so there is no key over the plot, and the axis
  // stays neutral, because one line's colour on it would claim the numbers for that line.
  // A source marked tolerant has an empty line, not a failed plot, when its url answers 404.
  // filled is per line: whether it has any reading; null until the data is in.
  //
  // resizable gives the plot a drag handle: analysing a day of four metrics
  // wants more than the 240px a summary chart needs.
  let {
    url, lineColour, valueLabel, valueUnit = '', metricLabel = '', sources = null,
    title, timeLabel, empty, unavailable, resizable = false, fill = false,
    periodLabel = '', text = {}, stamp = 0, csv = $bindable(null), legend = true, filled = $bindable(null),
  } = $props()

  const defs = $derived(sources ?? [{ url, label: valueLabel, name: metricLabel || valueLabel, colour: lineColour, scale: 'y', unit: valueUnit }])

  // Three states, one variable: the reader must always be told which one they
  // are in. 'loading' renders nothing rather than a spinner — the panel around
  // this component is already on screen with the current values.
  let status = $state('loading')
  const load = (lines) => Promise.all(lines.map((s) => getJSON(s.url).catch((err) => {
    if (s.tolerant && err.status === 404) return null
    throw err
  }))).then((bodies) => mergeSeries(bodies, lines.map((s) => s.column ?? 'v')))

  // The data behind the text alternative; null until a fetch has answered.
  let readings = $state(null)
  const alt = $derived(readings && text.summary
    ? chartText({
      lines: defs.map((s) => ({ name: s.name ?? s.label, unit: s.unit })),
      data: readings,
      periodLabel,
      lang: document.documentElement.lang || undefined,
      text,
      timeLabel,
      speak: (unit) => spokenUnit(unit),
    })
    : null)
  let host
  let frame

  function downloadCSV() {
    const href = URL.createObjectURL(new Blob([chartCSV(defs, readings, timeLabel)], { type: 'text/csv;charset=utf-8' }))
    const a = Object.assign(document.createElement('a'), { href, download: csvName(defs[0].url, readings) })
    a.click()
    // Later, not now: some browsers read the blob only after the click has returned.
    setTimeout(() => URL.revokeObjectURL(href), 60_000)
  }

  $effect(() => {
    filled = readings && readings.slice(1).map((ys) => ys.some((y) => y != null))
  })

  // The map dock has no height for a button under the plot, so its owner binds the download into a menu.
  $effect(() => {
    csv = status === 'ok' && text.csv ? downloadCSV : null
    return () => { csv = null }
  })

  // The plot's own height. A resized frame carries an inline height the reader
  // dragged, and the series key (several lines only) sits inside it, so its strip
  // comes off the plot rather than overflowing the box.
  const BASE_HEIGHT = 240
  const LEGEND_STRIP = 34
  // Measured once the legend exists, because 34 was only its height in one
  // font at one language: wherever it ran taller the plot overflowed the
  // clipped frame and the x-axis title was cut off against the strip below.
  function legendStrip() {
    const key = host?.querySelector('.u-legend')
    return key ? key.offsetHeight || LEGEND_STRIP : 0
  }
  function plotSize() {
    const measured = (resizable || fill) && frame?.clientHeight
    // A fill chart's key floats over the plot (style below), so it takes no strip.
    const dragged = measured ? frame.clientHeight - (fill ? 0 : legendStrip()) : BASE_HEIGHT
    return { width: host.clientWidth || 600, height: Math.max(fill ? 80 : 160, dragged) }
  }

  // Token reads, not hex literals (literals.test.js bans those in web/src).
  // Fallbacks are the kit's light-theme values as rgb(), for when the
  // stylesheet hasn't loaded yet.
  const FALLBACK_AXIS_COLOUR = 'rgb(82, 82, 82)' // --fg-2 light
  const FALLBACK_GRID_COLOUR = 'rgb(224, 224, 224)' // --border-soft light
  const FALLBACK_BG = 'rgb(255, 255, 255)' // --bg light
  function token(name, fallback) {
    if (typeof document === 'undefined') return fallback
    return getComputedStyle(document.documentElement).getPropertyValue(name).trim() || fallback
  }
  const axisColour = () => token('--fg-2', FALLBACK_AXIS_COLOUR)
  const gridColour = () => token('--border-faint', FALLBACK_GRID_COLOUR)
  const bgColour = () => token('--bg', FALLBACK_BG)

  // uPlot paints the canvas once and never re-reads CSS, so a theme toggle
  // needs this to repaint the axes. Strokes must be functions: uPlot calls them.
  function axisInk(line, bg, neutral) {
    return line?.colour && legend ? legibleStroke(line.colour, bg) : neutral
  }
  function restyleAxes(u, scales, lines) {
    const tick = axisColour()
    const grid = gridColour()
    const bg = bgColour()
    const paint = (c) => () => c
    u.axes[0].stroke = paint(tick)
    u.axes[0].ticks.stroke = paint(tick)
    u.axes[0].grid.stroke = paint(grid)
    scales.forEach((scale, i) => {
      const line = lines.find((s) => (s.scale ?? 'y') === scale)
      const axis = u.axes[i + 1]
      axis.stroke = paint(axisInk(line, bg, tick))
      axis.ticks.stroke = paint(tick)
      axis.grid.stroke = paint(grid)
    })
    u.redraw()
  }

  // The plot on screen, for the in-place update below; null when there is none.
  let live = null
  let seenStamp = untrack(() => stamp)
  let pass = 0
  // Bumped when a refresh finds no plot to update in place (empty, failed), to run the full load.
  let reload = $state(0)

  // A refresh moves only the stamp: fetch again and swap the data into the same plot,
  // so nothing blanks. A zoomed x range is kept; an unzoomed one follows the new data.
  $effect(() => {
    const next = stamp
    untrack(() => {
      if (next === seenStamp) return
      seenStamp = next
      const current = live
      if (!current) {
        reload += 1
        return
      }
      if (current.lines !== defs) return
      const mine = ++pass
      load(current.lines).then((data) => {
        if (mine !== pass || live !== current) return
        if (data[0].length < 2) return
        const x = current.chart.scales.x
        const first = current.data[0][0]
        const last = current.data[0][current.data[0].length - 1]
        const zoomed = x.min > first || x.max < last
        current.chart.setData(data, !zoomed)
        current.data = data
        readings = data
      }, (err) => console.error('chart refresh:', err))
    })
  })

  $effect(() => {
    let chart
    let observer
    let themeObserver
    let media
    let onMediaChange
    let cancelled = false
    live = null
    void reload

    // Back to 'loading' before the new url is fetched. The url changes when the
    // reader picks another period, and without this the previous window's "no
    // readings" message would stay on screen over the new window's request —
    // claiming an answer about a period nobody has asked the server about yet.
    status = 'loading'
    readings = null

    // Read here, outside the async body, so the effect depends on them: a
    // read after the first await happens outside the tracking context and the
    // chart would never redraw when the reader picks another metric.
    const lines = defs

    // One getJSON per line, not per distinct url: three lines off one banded
    // response name the same url and differ only in which column they read, and
    // getJSON already collapses concurrent callers of a url onto one request
    // (see inFlight in lib/api.js). Deduping again here would be a second copy
    // of that rule, provable only by deleting the first.
    ;(async () => {
      let data
      try {
        data = await load(lines)
      } catch (err) {
        // One failure fails the plot. A chart drawn from the metrics that did
        // answer, with no word about the one that did not, is a chart the
        // reader would take as complete.
        if (!cancelled) status = 'unavailable'
        console.error('chart data:', err)
        return
      }
      if (cancelled) return

      // Two points, not one: uPlot draws a single reading as a full plot with
      // axes and a legend, which reads as a trend the reader can follow. One
      // point is a number, and the empty state says so honestly.
      if (data[0].length < 2) {
        // Empty means no readings, even if one point arrived.
        readings = [[], ...lines.map(() => [])]
        status = 'empty'
        return
      }
      readings = data
      status = 'ok'

      // One axis per distinct scale, in the order the lines name them: the
      // first on the left as usual, a second on the right, so two units can
      // share the plot without either being squashed into the other's range.
      const scales = [...new Set(lines.map((s) => s.scale ?? 'y'))]
      const axisStroke = axisColour()
      const grid = gridColour()
      const bg = bgColour()

      const size = plotSize()
      chart = new uPlot({
        title,
        width: size.width,
        height: size.height,
        // Epoch SECONDS — see lib/series.js. uPlot's x scale is time by
        // default, so milliseconds would plot every point in 1970 silently.
        //
        // The x series carries a label because uPlot supplies its own English
        // "Time" when it has none, and an English word must not reach a Bulgarian page.
        series: [
          { label: timeLabel },
          // spanGaps false, the default, spelled out: mergeSeries writes null
          // where a device reported nothing, and joining across that null
          // would draw a straight line through hours nobody measured.
          ...lines.map((s) => ({
            label: s.label,
            stroke: s.colour,
            width: 2,
            scale: s.scale ?? 'y',
            spanGaps: false,
            ...(s.dash ? { dash: s.dash } : {}),
          })),
        ],
        axes: [
          // Labels from the data's span, not uPlot's tick spacing — timeaxis.js.
          // Explicit colours: uPlot's default axis stroke is black, unreadable
          // on dark surfaces.
          {
            values: tickValues(data[0], document.documentElement.lang || undefined),
            space: tickSpace(data[0], document.documentElement.lang || undefined),
            // A fill chart (the map's panel) gives the axis title's row to the plot.
            label: fill ? undefined : timeLabel || undefined,
            ...(fill ? { size: 32 } : {}),
            stroke: axisStroke,
            ticks: { stroke: axisStroke },
            grid: { stroke: grid },
          },
          ...scales.map((scale, i) => {
            // Colour and unit of the line measured against it — two unlabelled
            // columns of numbers cannot be attributed to either line.
            const line = lines.find((s) => (s.scale ?? 'y') === scale)
            return {
              scale,
              side: i === 0 ? 3 : 1,
              // Keeps the metric's colour identity, lifted just enough to
              // clear 4.5:1 on the current --bg (legibleStroke).
              stroke: axisInk(line, bg, axisStroke),
              label: line?.unit || undefined,
              ticks: { stroke: axisStroke },
              // One grid only: two is a lattice nobody can read a value off.
              grid: { show: i === 0, stroke: grid },
            }
          }),
        ],
        scales: { x: { time: true } },
        // The hover reading is the tooltip card; the legend is only a series key, and only
        // when there is more than one line to tell apart.
        legend: { show: legend && lines.length > 1, live: false },
        plugins: [chartTooltip({
          lang: document.documentElement.lang || undefined,
          lines: lines.map((s) => ({ name: s.name ?? s.label, colour: s.colour, unit: s.unit })),
        })],
      }, data, host)
      // E2E-only handle for the x labels' positions, which uPlot draws on canvas; stripped from a plain build.
      if (import.meta.env.VITE_E2E_MAP_HANDLE) chart.root.__uplot = chart
      live = { chart, lines, data, scales }

      // The first size was computed before uPlot had drawn its legend, so the
      // strip could only be assumed. Re-fit once against the real one; the
      // frame's height is fixed, so this cannot feed the observer below.
      if (resizable || fill) {
        const fitted = plotSize()
        if (fitted.width > 0 && fitted.height !== chart.height) chart.setSize(fitted)
      }

      // The container is fluid; a chart left at its first-paint width is
      // visibly wrong after a phone rotates. setSize does not re-fetch.
      observer = new ResizeObserver(() => {
        const next = plotSize()
        if (next.width > 0) chart.setSize(next)
      })
      observer.observe(resizable || fill ? frame : host)

      // theme.js toggles data-theme with no reload; "auto" follows the OS
      // scheme instead. Either needs a repaint or the chart keeps the old
      // theme's axis colours until the reader reloads.
      if (typeof MutationObserver !== 'undefined') {
        themeObserver = new MutationObserver(() => restyleAxes(chart, scales, lines))
        themeObserver.observe(document.documentElement, { attributes: true, attributeFilter: ['data-theme'] })
      }
      if (typeof matchMedia === 'function') {
        media = matchMedia('(prefers-color-scheme: dark)')
        onMediaChange = () => restyleAxes(chart, scales, lines)
        media.addEventListener?.('change', onMediaChange)
      }
    })()

    return () => {
      cancelled = true
      live = null
      observer?.disconnect()
      themeObserver?.disconnect()
      media?.removeEventListener?.('change', onMediaChange)
      chart?.destroy?.()
    }
  })
</script>

<div bind:this={frame} class="chart-frame" class:chart-frame--resizable={resizable} class:chart-frame--fill={fill}>
  <div bind:this={host} class="chart-host" role={alt ? 'img' : undefined} aria-label={alt?.summary}></div>
  <!-- Beside the image, not in it: role=img hides its children from assistive tech. -->
  {#if alt && alt.rows.length}
    <!-- A div takes the 1px box; a bare table would size itself to its content. -->
    <div class="sr-only">
      <table>
        <caption>{alt.caption}</caption>
        <thead><tr>{#each alt.head as h, i (i)}<th scope="col">{h}</th>{/each}</tr></thead>
        <tbody>
          {#each alt.rows as row, r (r)}
            <tr><th scope="row">{row[0]}</th>{#each row.slice(1) as cell, i (i)}<td>{cell}</td>{/each}</tr>
          {/each}
        </tbody>
      </table>
    </div>
  {/if}
  {#if status === 'unavailable'}<p class="chart-message">{unavailable}</p>{/if}
  {#if status === 'empty'}<p class="chart-message">{empty}</p>{/if}
</div>
{#if csv && !fill}
  <button type="button" class="btn btn--secondary chart-csv" onclick={csv}>{text.csv}</button>
{/if}

<style>
  /* The legend is built by uPlot at runtime, so its selectors are :global. It is a static key: swatch and name, no values. */
  /* The map's panel has no height for a key strip; the key floats over the plot's top corner. */
  :global(.chart-frame--fill .chart-host) { position: relative; }
  :global(.chart-frame--fill .u-legend) { position: absolute; inset-block-start: 0; inset-inline-end: 0; margin: 0; background: var(--bg); border-radius: var(--radius); }
</style>
