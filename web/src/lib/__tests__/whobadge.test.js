import { describe, it, expect } from 'vitest'
import { dayMean, whoBadge } from '../whobadge.js'

const HOUR = 3600e3
const NOW = Date.parse('2026-09-27T12:00:00Z')

// One point per listed [hoursAgo, value], half an hour into that hour.
const series = (points) => ({
  t: points.map(([h]) => new Date(NOW - h * HOUR - HOUR / 2).toISOString()),
  v: points.map(([, v]) => v),
})
const hours = (n, value) => Array.from({ length: n }, (_, h) => [h, value])

describe('dayMean', () => {
  it('needs 18 of the last 24 hours', () => {
    expect(dayMean(series(hours(17, 30)), NOW)).toBeNull()
    expect(dayMean(series(hours(18, 30)), NOW)).toBe(30)
  })

  it('averages hourly means, so a dense hour counts once', () => {
    const dense = Array.from({ length: 30 }, () => [0, 200])
    expect(dayMean(series([...dense, ...hours(18, 20).slice(1)]), NOW)).toBeCloseTo((200 + 17 * 20) / 18)
  })

  it('ignores points older than 24 hours', () => {
    expect(dayMean(series([...hours(24, 10), [25, 1000]]), NOW)).toBe(10)
    expect(dayMean({}, NOW)).toBeNull()
  })
})

describe('whoBadge', () => {
  const template = '{ratio}× WHO over 24 h'

  it('shows only a rounded ratio above 1.0', () => {
    expect(whoBadge('P2', 15.7, template, 'en')).toBe('')
    expect(whoBadge('P2', 15.8, template, 'en')).toBe('1.1× WHO over 24 h')
    expect(whoBadge('P1', 90, template, 'en')).toBe('2.0× WHO over 24 h')
    expect(whoBadge('P2', 22.5, '{ratio}× СЗО за 24 ч.', 'bg')).toBe('1,5× СЗО за 24 ч.')
  })

  it('is empty without a mean or for other metrics', () => {
    expect(whoBadge('P2', null, template, 'en')).toBe('')
    expect(whoBadge('temperature', 90, template, 'en')).toBe('')
  })
})
