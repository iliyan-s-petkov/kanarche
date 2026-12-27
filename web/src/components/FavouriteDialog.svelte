<script>
  // The starred sensors, in a native dialog: open, name, move up, remove.
  import { flushSync } from 'svelte'
  import { fillSlots } from '../lib/sea.js'
  import { NAME_LIMIT } from '../lib/favourite.js'

  let { favourite, t, sensorLabel, closeLabel = '', href, onopen } = $props()

  let dialog = $state()
  let shown = $state(false)
  let opener = null
  let status = $state('')
  let editing = $state(null)
  let draft = $state('')

  const defaultName = (id) => `${sensorLabel} ${id}`
  const nameOf = (f) => f.name || defaultName(f.id)
  const find = (id) => favourite.list.find((f) => f.id === id)

  // starred: the sensor the star was just pressed on. One that is not in the list did not fit.
  export function show(from, starred = null) {
    opener = from
    status = ''
    editing = null
    shown = true
    flushSync()
    dialog.showModal()
    const added = starred !== null && find(starred)
    if (added) {
      edit(added)
      status = fillSlots(t.added, { name: nameOf(added) })
    } else if (starred !== null) status = t.full
  }

  // The star is drawn again when the card moves, and the map button leaves with the last favourite.
  function onclose() {
    shown = false
    flushSync()
    ;(opener?.isConnected ? opener : document.querySelector('.panel-star, .maplibregl-canvas'))?.focus()
    opener = null
  }

  function stopEscape(e) {
    if (e.key === 'Escape') e.stopPropagation()
  }

  // The pressed button may be gone after a change, so the focus is placed by hand.
  function focusIn(selector) {
    flushSync()
    dialog.querySelector(selector)?.focus()
  }

  function edit(f) {
    editing = f.id
    draft = f.name
    status = ''
    focusIn('input')
  }

  function save(e) {
    e.preventDefault()
    const id = editing
    favourite.rename(id, draft)
    editing = null
    focusIn(`[data-id="${id}"] .fav-list__rename`)
  }

  function moveUp(f) {
    favourite.moveUp(f.id)
    const n = favourite.list.findIndex((x) => x.id === f.id) + 1
    status = fillSlots(t.moved, { name: nameOf(f), n, total: favourite.list.length })
    focusIn(`[data-id="${f.id}"] ${n > 1 ? '.fav-list__up' : 'a'}`)
  }

  function remove(f, i) {
    favourite.remove(f.id)
    status = fillSlots(t.removed, { name: nameOf(f) })
    const next = favourite.list[i] ?? favourite.list.at(-1)
    focusIn(next ? `[data-id="${next.id}"] a` : '.alert-dialog__close')
  }

  function follow(id) {
    dialog.close()
    onopen(id)
  }

  const under = (f, i) => [f.name && defaultName(f.id), i === 0 && t.first].filter(Boolean).join(' · ')
</script>

{#snippet action(kind, label, d, onclick)}
  <button type="button" class="alert-dialog__close fav-list__{kind}" aria-label={label} title={label} {onclick}>
    <svg viewBox="0 0 16 16" width="18" height="18" aria-hidden="true"><path {d} fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" /></svg>
  </button>
{/snippet}

{#if shown}
  <dialog class="alert-dialog fav-dialog" bind:this={dialog} aria-labelledby="fav-dialog-title" {onclose} onkeydown={stopEscape}>
    <header class="alert-dialog__head">
      <h2 id="fav-dialog-title">{t.title}</h2>
      {@render action('close', closeLabel, 'M4 4l8 8M12 4l-8 8', () => dialog.close())}
    </header>
    <div class="alert-dialog__body">
      <div role="status">
        {#if status}<p>{status}</p>{/if}
        {#if !favourite.saved}<p><strong>{t.unsaved}</strong></p>{/if}
      </div>
      {#if favourite.list.length}
        <ol class="fav-list">
          {#each favourite.list as f, i (f.id)}
            {@const name = nameOf(f)}
            <li data-id={f.id}>
              <div class="fav-list__row">
                <a class="fav-list__open" href={href(f.id)} onclick={() => follow(f.id)}>
                  <b><bdi>{name}</bdi></b>
                  {#if under(f, i)}<small>{under(f, i)}</small>{/if}
                </a>
                {#if i > 0}{@render action('up', fillSlots(t.up, { name }), 'M8 13V3M4 7l4-4 4 4', () => moveUp(f))}{/if}
                {@render action('rename', fillSlots(t.rename, { name }), 'M3 13l.7-2.9L10.8 3l2.2 2.2-7.1 7.1z', () => edit(f))}
                {@render action('remove', fillSlots(t.remove, { name }), 'M3 4.5h10M6.5 4.5V3h3v1.5M4.5 4.5l.5 8.5h6l.5-8.5', () => remove(f, i))}
              </div>
              {#if editing === f.id}
                <form class="fav-list__edit" onsubmit={save}>
                  <label for="fav-name">{t.name}</label>
                  <div class="fav-list__field">
                    <input id="fav-name" type="text" maxlength={NAME_LIMIT} autocomplete="off" placeholder={defaultName(f.id)} aria-describedby="fav-name-hint" bind:value={draft} />
                    <button type="submit" class="btn btn--primary">{t.save}</button>
                  </div>
                  <p id="fav-name-hint" class="alert-dialog__small">{t.name_hint}</p>
                </form>
              {/if}
            </li>
          {/each}
        </ol>
        <p class="alert-dialog__small">{t.note}</p>
      {:else}
        <p>{t.empty}</p>
      {/if}
    </div>
  </dialog>
{/if}
