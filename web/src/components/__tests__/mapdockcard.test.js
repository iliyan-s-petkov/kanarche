// @vitest-environment jsdom
import { describe, it, expect, afterEach } from 'vitest'
import { mount, unmount } from 'svelte'
import MapDockCard from '../MapDockCard.svelte'
import { createPanelLink } from '../../lib/panellink.svelte.js'

describe('MapDockCard', () => {
  let component
  afterEach(() => unmount(component))

  const title = (who) => {
    const target = document.createElement('div')
    const card = { title: 'Sensor 42', who, rows: [], noValue: '', link: createPanelLink(), detailsLabel: '' }
    component = mount(MapDockCard, { target, props: { card, titleId: 't', ui: { folded: false } } })
    return target.querySelector('.map-dock__title')
  }

  it('puts the WHO badge after the sensor name', () => {
    expect(title('1.5× WHO over 24 h').querySelector('.who-pill').textContent).toBe('1.5× WHO over 24 h')
  })

  it('shows none without one', () => {
    expect(title('').querySelector('.who-pill')).toBeNull()
  })

  it('shows the compared sensors in its title row, folded or not', () => {
    const link = createPanelLink()
    link.metrics = ['P2']
    const station = (id, slot) => ({ id, key: id, slot, name: '', values: { P2: id }, sources: { P2: id }, known: true })
    const chartProps = {
      compare: { active: true, stations: [station(1, 0), station(2, 1)] }, link,
      compareLabels: { sensor: 'Sensor', remove: 'Remove {id}', noData: '', end: 'End', hint: '' }, compareColours: ['rgb(1, 2, 3)', 'rgb(4, 5, 6)'],
    }
    const target = document.createElement('div')
    const card = { title: 'Sensor 1', rows: [], noValue: '', link, detailsLabel: '', chartProps }
    component = mount(MapDockCard, { target, props: { card, titleId: 't', ui: { folded: true } } })
    expect(target.querySelectorAll('.map-dock__head .compare-chip')).toHaveLength(2)
  })
})
