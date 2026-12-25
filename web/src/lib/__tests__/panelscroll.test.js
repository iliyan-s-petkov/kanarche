import { describe, it, expect, vi } from 'vitest'
import { createPanelScroll } from '../panelscroll.js'

function env({ phone = true, panelTop = 917, scrollY = 0, full = false, reduce = false, narrow = false, wide = false, docked = false, dockTop = null } = {}) {
  const win = {
    scrollY, innerHeight: 873,
    matchMedia: (q) => ({
      matches: q.includes('min-width: 1024px') ? wide
        : q.includes('hover: none') || q.includes('max-width: 1023px') ? (phone || narrow) : q.includes('reduced-motion') ? reduce : false,
    }),
    scrollTo: vi.fn(), scrollBy: vi.fn(),
  }
  // The sticky masthead ends at 48px; dockTop is where the map dock's top edge sits.
  const rect = { '.masthead': { top: 0, bottom: 48 }, '.map-dock': { top: dockTop, bottom: (dockTop ?? 0) + 338 } }
  const ownerDocument = { body: {}, activeElement: {}, querySelector: (sel) => (sel === '.map-dock' && dockTop === null ? null : rect[sel] && { getBoundingClientRect: () => rect[sel] }) }
  const panel = {
    getBoundingClientRect: () => ({ top: panelTop }), scrollIntoView: vi.fn(), focus: vi.fn(),
    ownerDocument,
    closest: (sel) => (docked && sel === '.place-host--docked' ? {} : null),
  }
  const e = { win, panel, isFull: () => e.full, full }
  return e
}

