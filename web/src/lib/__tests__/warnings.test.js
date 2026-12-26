// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import {
  borderFeatures, byProvince, formatTime, liveWarnings, provinceName, warningNodes,
  warningBox, watchWarnings, warningTitle, REFRESH_MS, STALE_MS,
} from '../warnings.js'
import { readWarningTexts } from '../warningtexts.js'

const NOW = Date.parse('2026-12-22T10:00:00Z')
const warning = (over = {}) => ({
  level: 3, areas: ['smolyan-oblast'],
  sent: '2026-12-21T10:00:00Z', onset: '2026-12-21T22:00:01Z', expires: '2026-12-22T22:00:00Z',
  bg: { headline: 'Значителни валежи!', description: 'Силен вятър.' },
  en: { headline: 'Significant rain!', description: 'Strong wind.' },
  ...over,
})

const dataset = {
  tWarningsNone: 'none', tWarningsTitle: 'Warning: {level} level',
  tWarningsLevelYellow: 'yellow', tWarningsLevelOrange: 'orange', tWarningsLevelRed: 'red',
  tWarningsTime: 'From {from} to {to}.', tWarningsSource: 'Issued {sent}. Source: {link}', warningsUrl: 'https://www.meteoalarm.org',
  tWarningsProvince: '{name} Province', tWarningsProvinceSofiyskaOblast: 'Sofia Province',
}
const texts = readWarningTexts(dataset)

describe('liveWarnings', () => {
  it('drops expired warnings and keeps the ones that start later', () => {
    const expired = warning({ expires: '2026-12-22T10:00:00Z' })
    const later = warning({ onset: '2026-12-23T00:00:00Z', expires: '2026-12-24T00:00:00Z' })
    expect(liveWarnings({ warnings: [expired, later] }, NOW)).toEqual([later])
  })
  it('drops green and unknown levels', () => {
    expect(liveWarnings({ warnings: [warning({ level: 1 }), warning({ level: 5 }), warning({ level: '3' })] }, NOW)).toEqual([])
  })
})

describe('byProvince', () => {
  it('lists every warning of a province, the highest level first', () => {
    const yellow = warning({ level: 2 })
    const red = warning({ level: 4, areas: ['smolyan-oblast', 'haskovo-oblast'] })
    const groups = byProvince([yellow, red])
    expect(groups.get('smolyan-oblast')).toEqual([red, yellow])
    expect(groups.get('haskovo-oblast')).toEqual([red])
  })
})

describe('borderFeatures', () => {
  it('takes the highest level of each province and skips the rest', () => {
    const geometry = { type: 'Polygon', coordinates: [[[0, 0], [1, 0], [1, 1], [0, 0]]] }
    const boundaries = { features: ['smolyan-oblast', 'vidin-oblast'].map((slug) => ({ type: 'Feature', geometry, properties: { slug } })) }
    const out = borderFeatures(boundaries, byProvince([warning({ level: 2 }), warning({ level: 4 })]))
    expect(out.features).toEqual([{ type: 'Feature', geometry, properties: { slug: 'smolyan-oblast', level: 4 } }])
  })
})

describe('texts', () => {
  it('prints Sofia time and drops the feed\'s extra second', () => {
    expect(formatTime('2026-12-21T22:00:01Z', 'bg')).toBe('22 декември, 00:00')
    expect(formatTime('2026-12-21T10:00:00Z', 'en')).toBe('21 December, 12:00')
    expect(formatTime('2026-07-01T10:00:00Z', 'en')).toBe('1 July, 13:00')
  })
  it('names the level in words', () => {
    expect([2, 3, 4].map((l) => warningTitle(texts, l))).toEqual(['Warning: yellow level', 'Warning: orange level', 'Warning: red level'])
  })
  it('names a province with its own form when there is one', () => {
    expect(provinceName(texts, 'smolyan-oblast', 'Smolyan')).toBe('Smolyan Province')
    expect(provinceName(texts, 'sofiyska-oblast', 'Sofia')).toBe('Sofia Province')
  })
})

