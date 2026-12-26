// @vitest-environment jsdom
import { describe, it, expect, vi, afterEach } from 'vitest'
import { flushSync, mount, unmount } from 'svelte'
import ComparePicker from '../ComparePicker.svelte'

let component, target
afterEach(() => { unmount(component); target.remove() })

function render(extra) {
  target = document.createElement('div')
  document.body.appendChild(target)
  const props = { rows: () => [{ id: 5, label: 'Sensor 5 · 0.8 km' }], onpick: vi.fn(), label: 'Add a sensor', legend: 'Nearest', hint: 'Choose', id: 'x', ...extra }
  component = mount(ComparePicker, { target, props })
  return props
}
const button = () => target.querySelector('.compare-add')
const press = (el) => { el.click(); flushSync() }

describe('ComparePicker.svelte', () => {
  it('reads the list only once it opens', () => {
    const rows = vi.fn(() => [])
    render({ rows })
    expect(rows).not.toHaveBeenCalled()
    press(button())
    expect(rows).toHaveBeenCalled()
    expect(button().getAttribute('aria-expanded')).toBe('true')
  })

  it('hands over the picked sensor, closes and gives the focus back', () => {
    const { onpick } = render()
    press(button())
    press(target.querySelector('.compare-row'))
    expect(onpick).toHaveBeenCalledWith(5)
    expect(target.querySelector('.colmenu__panel').hidden).toBe(true)
    expect(document.activeElement).toBe(button())
  })

  it('says what to do when no sensor is near', () => {
    render({ rows: () => [] })
    press(button())
    expect(target.querySelector('.colmenu__panel .compare-hint').textContent).toBe('Choose')
  })
})
