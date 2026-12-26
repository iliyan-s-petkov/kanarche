// Times over the WHO 24-hour guideline, from one sensor's 24h series.
import contract from './contract.json'

const HOUR = 3600e3
const MIN_HOURS = 18

export const hasWhoDay = (metric) => Object.hasOwn(contract.who_day, metric)

// Mean of the hourly means of the last 24 hours, or null under 18 hours with data.
export function dayMean(body, now = Date.now()) {
  const hours = new Map()
  body?.t?.forEach((t, i) => {
    const hour = Math.floor((now - Date.parse(t)) / HOUR)
    const value = body.v?.[i]
    if (hour < 0 || hour > 23 || !Number.isFinite(value)) return
    const [sum, n] = hours.get(hour) ?? [0, 0]
    hours.set(hour, [sum + value, n + 1])
  })
  if (hours.size < MIN_HOURS) return null
  return [...hours.values()].reduce((total, [sum, n]) => total + sum / n, 0) / hours.size
}

// The badge text, or '' unless the ratio rounded to one decimal is above 1.0.
export function whoBadge(metric, mean, template, lang) {
  if (!hasWhoDay(metric) || mean == null || !template) return ''
  const ratio = Math.round((mean / contract.who_day[metric]) * 10) / 10
  if (!(ratio > 1)) return ''
  return template.replace('{ratio}', ratio.toLocaleString(lang, { minimumFractionDigits: 1, maximumFractionDigits: 1 }))
}
