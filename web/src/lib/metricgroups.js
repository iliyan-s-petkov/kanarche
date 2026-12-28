// The metric menu's groups, in the order each lists its metrics. A metric named here by none goes to "other".
const GROUPS = {
  pm: ['P2', 'P1'],
  gases: ['NO2', 'O3', 'SO2', 'CO', 'C6H6', 'NOX'],
  other: ['temperature', 'humidity', 'pressure', 'noise_LAeq', 'noise_LA_max'],
}

// [{ id, options }] for the groups that have at least one of the options.
export function groupOptions(options) {
  const named = Object.values(GROUPS).flat()
  return Object.entries(GROUPS).map(([id, metrics]) => ({
    id,
    options: [
      ...metrics.flatMap((m) => options.filter((o) => o.metric === m)),
      ...(id === 'other' ? options.filter((o) => !named.includes(o.metric)) : []),
    ],
  })).filter((g) => g.options.length > 0)
}

export const inMenuOrder = (options) => groupOptions(options).flatMap((g) => g.options)

export const isGas = (metric) => GROUPS.gases.includes(metric)