describe('panel scroll', () => {
  it('scrolls a below-the-fold panel into view on a user open', () => {
    const e = env(); const s = createPanelScroll(e)
    s.opened({ initial: false })
    expect(e.panel.scrollIntoView).toHaveBeenCalledWith({ behavior: 'smooth', block: 'start' })
    expect(e.panel.focus).toHaveBeenCalledWith({ preventScroll: true })
  })
  it('scrolls on a narrow non-touch window too, where the card is not docked', () => {
    const e = env({ phone: false, narrow: true }); const s = createPanelScroll(e)
    s.opened({ initial: false })
    expect(e.panel.scrollIntoView).toHaveBeenCalled()
  })
  it('scrolls a panel that sits above the viewport', () => {
    const e = env({ panelTop: -400 }); const s = createPanelScroll(e)
    s.opened({ initial: false })
    expect(e.panel.scrollIntoView).toHaveBeenCalled()
  })
  it('accepts the panel as a getter, since the section only exists while open', () => {
    const e = env(); const el = e.panel
    const s = createPanelScroll({ ...e, panel: () => el })
    s.opened({ initial: false })
    expect(el.scrollIntoView).toHaveBeenCalled()
  })
  it('does not scroll on the initial deep-link load', () => {
    const e = env(); const s = createPanelScroll(e)
    s.opened({ initial: true })
    expect(e.panel.scrollIntoView).not.toHaveBeenCalled()
  })
  it('does not scroll when the panel is already on screen', () => {
    const e = env({ panelTop: 300 }); const s = createPanelScroll(e)
    s.opened({ initial: false })
    expect(e.panel.scrollIntoView).not.toHaveBeenCalled()
  })
  // Escape closes the card only from inside it.
  it('focuses a panel that is already on screen, and hands focus back without scrolling', () => {
    const e = env({ panelTop: 300 }); const s = createPanelScroll(e)
    s.opened({ initial: false })
    expect(e.panel.focus).toHaveBeenCalledWith({ preventScroll: true })
    expect(s.closed()).toBe(true)
    expect(e.win.scrollTo).not.toHaveBeenCalled()
    expect(s.closed()).toBe(false)
  })
  it('leaves focus alone when a saved sensor opens on load and nothing is focused', () => {
    const e = env({ panelTop: 300 }); const s = createPanelScroll(e)
    e.panel.ownerDocument.activeElement = e.panel.ownerDocument.body
    s.opened({ initial: false })
    expect(e.panel.focus).not.toHaveBeenCalled()
    expect(s.closed()).toBe(false)
  })
  it('leaves focus alone on the initial deep-link load', () => {
    const e = env({ panelTop: 300 }); const s = createPanelScroll(e)
    s.opened({ initial: true })
    expect(e.panel.focus).not.toHaveBeenCalled()
    expect(s.closed()).toBe(false)
  })
  it('does nothing on desktop or in fullscreen', () => {
    for (const e of [env({ phone: false }), env({ full: true })]) {
      createPanelScroll(e).opened({ initial: false })
      expect(e.panel.scrollIntoView).not.toHaveBeenCalled()
    }
  })
  // A touch tablet from 1024px on the home page: the sensor is in the map's panel and the section is hidden.
  it('does not scroll to a section the home page hides behind the map panel', () => {
    const e = env({ wide: true, docked: true }); const s = createPanelScroll(e)
    s.opened({ initial: false })
    expect(e.panel.scrollIntoView).not.toHaveBeenCalled()
    expect(s.closed()).toBe(false)
  })
  // Desktop: a sensor opened from the nearby list below a half-scrolled map leaves the dock's header under the masthead.
  it('brings a docked card clipped by the masthead back under it', () => {
    const e = env({ phone: false, wide: true, docked: true, dockTop: -22 }); const s = createPanelScroll(e)
    s.opened({ initial: false })
    expect(e.win.scrollBy).toHaveBeenCalledWith({ top: -22 - 48 - 8, behavior: 'smooth' })
    expect(e.panel.scrollIntoView).not.toHaveBeenCalled()
  })
  it('returns to the remembered position after revealing a docked card', () => {
    const e = env({ phone: false, wide: true, docked: true, dockTop: -22, scrollY: 476 }); const s = createPanelScroll(e)
    s.opened({ initial: false })
    expect(s.closed()).toBe(true)
    expect(e.win.scrollTo).toHaveBeenCalledWith({ top: 476, behavior: 'smooth' })
  })
  it('leaves a docked card that clears the masthead where it is', () => {
    const e = env({ phone: false, wide: true, docked: true, dockTop: 200 }); const s = createPanelScroll(e)
    s.opened({ initial: false })
    expect(e.win.scrollBy).not.toHaveBeenCalled()
    expect(s.closed()).toBe(false)
  })
  it('still scrolls on a wide touch screen where the section is shown', () => {
    const e = env({ wide: true }); const s = createPanelScroll(e)
    s.opened({ initial: false })
    expect(e.panel.scrollIntoView).toHaveBeenCalled()
  })
  it('uses an instant scroll under reduced motion', () => {
    const e = env({ reduce: true }); const s = createPanelScroll(e)
    s.opened({ initial: false }); e.win.scrollY = 700
    s.closed()
    expect(e.panel.scrollIntoView).toHaveBeenCalledWith({ behavior: 'auto', block: 'start' })
    expect(e.win.scrollTo).toHaveBeenCalledWith({ top: 0, behavior: 'auto' })
  })
  it('returns to the remembered position on close after an auto-scroll', () => {
    const e = env({ scrollY: 120 }); const s = createPanelScroll(e)
    s.opened({ initial: false }); e.win.scrollY = 700
    expect(s.closed()).toBe(true)
    expect(e.win.scrollTo).toHaveBeenCalledWith({ top: 120, behavior: 'smooth' })
  })
  it('keeps the first position across a second open', () => {
    const e = env({ scrollY: 0 }); const s = createPanelScroll(e)
    s.opened({ initial: false }); e.win.scrollY = 700
    s.opened({ initial: false })
    s.closed()
    expect(e.win.scrollTo).toHaveBeenCalledWith({ top: 0, behavior: 'smooth' })
  })
  it('does not move the page on close when it did not auto-scroll', () => {
    const e = env({ panelTop: 300 }); const s = createPanelScroll(e)
    s.opened({ initial: false })
    expect(s.closed()).toBe(true)
    expect(e.win.scrollTo).not.toHaveBeenCalled()
  })
  it('forgets the position once used', () => {
    const e = env(); const s = createPanelScroll(e)
    s.opened({ initial: false }); s.closed(); s.closed()
    expect(e.win.scrollTo).toHaveBeenCalledTimes(1)
  })
  it('does not scroll back while fullscreen', () => {
    const e = env(); const s = createPanelScroll(e)
    s.opened({ initial: false }); e.full = true
    expect(s.closed()).toBe(false)
    expect(e.win.scrollTo).not.toHaveBeenCalled()
  })
})