describe('warningBox', () => {
  const render = (w, lang = 'en') => warningBox(w, texts, lang)
  it('shows the headline, description, time and a linked source', () => {
    const box = render(warning())
    expect(box.textContent).toBe('Warning: orange levelSignificant rain!Strong wind.From 22 December, 00:00 to 23 December, 00:00.Issued 21 December, 12:00. Source: MeteoAlarm')
    expect(box.querySelector('a').getAttribute('href')).toBe('https://www.meteoalarm.org')
    expect(box.querySelector('a').textContent).toBe('MeteoAlarm')
    expect(render(warning(), 'bg').textContent).toContain('Значителни валежи!')
  })
  it('falls back to the other language for an empty text', () => {
    expect(render(warning({ en: { headline: '', description: '' } })).textContent).toContain('Значителни валежи!Силен вятър.')
  })
  it('shows markup in the feed as text', () => {
    const evil = '<img src=x onerror=alert(1)> & <b>10 m/s</b>'
    const box = render(warning({ en: { headline: evil, description: evil } }))
    expect(box.querySelector('img, b')).toBeNull()
    expect(box.textContent).toContain(evil)
  })
})

describe('watchWarnings', () => {
  let hidden = false
  let stop
  let seen
  const flush = () => vi.advanceTimersByTimeAsync(0)
  const show = (on) => {
    hidden = !on
    document.dispatchEvent(new Event('visibilitychange'))
  }
  const start = (load) => {
    seen = []
    stop = watchWarnings((list) => { seen.push(list) }, load)
  }
  beforeEach(() => {
    vi.useFakeTimers({ now: NOW })
    hidden = false
    vi.spyOn(document, 'hidden', 'get').mockImplementation(() => hidden)
  })
  afterEach(() => {
    stop?.()
    vi.restoreAllMocks()
    vi.useRealTimers()
  })

  it('reports an empty answer as an empty list and a failure as unknown', async () => {
    start(async () => ({ warnings: [] }))
    await flush()
    expect(seen).toEqual([[]])
    stop()
    start(async () => { throw new Error('503') })
    await flush()
    expect(seen).toEqual([null])
  })
  it('treats an answer without a list as a failure', async () => {
    start(async () => ({}))
    await flush()
    expect(seen).toEqual([null])
  })
  it('asks every two minutes and does not repeat an unchanged list', async () => {
    const load = vi.fn(async () => ({ warnings: [warning()] }))
    start(load)
    await flush()
    await vi.advanceTimersByTimeAsync(REFRESH_MS * 3)
    expect(load).toHaveBeenCalledTimes(4)
    expect(seen).toEqual([[warning()]])
  })
  it('clears to unknown seven minutes after the last good answer', async () => {
    let up = true
    start(async () => { if (!up) throw new Error('503'); return { warnings: [warning()] } })
    await flush()
    up = false
    await vi.advanceTimersByTimeAsync(STALE_MS - 1000)
    expect(seen).toHaveLength(1)
    await vi.advanceTimersByTimeAsync(1000)
    expect(seen).toEqual([[warning()], null])
    up = true
    await vi.advanceTimersByTimeAsync(REFRESH_MS)
    expect(seen).toHaveLength(3)
  })
  it('drops a warning the moment it expires, without calling that an all-clear', async () => {
    start(async () => ({ warnings: [warning({ expires: new Date(NOW + 30_000).toISOString() })] }))
    await flush()
    await vi.advanceTimersByTimeAsync(29_000)
    expect(seen).toHaveLength(1)
    await vi.advanceTimersByTimeAsync(1_000)
    expect(seen[1]).toBeNull()
  })
  it('makes no request in a hidden tab and one at once when it is back', async () => {
    const load = vi.fn(async () => ({ warnings: [warning()] }))
    start(load)
    await flush()
    show(false)
    await vi.advanceTimersByTimeAsync(12 * 3600_000 + 1000)
    expect(load).toHaveBeenCalledTimes(1)
    show(true)
    expect(seen.at(-1)).toBeNull()
    await flush()
    expect(load).toHaveBeenCalledTimes(2)
    // The one warning expired overnight.
    expect(seen.at(-1)).toBeNull()
  })
  it('hands the list over again when the consumer failed on it', async () => {
    let fail = true
    const calls = []
    stop = watchWarnings(async (list) => { calls.push(list); if (fail) throw new Error('boundaries') }, async () => ({ warnings: [warning()] }))
    await flush()
    fail = false
    await vi.advanceTimersByTimeAsync(REFRESH_MS * 2)
    expect(calls).toHaveLength(2)
  })
  it('stops asking after stop, also with an answer on its way', async () => {
    const load = vi.fn(async () => ({ warnings: [warning()] }))
    start(load)
    stop()
    await vi.advanceTimersByTimeAsync(REFRESH_MS * 2)
    expect(load).toHaveBeenCalledTimes(1)
    expect(seen).toEqual([])
  })
})
