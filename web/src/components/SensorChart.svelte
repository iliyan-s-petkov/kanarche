<script>
  import { tick, untrack } from 'svelte'
  import Chart from './Chart.svelte'
  import CompareChips from './CompareChips.svelte'
  import ComparePicker from './ComparePicker.svelte'
  import MetricPicker from './MetricPicker.svelte'
  import NearbyPicker from './NearbyPicker.svelte'
  import PeriodPicker from './PeriodPicker.svelte'
  import ResetButton from './ResetButton.svelte'
  import PanelMoreMenu from './PanelMoreMenu.svelte'
  import { createPanelLink } from '../lib/panellink.svelte.js'
  import { inMenuOrder } from '../lib/metricgroups.js'
  import { unitFor } from '../lib/metrics.js'
  import { getJSON } from '../lib/api.js'
  import { dayMean, hasWhoDay } from '../lib/whobadge.js'
  import { findSensor, getScales, getSensorArea, getSensors } from '../lib/sensors.svelte.js'
  import { compareName, compareSources } from '../lib/comparelines.js'
  import { nearestStations } from '../lib/nearest.js'
  import { focusFirst } from '../lib/menu.js'
  import { pageSurface } from '../lib/surface.svelte.js'
  import { nearbyOptions, nearbySources } from '../lib/nearby.js'
  import { CUSTOM, periodQuery } from '../lib/period.js'

  // The panel's chart and its controls: which metrics (several at once), which
  // window, and a reset back to the view the panel opened on.
  //
  // options are the metrics THIS STATION measures (the panel's own rows), not
  // the whole set the map switches between: offering pressure for an address with
  // no barometer is a control that can only ever draw an empty frame.
  //
  // periods/periodLabels come from the server's own vocabulary — the API rejects
  // anything outside it, so a period written here would be a control that
  // returns 400.
  let {
    stationId, sources, options,
    periods, periodLabels, initialPeriod, initialMetric,
    metricLegend, periodLegend, customLabel, fromLabel, toLabel, nowLabel,
    resetLabel, rangeInvalid,
    nearbyLegend = '', nearbyOff = '', nearbySingleOnly = '', nearbyLabels = {},
    colours = [],
    timeLabel, empty, unavailable, text = {},
    periodShortLabels = [], moreLabel = '', aboutLabel = '', shareLabel = '', embedLabel = '',
    shareDone = '', embedDone = '', copyFailed = '',
    // The page's comparison (lib/compare.svelte.js), null where there is none (the embed).
    compare = null, compareLabels = {}, compareColours = [],
    link = createPanelLink(),
    stamp = 0,
    // 'panel': the chart under the map. 'dock': its copy in the map dock (lib/sidedock.svelte.js), which reads
    // and writes the same link, so both draw one view; getJSON answers the second from its cache.
    place = 'panel',
  } = $props()

  // Seeded from the server's defaults, owned here afterwards. The default
  // metric is the map's, and a station that does not measure it falls back to the
  // first it does in menu order: PM2.5, then PM10, then the gases.
  const seedMetric = untrack(() =>
    (options.some((o) => o.metric === initialMetric) ? initialMetric : inMenuOrder(options)[0]?.metric) ?? null)

  // The metric selection lives in `link` so the panel's gauges can drive it.
  untrack(() => { if (link.metrics.length === 0 && seedMetric) link.metrics = [seedMetric] })
  const metrics = $derived(link.metrics)
  // The window, range, nearby lines and reset live in `link` too, so the dock's copy shares them.
  untrack(() => { if (link.period === null) link.period = initialPeriod })
  const period = $derived(link.period)
  const from = $derived(link.from)
  const to = $derived(link.to)
  const resetToken = $derived(link.resetToken)
  // Which of the area's three lines the reader asked for. Empty is the default
  // and means "just this sensor" — the chart the panel has always drawn.
  const nearby = $derived(link.nearby)

  const labelOf = (m) => options.find((o) => o.metric === m)?.label ?? m
  const unitOf = (m) => unitFor(getScales(), m)

  const query = $derived(periodQuery(period, from, to))
  const periodLabel = $derived(
    period === CUSTOM ? customLabel : (periodLabels[periods.indexOf(period)] ?? period))

  // Keyed by DEVICE, not by station: the series endpoint is per device, and the
  // temperature at this address was recorded by the box beside the particulate
  // one. sources carries that mapping (lib/sensors.svelte.js).
  const urlFor = (m) =>
    `/api/v1/sensor/${encodeURIComponent(sources?.[m] ?? stationId)}/series` +
    `?metric=${encodeURIComponent(m)}&${query}`

  // The WHO badge's 24h mean. Same url as the chart's own 24h line, so getJSON answers both with one request.
  $effect(() => {
    const m = metrics[0]
    if (period !== '24h' || !hasWhoDay(m)) return
    void stamp
    getJSON(urlFor(m)).then((body) => link.setDayMean(m, dayMean(body)), () => {})
  })

  // One y scale PER UNIT. Micrograms against degrees on one axis flattens
  // whichever has the smaller range into a straight line at the bottom of the
  // plot; two metrics counted in the same unit belong on one axis and would
  // otherwise be drawn against two different ranges of the same quantity.
  function scaleNames(list) {
    const byUnit = new Map()
    return list.map((m) => {
      const unit = unitOf(m)
      if (!byUnit.has(unit)) byUnit.set(unit, byUnit.size === 0 ? 'y' : `y${byUnit.size + 1}`)
      return byUnit.get(unit)
    })
  }

  // The area this sensor stands in, from the body the map already loaded. Absent
  // when the reader zoomed past the tier that carries it, and the control then
  // has no area to ask about.
  const areaSlug = $derived(getSensorArea())
  const bandable = $derived(metrics.length === 1 && !!areaSlug)

  const comparing = $derived(compare?.active ?? false)
  // A string, so a refresh that only moves the current values does not rebuild the plot.
  const compared = $derived(comparing
    ? JSON.stringify(compare.stations.map(({ key, id, name, slot, sources: from }) => (
      // The open sensor's devices are this card's own.
      { key, id, name, slot, sources: { [metrics[0]]: slot === 0 ? sources?.[metrics[0]] ?? stationId : from[metrics[0]] } })))
    : '')
  const surface = $derived(comparing ? pageSurface() : '')

  // One metric at a time while sensors are compared, however the comparison began.
  $effect(() => {
    if (comparing && metrics.length > 1) link.metrics = [metrics[0]]
  })

  // Per line of the plot, whether it has readings; the chips read it from the link by sensor.
  let filled = $state(null)
  $effect(() => {
    link.filled = comparing && filled
      ? Object.fromEntries(chartSources.map((s, i) => [s.key, filled[i]]))
      : {}
  })

  let root = $state()
  async function startCompare() {
    compare.start()
    await tick()
    focusFirst(root, '.compare-add')
  }
  async function addSensor(id) {
    compare.add(id)
    await tick()
    // The fourth sensor takes the list away.
    if (compare.full) focusFirst(root.closest('.map-dock') ?? root, '.compare-chip:last-child .compare-chip__remove')
  }
  function nearestRows() {
    const open = findSensor(stationId)
    if (!open) return []
    const km = (value) => value.toLocaleString(document.documentElement.lang === 'bg' ? 'bg-BG' : 'en-GB',
      { minimumFractionDigits: 1, maximumFractionDigits: 1 })
    return nearestStations(getSensors(), {
      metric: metrics[0], from: [open.lon, open.lat], except: compare.stations.map((s) => s.id),
    }).map((s) => ({
      id: s.id,
      label: `${compareName(s, compareLabels.sensor)} · ${compareLabels.km.replace('{n}', km(s.km))}`,
    }))
  }

  const chartSources = $derived.by(() => {
    if (!query) return []
    if (comparing) {
      return compareSources(JSON.parse(compared), {
        metric: metrics[0], query, unit: unitOf(metrics[0]), sensorWord: compareLabels.sensor, colours: compareColours, surface,
      })
    }
    const scales = scaleNames(metrics)
    const own = metrics.map((m, i) => ({
      url: urlFor(m),
      label: labelOf(m),
      colour: colours[i % colours.length],
      scale: scales[i],
      unit: unitOf(m),
    }))
    if (!bandable) return own

    // colours[1] is the compare colour, free here: the overlay only appears
    // while ONE metric is drawn, so nothing else is using it.
    return [...own, ...nearbySources({
      slug: areaSlug,
      metric: metrics[0],
      query,
      keys: nearby,
      colour: colours[1 % colours.length],
      scale: scales[0],
      unit: unitOf(metrics[0]),
      labels: nearbyLabels,
    })]
  })

  function reset() {
    link.metrics = seedMetric ? [seedMetric] : []
    // The nearby lines are not on the plot now. They come back as they were.
    if (!comparing) link.nearby = []
    link.period = initialPeriod
    link.from = ''
    link.to = ''
    link.resetToken += 1
  }

  // Phone controls: the segmented period and the "more" menu. Desktop keeps the
  // pickers above; CSS shows one set or the other.
  const shortLabel = (p, i) => periodShortLabels[i] || periodLabels[i] || p
  const nearbyChoices = $derived(nearbyOptions(nearbyLabels))
  const nearbyDetail = $derived(
    nearbyChoices.filter((o) => nearby.includes(o.key)).map((o) => o.label).join(', ') || nearbyOff)

  const status = $derived(link.status)
  const say = (text) => link.say(text)

  async function copy(text, done) {
    try {
      await navigator.clipboard.writeText(text)
      say(done)
    } catch {
      say(copyFailed)
    }
  }

  // The native share sheet where the browser has one; otherwise the link is copied.
  async function share() {
    const url = window.location.href
    if (!navigator.share) return copy(url, shareDone)
    try {
      await navigator.share({ url })
    } catch (e) {
      if (e?.name !== 'AbortError') say(copyFailed)
    }
  }

  function embed() {
    const prefix = document.querySelector('[data-lang-prefix]')?.dataset.langPrefix ?? ''
    const src = `${window.location.origin}${prefix}/embed?metric=${encodeURIComponent(metrics[0] ?? '')}`
    // The masthead carries the brand in the page language (seo.title_brand).
    const brand = document.querySelector('.masthead__brand')?.getAttribute('aria-label') || 'Kanarche'
    copy(`<iframe src="${src}" width="100%" height="520" style="border:0" loading="lazy" title="${brand}"></iframe>`, embedDone)
  }

  const menuItems = $derived([
    ...(comparing ? [] : [{
      key: 'nearby', label: nearbyLegend, detail: nearbyDetail, sub: true,
      disabled: !bandable, hint: areaSlug ? nearbySingleOnly : '',
    }]),
    ...(compare && !comparing ? [{ key: 'compare', label: compareLabels.start, run: startCompare }] : []),
    { key: 'custom', label: `${customLabel}…`, run: () => { link.period = CUSTOM } },
    { key: 'reset', label: resetLabel, run: reset },
    { key: 'about', label: aboutLabel, separator: true, run: () => { link.aboutOpen = true } },
    { key: 'share', label: shareLabel, run: share },
    { key: 'embed', label: embedLabel, run: embed },
  ])
  // The panel over the map has its own pickers; its menu keeps only what they lack.
  let csv = $state(null)
  const dockItems = $derived([
    ...(csv ? [{ key: 'csv', label: text.csv, run: csv }] : []),
    ...menuItems.filter((i) => i.key === 'share' || i.key === 'embed'),
  ])
