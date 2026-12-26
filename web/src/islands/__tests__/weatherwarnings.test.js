// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { mount } from '../weatherwarnings.js'
import { REFRESH_MS, STALE_MS } from '../../lib/warnings.js'

const warning = (over = {}) => ({
  level: 3, areas: ['smolyan-oblast'],
  sent: '2026-12-21T10:00:00Z', onset: '2026-12-21T22:00:01Z', expires: '2026-12-22T22:00:00Z',
  bg: { headline: 'Валежи', description: 'Вятър' }, en: { headline: 'Rain', description: 'Wind' },
  ...over,
})
const flush = () => vi.advanceTimersByTimeAsync(0)
let el, stop

beforeEach(() => {
  vi.useFakeTimers({ now: Date.parse('2026-12-22T10:00:00Z') })
  document.documentElement.lang = 'en'
  document.body.innerHTML = `<div hidden data-province="smolyan-oblast" data-t-warnings-title="Warning: {level} level"
    data-t-warnings-level-yellow="yellow" data-t-warnings-level-orange="orange" data-t-warnings-level-red="red"
    data-t-warnings-time="{from} to {to}" data-t-warnings-source="{sent} {link}" data-warnings-url="https://www.meteoalarm.org"></div>`
  el = document.body.firstElementChild
})
afterEach(() => {
  stop?.()
  vi.useRealTimers()
})

describe('the weather warnings box', () => {
  it('lists the warnings of its own province, highest level first', async () => {
    stop = mount(el, async () => ({ warnings: [warning({ level: 2 }), warning({ level: 4 }), warning({ areas: ['vidin-oblast'] })] }))
    await flush()
    expect(el.hidden).toBe(false)
    expect([...el.querySelectorAll('h2')].map((h) => h.textContent)).toEqual(['Warning: red level', 'Warning: yellow level'])
    expect(el.getAttribute('aria-live')).toBeNull()
  })
  it('stays hidden and empty without a warning and without an answer', async () => {
    for (const load of [async () => ({ warnings: [] }), async () => ({ warnings: [warning({ areas: ['vidin-oblast'] })] }), async () => { throw new Error('503') }]) {
      stop = mount(el, load)
      await flush()
      expect(el.hidden).toBe(true)
      expect(el.childElementCount).toBe(0)
      stop()
    }
  })
  it('keeps its nodes when only another province changed, and clears when the answers stop', async () => {
    let answer = async () => ({ warnings: [warning()] })
    stop = mount(el, () => answer())
    await flush()
    const first = el.firstElementChild
    answer = async () => ({ warnings: [warning(), warning({ areas: ['vidin-oblast'] })] })
    await vi.advanceTimersByTimeAsync(REFRESH_MS)
    expect(el.firstElementChild).toBe(first)
    answer = async () => { throw new Error('503') }
    await vi.advanceTimersByTimeAsync(STALE_MS)
    expect(el.hidden).toBe(true)
  })
})
