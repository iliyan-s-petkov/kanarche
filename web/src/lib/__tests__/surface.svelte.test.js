// @vitest-environment jsdom
import { describe, it, expect, afterEach } from 'vitest'
import { flushSync } from 'svelte'
import { pageSurface } from '../surface.svelte.js'

const DARK = 'rgb(20, 20, 20)'

describe('the page surface', () => {
  afterEach(() => {
    document.documentElement.removeAttribute('data-theme')
    document.documentElement.removeAttribute('style')
  })

  it('follows the theme switch', async () => {
    let seen
    const stop = $effect.root(() => { $effect(() => { seen = pageSurface() }) })
    flushSync()
    expect(seen).toBe('rgb(255, 255, 255)')
    document.documentElement.style.setProperty('--bg', DARK)
    document.documentElement.setAttribute('data-theme', 'dark')
    await new Promise((r) => setTimeout(r))
    flushSync()
    expect(seen).toBe(DARK)
    stop()
  })
})
