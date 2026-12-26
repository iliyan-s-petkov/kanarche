import { describe, it, expect } from 'vitest'
import { contrastRatio } from '../axiscolour.js'
import { compareColour, compareName, compareSources } from '../comparelines.js'

const COLOURS = ['rgb(20, 40, 120)', 'rgb(217, 119, 6)']
const DARK = 'rgb(20, 20, 20)'

describe('the lines of a comparison', () => {
  it('keeps every line legible on a light and on a dark page', () => {
    for (const surface of ['rgb(255, 255, 255)', DARK]) {
      for (const slot of [0, 1]) {
        expect(contrastRatio(compareColour(COLOURS, slot, surface), surface)).toBeGreaterThanOrEqual(3)
      }
    }
  })

  it('names an official station by its name and any other by its number', () => {
    expect(compareName({ id: 5, name: 'Druzhba' }, 'Sensor')).toBe('Druzhba')
    expect(compareName({ id: 5, name: '' }, 'Sensor')).toBe('Sensor 5')
  })

  it('asks for the device that measures the metric, and asks nothing for a station without one', () => {
    const stations = [
      { key: 10, id: 10, name: '', slot: 0, sources: { temperature: 11 } },
      { key: 20, id: 20, name: '', slot: 1, sources: { P2: 20 } },
      { key: 31, id: 30, name: '', slot: 3, sources: { temperature: 31 } },
    ]
    const lines = compareSources(stations, {
      metric: 'temperature', query: 'period=24h', unit: '°C', sensorWord: 'Sensor', colours: COLOURS, surface: DARK,
    })
    expect(lines.map((l) => l.url)).toEqual([
      '/api/v1/sensor/11/series?metric=temperature&period=24h', '/api/v1/sensor/31/series?metric=temperature&period=24h',
    ])
    expect(lines.map((l) => [l.key, l.label, l.scale, l.unit, l.tolerant])).toEqual([
      [10, 'Sensor 10', 'y', '°C', true], [31, 'Sensor 30', 'y', '°C', true],
    ])
    // The colour belongs to the slot, not to the place in the list.
    expect(lines[1].colour).toBe(compareColour(COLOURS, 3, DARK))
  })
})
