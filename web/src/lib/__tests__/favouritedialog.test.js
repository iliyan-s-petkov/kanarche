// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { mount, unmount, flushSync } from 'svelte'
import FavouriteDialog from '../../components/FavouriteDialog.svelte'
import { createFavouriteStore } from '../favourite.svelte.js'
import { FAVOURITE_KEY } from '../favourite.js'

const t = {
  title: 'Favourites', first: 'opens here', note: 'note', name: 'Name', name_hint: 'hint', save: 'Save',
  up: 'Up {name}', rename: 'Rename {name}', remove: 'Remove {name}', added: 'Added {name}.', removed: 'Removed {name}.',
  moved: '{name}: {n}/{total}', empty: 'empty', full: 'full', unsaved: 'unsaved',
}
let component
let favourite
let opener
let full
let onopen

function open(items, added = null) {
  const store = { [FAVOURITE_KEY]: JSON.stringify(items) }
  favourite = createFavouriteStore({ getItem: (k) => store[k] ?? null, setItem: (k, v) => { if (full) throw new Error('quota'); store[k] = v }, removeItem: (k) => { delete store[k] } })
  full = false
  onopen = vi.fn()
  component = mount(FavouriteDialog, {
    target: document.body,
    props: { favourite, t, sensorLabel: 'Sensor', closeLabel: 'Close', href: (id) => `/en/#sensor=${id}`, onopen },
  })
  opener = document.createElement('button')
  document.body.append(opener)
  component.show(opener, added)
  flushSync()
}
const $ = (s) => document.querySelector(s)
const rows = () => [...document.querySelectorAll('.fav-list li')]
const press = (name) => { $(`button[aria-label="${name}"]`).click(); flushSync() }
const names = () => [...document.querySelectorAll('.fav-list bdi')].map((b) => b.textContent)
const said = () => $('[role="status"]').textContent.trim()
const ABC = [{ id: 1, name: 'A' }, { id: 2, name: '' }, { id: 3, name: 'C' }]

beforeEach(() => {
  HTMLDialogElement.prototype.showModal = function () { this.open = true }
  HTMLDialogElement.prototype.close = function () { this.open = false; this.dispatchEvent(new Event('close')) }
})
afterEach(() => {
  unmount(component)
  document.body.replaceChildren()
})

describe('the favourites dialog', () => {
  it('lists links in order, the first marked, the sensor number under a name', () => {
    open(ABC)
    expect(names()).toEqual(['A', 'Sensor 2', 'C'])
    expect(rows().map((r) => r.querySelector('a').getAttribute('href'))).toEqual(['/en/#sensor=1', '/en/#sensor=2', '/en/#sensor=3'])
    expect(rows().map((r) => r.querySelector('small')?.textContent ?? null)).toEqual(['Sensor 1 · opens here', null, 'Sensor 3'])
    expect(rows()[0].querySelectorAll('button')).toHaveLength(2)
    expect($('input')).toBeNull()
  })

  it('opens on the name of a sensor just added and saves it', () => {
    open(ABC, 2)
    expect(said()).toBe('Added Sensor 2.')
    const input = $('input')
    expect(document.activeElement).toBe(input)
    expect(input.maxLength).toBe(30)
    input.value = '  Home '
    input.dispatchEvent(new Event('input', { bubbles: true }))
    $('form').dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }))
    flushSync()
    expect(favourite.list[1]).toEqual({ id: 2, name: 'Home' })
    expect($('input')).toBeNull()
    expect(document.activeElement.getAttribute('aria-label')).toBe('Rename Home')
  })

  it('an empty name brings the sensor number back', () => {
    open(ABC)
    press('Rename C')
    expect($('input').value).toBe('C')
    $('input').value = ' '
    $('input').dispatchEvent(new Event('input', { bubbles: true }))
    $('form').dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }))
    flushSync()
    expect(names()[2]).toBe('Sensor 3')
  })

  it('shows markup in a name as text', () => {
    const evil = '<img src=x onerror=1>'
    open([{ id: 1, name: evil }], 1)
    expect(names()).toEqual([evil])
    expect(said()).toBe(`Added ${evil}.`)
    expect($('dialog img, dialog script')).toBeNull()
  })

  it('moves up, says the place and keeps the focus on the row', () => {
    open(ABC)
    press('Up C')
    expect(names()).toEqual(['A', 'C', 'Sensor 2'])
    expect(said()).toBe('C: 2/3')
    expect(document.activeElement.getAttribute('aria-label')).toBe('Up C')
    press('Up C')
    expect(names()[0]).toBe('C')
    expect(document.activeElement).toBe(rows()[0].querySelector('a'))
  })

  it('removes at once and passes the focus to the next row, then to Close', () => {
    open(ABC)
    press('Remove A')
    expect(said()).toBe('Removed A.')
    expect(document.activeElement).toBe(rows()[0].querySelector('a'))
    press('Remove C')
    expect(document.activeElement).toBe(rows()[0].querySelector('a'))
    press('Remove Sensor 2')
    expect($('dialog').textContent).toContain('empty')
    expect(document.activeElement).toBe($('button[aria-label="Close"]'))
  })

  it('a full list says so', () => {
    open(Array.from({ length: 10 }, (_, i) => ({ id: i + 1, name: '' })), 11)
    expect(said()).toBe('full')
    expect($('input')).toBeNull()
  })

  it('says that the list is not saved', () => {
    open(ABC)
    expect(said()).toBe('')
    full = true
    press('Remove A')
    expect(said()).toContain('unsaved')
  })

  it('closes and gives the focus back, or passes it to the star when the opener is gone', () => {
    open(ABC)
    press('Close')
    expect($('dialog')).toBeNull()
    expect(document.activeElement).toBe(opener)
    component.show(opener)
    flushSync()
    opener.className = 'panel-star'
    const gone = document.createElement('button')
    component.show(gone)
    flushSync()
    press('Close')
    expect(document.activeElement).toBe(opener)
  })

  it('a link closes the dialog and names the sensor to the page', () => {
    open(ABC)
    $('.fav-list a').click()
    flushSync()
    expect($('dialog')).toBeNull()
    expect(onopen).toHaveBeenCalledExactlyOnceWith(1)
  })
})
