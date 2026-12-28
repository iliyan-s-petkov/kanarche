import { describe, it, expect, vi } from 'vitest'
import { createGasDiamonds, gasFeatures } from '../mapgas.js'
import { hideLayers, isHidden } from '../mapgrid.js'
import { rampColour } from '../ramp.js'
import { GAS_LABEL_LAYER_ID, GAS_LAYER_ID, HEX_LABEL_LAYER_ID, HEX_LAYER_ID, LABEL_LAYER_ID, LAYER_ID, OFFICIAL_LAYER_ID } from '../mapids.js'
import { POLLEN_HIDES } from '../mappollen.js'
import { SEA_LAYER_ID } from '../sea.js'

const bands = [{ upper: 10, colour: '#50f0e6' }, { upper: 25, colour: '#50ccaa' }, { upper: null, colour: '#f0e641' }]
const eea = new Set(['eea'])
const stations = [
  { code: 'A', name: 'A', lat: 42.68, lon: 23.31, values: { NO2: { value: 31, sensor_id: 9 }, CO: { value: 0.4, sensor_id: 9 } } },
  { code: 'B', name: 'B', lat: 42.66, lon: 23.4, values: { NO2: { value: 0, sensor_id: 12 } } },
  { code: 'C', name: 'C', lat: 43, lon: 24, values: {} },
]

function fakeMap() {
  const layers = new Map([HEX_LAYER_ID, HEX_LABEL_LAYER_ID, LAYER_ID, LABEL_LAYER_ID, OFFICIAL_LAYER_ID, SEA_LAYER_ID].map((id) => [id, {}]))
  const sources = {}
  const vis = {}
  return {
    layers, vis, sources,
    order: [],
    getLayer: (id) => layers.get(id),
    addLayer(layer, before) { layers.set(layer.id, layer); vis[layer.id] = layer.layout.visibility; this.order.push([layer.id, before]) },
    addSource: (id, s) => { sources[id] = { data: s.data, setData: vi.fn((d) => { sources[id].data = d }) } },
    getSource: (id) => sources[id],
    setLayoutProperty: (id, k, v) => { vis[id] = v },
  }
}
const cfg = { metric: 'NO2', noDataColour: '#ccc', labelColour: '#161616', markerStrokeColour: '#fff', lang: 'bg' }
const state = { scales: [{ metric: 'NO2', bands }] }

describe('gasFeatures', () => {
  it('puts each fresh value at its station, coloured like the hexagons', () => {
    const features = gasFeatures(stations, 'NO2', bands, '#ccc', eea)
    expect(features.map((f) => f.geometry.coordinates)).toEqual([[23.31, 42.68], [23.4, 42.66]])
    expect(features.map((f) => f.properties)).toEqual([
      { id: 9, value: 31, colour: rampColour(31, bands, '#ccc'), band: 2 },
      { id: 12, value: 0, colour: rampColour(0, bands, '#ccc'), band: 0 },
    ])
  })
  it('draws none with the official source switched off', () => {
    expect(gasFeatures(stations, 'NO2', bands, '#ccc', new Set(['sensor.community']))).toEqual([])
  })
})

describe('the gas layers', () => {
  it('hides the grid and the markers while on, and gives them back', () => {
    const map = fakeMap()
    const gas = createGasDiamonds(map, state, cfg)
    gas.set(stations)
    for (const id of [HEX_LAYER_ID, HEX_LABEL_LAYER_ID, LAYER_ID, LABEL_LAYER_ID, OFFICIAL_LAYER_ID]) expect(map.vis[id]).toBe('none')
    expect(Object.values(map.sources)[0].data.features).toHaveLength(2)
    gas.set(null)
    for (const id of [HEX_LAYER_ID, HEX_LABEL_LAYER_ID, LAYER_ID, LABEL_LAYER_ID, OFFICIAL_LAYER_ID]) expect(map.vis[id]).toBe('visible')
    expect(Object.values(map.sources)[0].data.features).toEqual([])
  })

  it('tells the map when the diamonds stand in for the cells', () => {
    const onDiamonds = vi.fn()
    const gas = createGasDiamonds(fakeMap(), { ...state, onDiamonds }, cfg)
    gas.set(stations)
    gas.set(null)
    expect(onDiamonds.mock.calls).toEqual([[true], [false]])
  })

  it('does not repaint what is already drawn', () => {
    const map = fakeMap()
    const gas = createGasDiamonds(map, state, cfg)
    gas.set(stations)
    gas.set(stations)
    expect(Object.values(map.sources)[0].setData).toHaveBeenCalledTimes(1)
  })

  // The layer placed later yields, so the labels go under the diamonds and never cover one.
  it('sits under the bathing sites with the values below the diamonds', () => {
    const map = fakeMap()
    createGasDiamonds(map, state, cfg)
    expect(map.order).toEqual([[GAS_LAYER_ID, SEA_LAYER_ID], [GAS_LABEL_LAYER_ID, GAS_LAYER_ID]])
    expect(map.getLayer(GAS_LAYER_ID).layout['icon-ignore-placement']).toBe(false)
    expect(map.getLayer(GAS_LAYER_ID).layout['icon-allow-overlap']).toBe(true)
    expect(map.getLayer(GAS_LABEL_LAYER_ID).layout['text-allow-overlap']).toBe(false)
  })
})

describe('hideLayers', () => {
  it('shows a layer only when nobody hides it', () => {
    const map = fakeMap()
    hideLayers(map, 'provinces', POLLEN_HIDES, true)
    const gas = createGasDiamonds(map, state, cfg)
    expect(map.vis[GAS_LAYER_ID]).toBe('none')
    gas.set(stations)
    // Pollen off under a gas: the grid stays away, the diamonds come.
    hideLayers(map, 'provinces', POLLEN_HIDES, false)
    expect(map.vis[HEX_LAYER_ID]).toBe('none')
    expect(map.vis[GAS_LAYER_ID]).toBe('visible')
    // PM back under pollen: the grid waits for pollen.
    hideLayers(map, 'provinces', POLLEN_HIDES, true)
    gas.set(null)
    expect(map.vis[HEX_LAYER_ID]).toBe('none')
    expect(map.vis[LAYER_ID]).toBe('visible')
    expect(isHidden(map, HEX_LAYER_ID)).toBe(true)
  })
})
