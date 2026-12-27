<script>
  // Opens the alert dialog. It stands beside the star, filled on the sensor that has alerts.
  let { label = '', on = false, onbell } = $props()
</script>

<button type="button" class="panel-bell" aria-haspopup="dialog" aria-label={label} title={label} onclick={(e) => onbell(e.currentTarget)}>
  <svg width="18" height="18" viewBox="0 0 16 16" fill={on ? 'currentColor' : 'none'} stroke="currentColor" stroke-width="1.4" stroke-linejoin="round" aria-hidden="true">
    <path d="M8 2a4 4 0 0 0-4 4v3l-1.3 2.3h10.6L12 9V6a4 4 0 0 0-4-4z" /><path d="M6.6 13.4a1.5 1.5 0 0 0 2.8 0" stroke-linecap="round" />
  </svg>
</button>
