// Weather warnings: the pure builders and the refresh rules, shared by the home map and the area pages.
import { getFresh, serverNow } from './api.js'

export const WARNINGS_URL = '/api/v1/weather-warnings'
export const REFRESH_MS = 2 * 60 * 1000
// The oldest answer still shown when refreshes fail.
export const STALE_MS = 7 * 60 * 1000

const SVG_NS = 'http://www.w3.org/2000/svg'
const LEVELS = { 2: 'yellow', 3: 'orange', 4: 'red' }
export const levelName = (level) => LEVELS[level]

// The data-t-warnings-* attributes. The dataset itself is kept for the per-province name forms.
export function readWarningTexts(d) {
  const s = (k) => d[k] || ''
  return {
    layer: s('tWarningsLayer'),
    none: s('tWarningsNone'),
    title: s('tWarningsTitle'),
    levels: { 2: s('tWarningsLevelYellow'), 3: s('tWarningsLevelOrange'), 4: s('tWarningsLevelRed') },
    time: s('tWarningsTime'),
    source: s('tWarningsSource'),
    url: s('warningsUrl'),
    province: s('tWarningsProvince'),
    provinceForms: Object.fromEntries(['sofia-grad-oblast', 'sofiyska-oblast'].map((slug) => [
      slug, s(`tWarningsProvince${slug.replace(/(?:^|-)([a-z])/g, (_, c) => c.toUpperCase())}`),
    ])),
  }
}

export const provinceName = (texts, slug, name) => texts.provinceForms[slug] || texts.province.replace('{name}', () => name)

export const warningTitle = (texts, level) => texts.title.replace('{level}', texts.levels[level])

// Not expired, and a level this page can name. A warning that starts later stays.
export function liveWarnings(body, now) {
  return body.warnings.filter((w) => Object.hasOwn(LEVELS, w.level) && typeof w.level === 'number' && Date.parse(w.expires) > now)
}

// Slug to that province's warnings, highest level first, then by start.
export function byProvince(warnings) {
  const groups = new Map()
  const sorted = [...warnings].sort((a, b) => b.level - a.level || Date.parse(a.onset) - Date.parse(b.onset))
  for (const w of sorted) {
    for (const slug of w.areas) groups.set(slug, [...(groups.get(slug) ?? []), w])
  }
  return groups
}

export function borderFeatures(boundaries, groups) {
  const features = (boundaries?.features ?? [])
    .filter((f) => groups.has(f.properties?.slug))
    .map((f) => ({
      type: 'Feature',
      geometry: f.geometry,
      properties: { slug: f.properties.slug, level: groups.get(f.properties.slug)[0].level },
    }))
  return { type: 'FeatureCollection', features }
}

// NIMH times are Bulgarian local time, whatever zone the visitor is in.
export function formatTime(iso, lang) {
  const at = new Date(iso)
  const part = (options) => new Intl.DateTimeFormat(lang === 'en' ? 'en-GB' : lang, { timeZone: 'Europe/Sofia', ...options }).format(at)
  return `${part({ day: 'numeric', month: 'long' })}, ${part({ hour: '2-digit', minute: '2-digit', hourCycle: 'h23' })}`
}

export function warningIcon(level, doc = document) {
  const svg = doc.createElementNS(SVG_NS, 'svg')
  svg.setAttribute('viewBox', '0 0 32 32')
  svg.setAttribute('class', `warning-icon warning-icon--${levelName(level)}`)
  svg.setAttribute('aria-hidden', 'true')
  svg.setAttribute('focusable', 'false')
  for (const [cls, d] of [
    ['warning-icon__sign', 'M16 3.5 30 28.5H2Z'],
    ['warning-icon__mark', 'M16 12v8M16 23.7v.6'],
  ]) {
    const path = doc.createElementNS(SVG_NS, 'path')
    path.setAttribute('class', cls)
    path.setAttribute('d', d)
    svg.appendChild(path)
  }
  return svg
}

// One warning as an element. textContent only: the headline and description come from the feed.
export function warningBox(w, texts, lang, { titleTag = 'p', doc = document } = {}) {
  const line = (cls, text, tag = 'p') => {
    const el = doc.createElement(tag)
    el.className = `warning__${cls}`
    el.textContent = text
    return el
  }
  const title = line('title', '', titleTag)
  const titleText = doc.createElement('span')
  titleText.textContent = warningTitle(texts, w.level)
  title.append(warningIcon(w.level, doc), titleText)

  // The other language when the feed left this one empty.
  const [words, other] = lang === 'bg' ? [w.bg, w.en] : [w.en, w.bg]
  const time = texts.time.replace('{from}', formatTime(w.onset, lang)).replace('{to}', formatTime(w.expires, lang))

  const [before, after = ''] = texts.source.replace('{sent}', formatTime(w.sent, lang)).split('{link}')
  const link = doc.createElement('a')
  link.href = texts.url
  link.textContent = 'MeteoAlarm'
  const source = line('source', before)
  source.append(link, after)

  const box = doc.createElement('div')
  box.className = `warning warning--${levelName(w.level)}`
  box.append(title, line('headline', words.headline || other.headline), line('text', words.description || other.description), line('time', time), source)
  return box
}

// Calls onChange with the warnings in force or announced, [] for "there are none", null for "not known".
// An onChange that throws or rejects is called again at the next refresh. Returns stop().
export function watchWarnings(onChange, load = () => getFresh(WARNINGS_URL, AbortSignal.timeout(REFRESH_MS / 2)), doc = document) {
  let body = null
  let bodyAt = 0
  let asking = false
  let stopped = false
  let told
  let deadline = null

  const tell = () => {
    clearTimeout(deadline)
    let list = null
    const left = bodyAt + STALE_MS - Date.now()
    if (body && left > 0) {
      const live = liveWarnings(body, serverNow())
      // An answer whose warnings have all run out since is not an all-clear.
      if (live.length || !body.warnings.length) list = live
      const ends = live.map((w) => Date.parse(w.expires) - serverNow())
      deadline = setTimeout(tell, Math.min(left, ...ends))
    }
    const key = JSON.stringify(list)
    if (key === told) return
    told = key
    const retry = () => { if (told === key) told = undefined }
    try {
      Promise.resolve(onChange(list)).catch(retry)
    } catch {
      retry()
    }
  }

  const ask = async () => {
    if (asking || stopped || doc.hidden) return
    asking = true
    try {
      const answer = await load()
      if (!Array.isArray(answer?.warnings)) throw new Error('weather warnings: no list')
      body = answer
      bodyAt = Date.now()
    } catch {
      // The last good answer stands until it is too old.
    }
    asking = false
    if (!stopped) tell()
  }

  const onVisible = () => {
    if (doc.hidden) return
    tell()
    ask()
  }
  doc.addEventListener('visibilitychange', onVisible)
  const timer = setInterval(ask, REFRESH_MS)
  ask()

  return () => {
    stopped = true
    clearTimeout(deadline)
    clearInterval(timer)
    doc.removeEventListener('visibilitychange', onVisible)
  }
}
