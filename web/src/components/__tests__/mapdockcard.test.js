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
})
