import { legibleStroke } from './axiscolour.js'

// One rule for the line and its chip: the slot's colour, at the 3:1 a graphic needs on this surface.
export function compareColour(colours, slot, surface) {
  return legibleStroke(colours[slot % colours.length], surface, 3)
}

// An official station has a name. Its number is made up by us, so it says nothing to a reader.
export function compareName(station, sensorWord) {
  return station.name || `${sensorWord} ${station.id}`
}

// The chart's sources: one line per compared sensor that has a device measuring the metric.
export function compareSources(stations, { metric, query, unit, sensorWord, colours, surface }) {
  return stations.filter((s) => s.sources[metric] != null).map((s) => ({
    key: s.key,
    url: `/api/v1/sensor/${encodeURIComponent(s.sources[metric])}/series?metric=${encodeURIComponent(metric)}&${query}`,
    label: compareName(s, sensorWord),
    colour: compareColour(colours, s.slot, surface),
    scale: 'y',
    unit,
    tolerant: true,
  }))
}
