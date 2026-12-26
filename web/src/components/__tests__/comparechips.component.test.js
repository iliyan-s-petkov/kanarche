// @vitest-environment jsdom
import { describe, it, expect, afterEach, beforeEach } from 'vitest'
import { flushSync, mount, tick, unmount } from 'svelte'
import CompareChips from '../CompareChips.svelte'
import { createCompare } from '../../lib/compare.svelte.js'
import { createFreshness } from '../../lib/freshness.svelte.js'
import { createPanelLink } from '../../lib/panellink.svelte.js'
import { setSensors } from '../../lib/sensors.svelte.js'
import { createViewState } from '../../lib/viewstate.svelte.js'

const BODY = {
  sensors: {
    id: [10, 20, 30, 40], station: [10, 20, 30, 40],
    P2: [6.7, 2, 3, null], temperature: [null, null, null, 9],
    measures: [['P2'], ['P2'], ['P2'], ['temperature']],
    lon: [1, 2, 3, 4], lat: [1, 2, 3, 4], station_name: ['', '', 'Pavlovo', ''],
  },
}
const labels = { sensor: 'Sensor', end: 'End', hint: 'Choose', remove: 'Remove sensor {id}', noData: 'No data' }
const colours = ['rgb(37, 99, 235)', 'rgb(190, 90, 6)', 'rgb(8, 125, 150)', 'rgb(162, 28, 175)']

let component, card, vs, freshness, compare, link
beforeEach(() => setSensors(BODY, 'sofia'))
afterEach(() => {
  unmount(component)
  card.remove()
  compare.destroy()
  vs.destroy()
  freshness.destroy()
  setSensors(null)
})

function render(hash) {
  history.replaceState(null, '', `/${hash}`)
  vs = createViewState({ metrics: ['P2', 'temperature'], defaultMetric: 'P2' })
  freshness = createFreshness({ now: () => 0 })
  compare = createCompare({ vs, fetchJSON: async () => ({}), freshness })
  link = createPanelLink()
  link.metrics = ['P2']
  card = document.createElement('div')
  card.className = 'map-dock'
  card.innerHTML = '<button class="compare-add"></button><button class="compare-start"></button><div></div>'
  document.body.appendChild(card)
  component = mount(CompareChips, { target: card.lastElementChild, props: { compare, link, labels, colours } })
  flushSync()
}
const chips = () => [...card.querySelectorAll('.compare-chip')]
const words = () => chips().map((c) => c.textContent.replace(/\s+/g, ' ').trim())
const removers = () => [...card.querySelectorAll('.compare-chip__remove')]
const press = async (el) => { el.click(); await tick(); await tick() }

describe('CompareChips.svelte', () => {
  it('names every sensor with its value, and lets all but the open one be removed', () => {
    render('#sensor=10&compare=20,30')
    expect(words()).toEqual(['Sensor 10 6.7', 'Sensor 20 2', 'Pavlovo 3'])
    expect(chips()[0].querySelector('button')).toBeNull()
    expect(removers().map((b) => b.getAttribute('aria-label'))).toEqual(['Remove sensor 20', 'Remove sensor Pavlovo'])
  })

  it('shows the hint while the open sensor is alone, and goes to numbers only from the third', () => {
    render('#sensor=10&compare=20')
    const many = () => card.querySelector('.compare').classList.contains('compare--many')
    expect(card.querySelector('.compare-hint')).toBeNull()
    expect(many()).toBe(false)
    vs.setCompare([20, 30])
    flushSync()
    expect(many()).toBe(true)
    compare.remove(20)
    compare.remove(30)
    flushSync()
    expect(card.querySelector('.compare-hint').textContent).toBe('Choose')
  })

  it('says so when a sensor does not measure the metric or has no reading in the period', () => {
    render('#sensor=10&compare=20,40')
    expect(words()).toEqual(['Sensor 10 6.7', 'Sensor 20 2', 'Sensor 40 No data'])
    link.filled = { 10: true, 20: false }
    flushSync()
    expect(words()[1]).toBe('Sensor 20 No data')
  })

  it('leaves the other colours alone when one sensor goes', async () => {
    render('#sensor=10&compare=20,30,40')
    const strokes = () => chips().map((c) => c.querySelector('line').getAttribute('stroke'))
    expect(strokes()).toEqual(colours)
    await press(removers()[0])
    expect(strokes()).toEqual([colours[0], colours[2], colours[3]])
  })

  it('keeps the focus in the card after a removal and after the end', async () => {
    render('#sensor=10&compare=20,30')
    await press(removers()[0])
    expect(document.activeElement).toBe(removers()[0])
    await press(removers()[0])
    expect(document.activeElement.className).toBe('compare-add')
    await press(card.querySelector('.compare__end'))
    expect(compare.active).toBe(false)
    expect(document.activeElement.className).toBe('compare-start')
  })
})
