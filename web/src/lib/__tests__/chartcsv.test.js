import { describe, it, expect } from 'vitest'
import { chartCSV, csvName } from '../chartcsv.js'

const T0 = Date.parse('2026-12-25T22:00:00Z') / 1000

describe('chartCSV', () => {
  it('writes a UTC time column and one raw column per line', () => {
    const lines = [{ label: 'µg/m³', name: 'ФПЧ2.5', unit: 'µg/m³' }, { label: 'Температура', unit: '°C' }]
    expect(chartCSV(lines, [[T0, T0 + 600], [12.345, 0], [-3.5, null]], 'Време')).toBe(
      '\uFEFFВреме (UTC),ФПЧ2.5 (µg/m³),Температура (°C)\r\n' +
      '2026-12-25T22:00:00Z,12.345,-3.5\r\n' +
      '2026-12-25T22:10:00Z,0,\r\n')
  })

  it('quotes a heading that holds a comma or a quote', () => {
    expect(chartCSV([{ label: 'a, "b"' }], [[T0], [1]], 'Time')).toContain('Time (UTC),"a, ""b"""\r\n')
  })
})

describe('csvName', () => {
  const data = [[T0, T0 + 86400], [1, 2]]
  it('names the area and the dates', () => {
    expect(csvName('/api/v1/area/veliko-tarnovo/series?metric=P2&period=24h', data)).toBe('kanarche-area-veliko-tarnovo-2026-12-25-2026-12-26.csv')
  })
  it('names the sensor, and one date for a window inside one day', () => {
    expect(csvName('/api/v1/sensor/101/series?metric=P2', [[T0, T0 + 600], [1, 2]])).toBe('kanarche-sensor-101-2026-12-25.csv')
  })
})
