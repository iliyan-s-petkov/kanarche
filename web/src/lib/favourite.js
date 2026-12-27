// The visitor's starred sensors: ids and the names given to them, never a location.
import { safeStorage } from './storage.js'
import { resolveOpeningView } from './lastview.js'
import { openDeepLinkedSensor } from './placement.js'
import { getJSON } from './api.js'

export const FAVOURITE_KEY = 'kanarche:favourite-sensor'
export const FAVOURITE_LIMIT = 10
export const NAME_LIMIT = 30

// One line of plain text: no control or direction characters, cut between whole characters.
export function cleanName(name) {
  if (typeof name !== 'string') return ''
  const line = name.replace(/[\u061C\u200B\u200E\u200F\u202A-\u202E\u2066-\u2069]/g, '').replace(/[\s\p{Cc}]+/gu, ' ').trim()
  return [...line].slice(0, NAME_LIMIT).join('').trim()
}

// Earlier versions stored one bare number, which reads as one unnamed favourite.
export function parseFavourites(raw) {
  let value
  try {
    value = JSON.parse(raw)
  } catch {
    return []
  }
  const items = typeof value === 'number' ? [{ id: value }] : Array.isArray(value) ? value : []
  const byId = new Map()
  for (const item of items) {
    const id = item?.id
    if (Number.isSafeInteger(id) && id > 0 && !byId.has(id)) byId.set(id, { id, name: cleanName(item.name) })
  }
  return [...byId.values()].slice(0, FAVOURITE_LIMIT)
}

export function readFavourites(storage = safeStorage()) {
  try {
    return parseFavourites(storage?.getItem(FAVOURITE_KEY))
  } catch {
    return []
  }
}

// Returns whether the browser kept the list.
export function writeFavourites(list, storage = safeStorage()) {
  if (!storage) return false
  try {
    if (list.length) storage.setItem(FAVOURITE_KEY, JSON.stringify(list.map(({ id, name }) => ({ id, name }))))
    else storage.removeItem(FAVOURITE_KEY)
    return true
  } catch {
    return false
  }
}

// Opens the home map on the first favourite exactly as a #sensor=<id> link would.
// Returns false, leaving the key alone, when the sensor is unknown or not applicable.
export async function openFavouriteSensor(map, state, cfg, chrome, vs, {
  hash = globalThis.location?.hash,
  search = globalThis.location?.search,
  storage = safeStorage(),
  open = openDeepLinkedSensor,
  fetchJSON = getJSON,
} = {}) {
  if (!cfg.rememberView) return false
  const { source, sensorId } = resolveOpeningView({ hash, search, saved: null, favourite: readFavourites(storage)[0]?.id ?? null })
  if (source !== 'favourite') return false
  let moved = false
  try {
    moved = await open(map, state, cfg, chrome, { sensorId }, fetchJSON, { paint: false })
  } catch {
    return false
  }
  if (!moved) return false
  vs.openSensor(sensorId)
  return true
}
