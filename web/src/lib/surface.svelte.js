import { createSubscriber } from 'svelte/reactivity'

// The page's background colour, for lines and swatches that have to stay legible on it.
// Reading it in a $derived follows the theme switch and the system setting.
const FALLBACK = 'rgb(255, 255, 255)' // --bg light

const watchTheme = createSubscriber((update) => {
  const observer = new MutationObserver(update)
  observer.observe(document.documentElement, { attributes: true, attributeFilter: ['data-theme'] })
  const media = globalThis.matchMedia?.('(prefers-color-scheme: dark)')
  media?.addEventListener?.('change', update)
  return () => {
    observer.disconnect()
    media?.removeEventListener?.('change', update)
  }
})

export function pageSurface() {
  watchTheme()
  return getComputedStyle(document.documentElement).getPropertyValue('--bg').trim() || FALLBACK
}
