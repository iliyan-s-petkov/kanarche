// @vitest-environment jsdom
import { describe, it, expect, vi } from 'vitest'
import { createFavouriteStore } from '../favourite.svelte.js'
import { FAVOURITE_KEY } from '../favourite.js'

const memory = (initial = {}) => {
  const store = { ...initial }
  return {
    full: false,
    getItem: (k) => (k in store ? store[k] : null),
    setItem(k, v) {
      if (this.full) throw new DOMException('full', 'QuotaExceededError')
      store[k] = v
    },
    removeItem: (k) => { delete store[k] },
    raw: (k) => store[k],
  }
}
const list = (...ids) => JSON.stringify(ids.map((id) => ({ id, name: '' })))
const ids = (fav) => fav.list.map((f) => f.id)

describe('createFavouriteStore', () => {
  it('keeps the single number of earlier versions and rewrites it at the next change', () => {
    const s = memory({ [FAVOURITE_KEY]: '101' })
    const fav = createFavouriteStore(s)
    expect(fav.list).toEqual([{ id: 101, name: '' }])
    expect(s.raw(FAVOURITE_KEY)).toBe('101')
    fav.add(102, 'Павлово')
    expect(s.raw(FAVOURITE_KEY)).toBe('[{"id":101,"name":""},{"id":102,"name":"Павлово"}]')
  })

  it('adds last, once, and removes', () => {
    const s = memory()
    const fav = createFavouriteStore(s)
    expect(fav.add(101)).toBe(true)
    expect(fav.add(102)).toBe(true)
    expect(fav.add(101)).toBe(false)
    expect(ids(fav)).toEqual([101, 102])
    expect(fav.has(101)).toBe(true)
    fav.remove(101)
    expect(fav.has(101)).toBe(false)
    fav.remove(102)
    expect(s.raw(FAVOURITE_KEY)).toBeUndefined()
  })

  it('refuses the eleventh', () => {
    const s = memory({ [FAVOURITE_KEY]: list(1, 2, 3, 4, 5, 6, 7, 8, 9) })
    const fav = createFavouriteStore(s)
    expect(fav.full).toBe(false)
    expect(fav.add(10)).toBe(true)
    expect(fav.full).toBe(true)
    expect(fav.add(11)).toBe(false)
    expect(ids(fav)).toEqual([1, 2, 3, 4, 5, 6, 7, 8, 9, 10])
    expect(JSON.parse(s.raw(FAVOURITE_KEY))).toHaveLength(10)
  })

  it('renames with a cleaned name and moves up by one', () => {
    const s = memory({ [FAVOURITE_KEY]: list(1, 2, 3) })
    const fav = createFavouriteStore(s)
    fav.rename(3, '  у  дома ')
    fav.moveUp(3)
    fav.moveUp(1)
    expect(fav.list).toEqual([{ id: 1, name: '' }, { id: 3, name: 'у дома' }, { id: 2, name: '' }])
    fav.moveUp(1)
    expect(ids(fav)).toEqual([1, 3, 2])
    expect(JSON.parse(s.raw(FAVOURITE_KEY))).toEqual(fav.list)
  })

  it('builds each change on what another tab stored', () => {
    const s = memory({ [FAVOURITE_KEY]: list(1) })
    const fav = createFavouriteStore(s)
    s.setItem(FAVOURITE_KEY, list(1, 2))
    fav.add(3)
    expect(ids(fav)).toEqual([1, 2, 3])
  })

  it('follows a change in another tab', () => {
    const s = memory({ [FAVOURITE_KEY]: list(1) })
    const fav = createFavouriteStore(s)
    const seen = vi.fn()
    fav.onChange(seen)
    s.setItem(FAVOURITE_KEY, list(2))
    window.dispatchEvent(new StorageEvent('storage', { key: 'other' }))
    expect(ids(fav)).toEqual([1])
    window.dispatchEvent(new StorageEvent('storage', { key: FAVOURITE_KEY }))
    expect(ids(fav)).toEqual([2])
    expect(seen).toHaveBeenCalledOnce()
  })

  it('keeps the list in memory when a write fails, and stores it when one works again', () => {
    const s = memory({ [FAVOURITE_KEY]: list(1) })
    const fav = createFavouriteStore(s)
    s.full = true
    fav.add(2)
    expect(fav.saved).toBe(false)
    fav.add(3)
    expect(ids(fav)).toEqual([1, 2, 3])
    expect(s.raw(FAVOURITE_KEY)).toBe(list(1))
    s.full = false
    fav.moveUp(3)
    expect(fav.saved).toBe(true)
    expect(s.raw(FAVOURITE_KEY)).toBe(list(1, 3, 2))
  })

  it('works in memory when storage is blocked', () => {
    const fav = createFavouriteStore(null)
    fav.add(7)
    fav.add(8)
    expect(ids(fav)).toEqual([7, 8])
    expect(fav.saved).toBe(false)
  })

  it('tells a listener about each change until it leaves, and opens the list once there is one', () => {
    const fav = createFavouriteStore(memory())
    const seen = vi.fn()
    const off = fav.onChange(seen)
    expect(fav.canOpen).toBe(false)
    const show = vi.fn()
    fav.setOpener(show)
    expect(fav.canOpen).toBe(true)
    fav.open('button')
    expect(show).toHaveBeenCalledExactlyOnceWith('button')
    fav.add(1)
    expect(seen).toHaveBeenCalledTimes(2)
    off()
    fav.remove(1)
    expect(seen).toHaveBeenCalledTimes(2)
  })
})
