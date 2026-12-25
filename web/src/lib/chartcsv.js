// The chart's readings as a CSV file: UTC times, then one column per line on the plot.

const iso = (seconds) => new Date(seconds * 1000).toISOString().replace('.000Z', 'Z')
const cell = (text) => (/[",\r\n]/.test(text) ? `"${text.replaceAll('"', '""')}"` : text)

// lines and data are Chart.svelte's own: [{ name, label, unit }] and [times in epoch seconds, ...columns].
// The byte order mark makes Excel read the Cyrillic headings as UTF-8.
export function chartCSV(lines, data, timeLabel) {
  const head = [`${timeLabel} (UTC)`, ...lines.map((l) => {
    const name = l.name ?? l.label
    return l.unit ? `${name} (${l.unit})` : name
  })]
  const rows = data[0].map((time, i) => [iso(time), ...data.slice(1).map((column) => column[i] ?? '')])
  return '\uFEFF' + [head.map(cell), ...rows].map((row) => row.join(',') + '\r\n').join('')
}

// kanarche-area-sofia-2026-12-25-2026-12-26.csv, from the first line's series url and the readings' dates.
export function csvName(url, data) {
  const [, kind, id] = url.match(/\/(area|sensor)\/([^/]+)\/series/) ?? []
  const first = iso(data[0][0]).slice(0, 10)
  const last = iso(data[0][data[0].length - 1]).slice(0, 10)
  return ['kanarche', kind, id, first, last === first ? '' : last].filter(Boolean).join('-') + '.csv'
}