</script>

<!-- The desktop chart controls, drawn under the map and again in the dock over it; the prefix keeps their ids apart. -->
{#snippet addPicker(prefix)}
  {#if !compare.full}
    <ComparePicker
      rows={nearestRows}
      onpick={addSensor}
      label={compareLabels.add}
      legend={compareLabels.nearest}
      hint={compareLabels.hint}
      id="{prefix}-compare"
    />
  {/if}
{/snippet}
{#snippet controls(prefix)}
  <MetricPicker
    {options}
    selected={metrics}
    onchange={(next) => { link.metrics = next }}
    legend={metricLegend}
    single={comparing}
    name="{prefix}-metric"
    id="{prefix}-metric-menu"
  />
  {#if comparing}
    {@render addPicker(prefix)}
  {:else if areaSlug}
    <NearbyPicker
      options={nearbyOptions(nearbyLabels)}
      selected={nearby}
      onchange={(next) => { link.nearby = next }}
      legend={nearbyLegend}
      offLabel={nearbyOff}
      disabled={!bandable}
      disabledHint={nearbySingleOnly}
      name="{prefix}-nearby"
      id="{prefix}-nearby-menu"
    />
  {/if}
  {#if compare && !comparing}
    <button type="button" class="btn btn--secondary compare-start" onclick={startCompare}>{compareLabels.start}</button>
  {/if}
  <PeriodPicker
    {periods}
    {periodLabels}
    {period}
    {from}
    {to}
    legend={periodLegend}
    {customLabel}
    {fromLabel}
    {toLabel}
    {nowLabel}
    id="{prefix}-period"
    onchange={(next) => { link.period = next.period; link.from = next.from; link.to = next.to }}
  />
  <!-- In the slot the old "Compare with" select had: the control that undoes
       everything the other two (and the drag handle) did. -->
  <ResetButton label={resetLabel} onreset={reset} />
{/snippet}

<!-- The dock's copy (lib/sidedock.svelte.js mounts it through components/MapDockCard.svelte). -->
{#if place === 'dock'}
  <div class="panel-chart__dock" bind:this={root} data-metric={metrics.join(',')} data-period={period}>
    <div class="panel-chart__tools">
      {@render controls('dock')}
      <p class="panel-chart__status" role="status">{status}</p>
      <PanelMoreMenu label={moreLabel} items={dockItems} />
    </div>
    <div class="panel-chart__dockplot">
      {#if period === CUSTOM && !query}
        <p class="chart-message">{rangeInvalid}</p>
      {:else if chartSources.length}
        {#key resetToken}
          <Chart sources={chartSources} {timeLabel} {empty} {unavailable} {periodLabel} {text} {stamp} legend={!comparing} bind:csv bind:filled fill title="" />
        {/key}
      {/if}
    </div>
  </div>
{:else}
<div class="panel-chart" bind:this={root}>
  <div class="panel-chart__phone">
    <div class="period-seg" role="group" aria-label={periodLegend}>
      {#each periods as p, i (p)}
        <button
          type="button"
          aria-pressed={period === p}
          onclick={() => { link.period = p; link.from = ''; link.to = '' }}
        >{shortLabel(p, i)}</button>
      {/each}
    </div>
    <PanelMoreMenu label={moreLabel} items={menuItems}>
      {#snippet sub()}
        {#each nearbyChoices as option (option.key)}
          <label class="panel-menu__opt">
            <input
              type="checkbox"
              name="phone-nearby"
              value={option.key}
              checked={nearby.includes(option.key)}
              onchange={() => { link.nearby = nearby.includes(option.key) ? nearby.filter((k) => k !== option.key) : [...nearby, option.key] }}
            >
            <span>{option.label}</span>
          </label>
        {/each}
      {/snippet}
    </PanelMoreMenu>
  </div>
  <p class="panel-chart__status" role="status">{status}</p>
  <div class="panel-chart__controls">
    {@render controls('panel')}
  </div>
  {#if comparing}
    <CompareChips {compare} {link} labels={compareLabels} colours={compareColours}>
      {@render addPicker('phone')}
    </CompareChips>
  {/if}

  {#if period === CUSTOM && !query}
    <p class="chart-message">{rangeInvalid}</p>
  {:else if chartSources.length}
    {#key resetToken}
      <Chart
        sources={chartSources}
        {timeLabel}
        {empty}
        {unavailable}
        {periodLabel}
        {text}
        {stamp}
        legend={!comparing}
        bind:filled
        resizable
        title=""
      />
    {/key}
  {/if}
</div>
{/if}
