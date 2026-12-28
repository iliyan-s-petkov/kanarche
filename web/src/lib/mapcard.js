// The card a pin on the map opens: weather warnings and heat detections.

// Card distances in px: from the province's point, and from the map edges. The right edge leaves room for the button rail.
const GAP = 22
const EDGE = 12
const RAIL = 48

// Only one card is open on the page.
let closeOpen = () => {}

// A pin is { at, name, button, content() }: the place, the card's title, what opened it and the elements inside.
export function createCard(map, cfg, className = '') {
  const box = map.getContainer()
  const doc = box.ownerDocument
  const el = doc.createElement('div')
  el.className = `warning-card ${className}`.trim()
  el.setAttribute('role', 'dialog')
  el.tabIndex = -1
  el.hidden = true
  const head = doc.createElement('div')
  head.className = 'warning-card__head'
  const name = doc.createElement('p')
  name.className = 'warning-card__name'
  const x = doc.createElement('button')
  x.type = 'button'
  x.className = 'warning-card__close'
  x.setAttribute('aria-label', cfg.t.close)
  x.textContent = '✕'
  head.append(name, x)
  const body = doc.createElement('div')
  el.append(head, body)
  box.append(el)

  let from = null

  const place = () => {
    const at = map.project(from.at)
    const clamp = (v, max) => Math.max(EDGE, Math.min(v, max))
    const above = at.y - GAP - el.offsetHeight
    el.style.left = `${clamp(at.x - el.offsetWidth / 2, box.clientWidth - RAIL - el.offsetWidth)}px`
    el.style.top = `${clamp(above >= EDGE ? above : at.y + GAP, box.clientHeight - EDGE - el.offsetHeight)}px`
  }
  const onKey = (e) => {
    if (e.key === 'Escape' && !e.defaultPrevented) close()
  }
  const fill = () => {
    el.setAttribute('aria-label', from.name)
    name.textContent = from.name
    body.replaceChildren(...from.content())
  }
  function close() {
    if (!from) return
    const { button } = from
    const held = el.contains(doc.activeElement)
    from = null
    el.hidden = true
    button.setAttribute('aria-expanded', 'false')
    map.off('move', place)
    map.off('click', close)
    doc.removeEventListener('keydown', onKey)
    // Focus elsewhere is the visitor's own and stays there.
    if (held) (button.isConnected ? button : map.getCanvas()).focus()
  }
  x.addEventListener('click', close)

  return {
    close,
    isFor: (pin) => from === pin,
    pin: () => from,
    open(pin) {
      closeOpen()
      closeOpen = close
      from = pin
      fill()
      el.hidden = false
      el.scrollTop = 0
      place()
      pin.button.setAttribute('aria-expanded', 'true')
      map.on('move', place)
      map.on('click', close)
      doc.addEventListener('keydown', onKey)
      el.focus({ preventScroll: true })
    },
    refresh() {
      const held = el.contains(doc.activeElement)
      fill()
      place()
      if (held && !el.contains(doc.activeElement)) el.focus({ preventScroll: true })
    },
  }
}
