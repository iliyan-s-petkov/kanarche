<script>
  // Limits and quiet hours for alerts on the open sensor, in a native dialog.
  import { pushSupport } from '../lib/alerts.js'
  import { fillSlots } from '../lib/sea.js'

  let { alerts, favourite, t, labels, privacy, closeLabel = '' } = $props()

  // Starting limits: PM2.5 ticked, PM10 there to be ticked.
  const START = { P2: { on: true, high: 50, low: 15 }, P1: { on: false, high: 120, low: 45 } }
  const METRICS = Object.keys(START)
  const SIDES = ['high', 'low']

  let dialog = $state()
  let opener = null
  let sensor = $state({ id: null, station: '' })
  let form = $state(fromSettings(null))
  let support = $state('ok')
  let error = $state('')
  let sent = $state(false)
  let busy = $state(false)
  let asking = $state(false)
  let submit = $state()

  const nothing = $derived(!METRICS.some((m) => SIDES.some((s) => form.limits[m][s].on)))
  // A device has alerts for one sensor, which may be another one than the dialog shows.
  const here = $derived(alerts.on && alerts.settings.sensorId === sensor.id)
  const notice = $derived(support === 'ok' ? '' : t[support])

  function fromSettings(settings) {
    const limits = Object.fromEntries(METRICS.map((m) => [m, Object.fromEntries(SIDES.map((s) => {
      const saved = settings?.limits[m]?.[s]
      return [s, { on: settings ? saved != null : START[m].on, value: saved ?? START[m][s] }]
    }))]))
    const quiet = settings?.quiet
    return { limits, quiet: { on: !!quiet, from: quiet?.from ?? '22:00', to: quiet?.to ?? '07:00' } }
  }

  export function show(from, { id, station }) {
    opener = from
    sensor = { id, station }
    form = fromSettings(alerts.settings)
    support = pushSupport()
    error = ''
    sent = false
    asking = false
    dialog.showModal()
  }

  // The bell is drawn again when the card moves between the page and the dock, so it is looked up if it is gone.
  function onclose() {
    (opener?.isConnected ? opener : document.querySelector('.panel-bell'))?.focus()
    opener = null
  }

  function stopEscape(e) {
    if (e.key === 'Escape') e.stopPropagation()
  }

  async function run(action, failed) {
    if (busy) return
    busy = true
    error = ''
    sent = false
    try {
      await action()
    } catch (err) {
      support = pushSupport()
      // The browser's own push service refused: switched off in Brave by default, elsewhere by a setting or an add-on.
      const reason = err.name === 'AbortError' ? pushBlocked() : failed
      error = support === 'ok' ? reason : ''
    } finally {
      busy = false
    }
  }

  const pushBlocked = () => ('brave' in navigator ? `${t.push_blocked} ${t.push_blocked_brave}` : t.push_blocked)

  function limitsFromForm() {
    const limits = {}
    for (const m of METRICS) {
      const ticked = SIDES.filter((s) => form.limits[m][s].on)
      if (ticked.length) limits[m] = Object.fromEntries(ticked.map((s) => [s, form.limits[m][s].value]))
    }
    return limits
  }

  function onsubmit(e) {
    e.preventDefault()
    const limits = limitsFromForm()
    const { on, from, to } = form.quiet
    if (Object.values(limits).some((l) => l.high != null && l.low != null && l.low >= l.high)) error = t.limit_error
    else if (on && from === to) error = t.quiet_error
    else {
      const wasHere = here
      run(async () => {
        await alerts.save({ sensorId: sensor.id, limits, quiet: on ? { from, to } : null })
        // Turned on: the dialog stays, now with the test button.
        if (wasHere) dialog.close()
        else asking = !favourite.has(sensor.id) && !favourite.full
      }, t.save_error)
    }
  }

  function answer(add) {
    if (add) favourite.add(sensor.id, sensor.station)
    asking = false
    submit.focus() // the pressed button is gone
  }
