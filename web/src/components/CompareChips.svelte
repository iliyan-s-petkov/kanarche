<script>
  // The compared sensors: a chip per line, the way out, and a hint until a second sensor is there. The map
  // dock shows it in its title row, the card under the map above the chart. `children` is the phone's
  // "add a sensor" list, which the desktop has among the chart's controls.
  import { tick } from 'svelte'
  import { number } from '../lib/areacards.js'
  import { compareColour } from '../lib/comparelines.js'
  import { focusFirst } from '../lib/menu.js'
  import { pageSurface } from '../lib/surface.svelte.js'

  let { compare, link, labels, colours, children = null } = $props()

  let root = $state()
  const metric = $derived(link.metrics[0])
  const surface = $derived(pageSurface())
  const lang = document.documentElement.lang

  const chips = $derived(compare.stations.map((s) => ({
    ...s,
    colour: compareColour(colours, s.slot, surface),
    value: s.values[metric] ?? null,
    noData: s.known && (!(metric in s.sources) || link.filled[s.key] === false),
  })))

  const card = () => root.closest('.map-dock, .panel-chart')

  async function remove(key, at) {
    const within = card()
    compare.remove(key)
    await tick()
    // The chip that took the removed one's place. The open sensor's chip has no button, hence at - 1.
    const next = root.querySelectorAll('.compare-chip__remove')[at - 1]
    if (next) next.focus()
    else focusFirst(within, '.compare-add')
  }

  async function end() {
    const within = card()
    compare.stop()
    await tick()
    focusFirst(within, '.compare-start', '.panel-more')
  }
</script>

<div class="compare" class:compare--many={chips.length > 2} bind:this={root}>
  <ul class="compare__chips">
    {#each chips as chip, i (chip.key)}
      <li class="compare-chip">
        <svg class="compare-chip__line" viewBox="0 0 16 4" aria-hidden="true">
          <line x1="2" y1="2" x2="14" y2="2" stroke={chip.colour} stroke-width="3" stroke-linecap="round" />
        </svg>
        <span class="compare-chip__name">{#if !chip.name}<span class="compare-chip__word">{labels.sensor}{' '}</span>{chip.id}{:else}{chip.name}{/if}</span>
        {#if chip.noData}
          <span>{labels.noData}</span>
        {:else if chip.value !== null}
          <strong>{number(chip.value, lang)}</strong>
        {/if}
        {#if i > 0}
          {@const name = labels.remove.replace('{id}', chip.name || chip.id)}
          <button type="button" class="compare-chip__remove" aria-label={name} title={name} onclick={() => remove(chip.key, i)}>
            <svg viewBox="0 0 16 16" aria-hidden="true">
              <path d="M3.5 3.5l9 9M12.5 3.5l-9 9" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" />
            </svg>
          </button>
        {/if}
      </li>
    {/each}
  </ul>
  {@render children?.()}
  <button type="button" class="compare__end" onclick={end}>{labels.end}</button>
  {#if chips.length === 1}<p class="compare-hint">{labels.hint}</p>{/if}
</div>
