<script>
  // The list of sensors to put next to the open one: the same .colmenu pop-up as NearbyPicker, with a
  // button per row, because a pick adds a line and is taken back on the line's own chip.
  import { closeOnEscape, closeOnOutside } from '../lib/menu.js'

  // rows is a function, read only while the list is open: it sorts every station of the loaded area.
  let { rows, onpick, label, legend, hint, id } = $props()

  let open = $state(false)
  let menuEl = $state()
  let menuBtn = $state()

  $effect(() => {
    if (!open) return
    return closeOnOutside(menuEl, () => { open = false })
  })

  function close() {
    open = false
    menuBtn?.focus()
  }

  function pick(row) {
    close()
    onpick(row.id)
  }
</script>

<svelte:window onkeydown={closeOnEscape(() => open, close)} />

<div class="colmenu colmenu--start" bind:this={menuEl}>
  <button
    type="button"
    class="btn btn--secondary compare-add"
    {id}
    bind:this={menuBtn}
    aria-expanded={open}
    aria-controls="{id}-panel"
    onclick={() => { open = !open }}
  >{label}<span class="colmenu__caret" aria-hidden="true"></span></button>
  <div class="colmenu__panel" id="{id}-panel" hidden={!open}>
    <fieldset>
      <legend>{legend}</legend>
      {#if open}
        {#each rows() as row (row.id)}
          <button type="button" class="colmenu__opt compare-row" onclick={() => pick(row)}>{row.label}</button>
        {:else}
          <p class="compare-hint">{hint}</p>
        {/each}
      {/if}
    </fieldset>
  </div>
</div>