</script>

<dialog class="alert-dialog" bind:this={dialog} aria-labelledby="alert-dialog-title" {onclose} onkeydown={stopEscape}>
  <header class="alert-dialog__head">
    <h2 id="alert-dialog-title">{sensor.station ? fillSlots(t.title_station, { station: sensor.station }) : fillSlots(t.title, { sensor: sensor.id })}</h2>
    <button type="button" class="alert-dialog__close" aria-label={closeLabel} title={closeLabel} onclick={() => dialog.close()}>
      <svg viewBox="0 0 16 16" width="16" height="16" aria-hidden="true"><path d="M4 4l8 8M12 4l-8 8" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" /></svg>
    </button>
  </header>

  <form class="alert-dialog__body" aria-busy={busy} {onsubmit}>
    <p>{t.intro}</p>
    <div role="status">{#if notice}<p><strong>{notice}</strong></p>{/if}</div>
    {#if alerts.on && !here}<p>{t.elsewhere}</p>{/if}

    {#each METRICS as m (m)}
      <fieldset>
        <legend>{labels[m]}</legend>
        {#each SIDES as s (s)}
          {@const limit = form.limits[m][s]}
          <div class="alert-dialog__row">
            <label><input type="checkbox" bind:checked={limit.on} />{t[s]}</label>
            <input type="number" min="1" max="500" step="1" inputmode="numeric" required disabled={!limit.on} aria-label={`${labels[m]}: ${t[s]}, µg/m³`} bind:value={limit.value} />
            <span aria-hidden="true">µg/m³</span>
          </div>
        {/each}
      </fieldset>
    {/each}

    <div class="alert-dialog__row alert-dialog__quiet">
      <label><input type="checkbox" bind:checked={form.quiet.on} />{t.quiet}</label>
      <span class="alert-dialog__hours">
        <span class="alert-dialog__hour"><span aria-hidden="true">{t.from}</span> <input type="time" required disabled={!form.quiet.on} aria-label={`${t.quiet}: ${t.from}`} bind:value={form.quiet.from} /></span>
        <span class="alert-dialog__hour"><span aria-hidden="true">{t.to}</span> <input type="time" required disabled={!form.quiet.on} aria-label={`${t.quiet}: ${t.to}`} bind:value={form.quiet.to} /></span>
      </span>
    </div>
    <p class="alert-dialog__small">{t.quiet_hint}</p>

    <div role="alert">{#if error}<p class="alert-dialog__error">{error}</p>{/if}</div>
    <div role="status">{#if sent}<p class="alert-dialog__sent">{t.test_sent}</p>{/if}</div>
    <div class:alert-dialog__ask={asking}>
      <div role="status">{#if asking}<p class="alert-dialog__question">{t.favourite_ask} {#if !favourite.list.length}{t.favourite_first}{/if}</p>{/if}</div>
      {#if asking}
        <div class="alert-dialog__answers">
          <button type="button" class="btn btn--secondary" onclick={() => answer(true)}>{t.favourite_add}</button>
          <button type="button" class="btn btn--ghost" onclick={() => answer(false)}>{t.favourite_no}</button>
        </div>
      {/if}
    </div>
    <div class="alert-dialog__actions">
      <button type="submit" bind:this={submit} class="btn btn--primary" disabled={nothing || support === 'ios' || support === 'unsupported'}>{here ? t.save : t.on}</button>
      {#if here}
        <button type="button" class="btn btn--secondary" onclick={() => run(async () => { await alerts.test(); sent = true }, t.test_error)}>{t.test}</button>
        <button type="button" class="btn btn--ghost" onclick={() => run(async () => { await alerts.off(); dialog.close() }, t.save_error)}>{t.off}</button>
      {/if}
    </div>
    <p class="alert-dialog__small">{t.note}</p>
    <p class="alert-dialog__small">{t.storage} <a href={privacy}>{t.privacy}</a></p>
  </form>
</dialog>
