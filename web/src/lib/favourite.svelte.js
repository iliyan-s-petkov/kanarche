// The starred sensors as shared reactive state, so every star on the page agrees.
import { safeStorage } from './storage.js'
import { FAVOURITE_KEY, FAVOURITE_LIMIT, cleanName, readFavourites, writeFavourites } from './favourite.js'

export function createFavouriteStore(storage = safeStorage()) {
  let list = $state.raw(readFavourites(storage))
  // False after a failed write; the list in memory is then the only full copy.
  let saved = $state(true)
  let opener = null
  const listeners = new Set()

  function publish(next) {
    list = next
    for (const fn of listeners) fn()
  }

  // `edit` gets the stored list, so a change made in another tab is not lost.
  function change(edit) {
    const next = edit(saved ? readFavourites(storage) : list)
    saved = writeFavourites(next, storage)
    publish(next)
  }

  globalThis.addEventListener?.('storage', (e) => {
    if (saved && (e.key === FAVOURITE_KEY || e.key === null)) publish(readFavourites(storage))
  })

  return {
    get list() { return list },
    get saved() { return saved },
    get full() { return list.length >= FAVOURITE_LIMIT },
    has: (id) => list.some((f) => f.id === id),
    // Returns whether the sensor was added: not when it is there already or the list is full.
    add(id, name) {
      let added = false
      change((now) => {
        added = now.length < FAVOURITE_LIMIT && !now.some((f) => f.id === id)
        return added ? [...now, { id, name: cleanName(name) }] : now
      })
      return added
    },
    rename: (id, name) => change((now) => now.map((f) => (f.id === id ? { id, name: cleanName(name) } : f))),
    remove: (id) => change((now) => now.filter((f) => f.id !== id)),
    moveUp: (id) => change((now) => {
      const i = now.findIndex((f) => f.id === id)
      return i < 1 ? now : now.with(i, now[i - 1]).with(i - 1, now[i])
    }),
    // For plain .js callers, which cannot use an effect.
    onChange(fn) {
      listeners.add(fn)
      return () => listeners.delete(fn)
    },
    // The list belongs to the panel island, and the map's button opens it from here.
    get canOpen() { return opener !== null },
    setOpener(show) {
      opener = show
      publish(list)
    },
    open: (from) => opener?.(from),
  }
}

let shared = null
export function getFavourite() {
  if (shared === null) shared = createFavouriteStore()
  return shared
}

export function resetFavouriteForTests() {
  shared = null
}
