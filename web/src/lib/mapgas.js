// The note saying why a gas map is almost empty. On the frame, not the shell, so full screen keeps it.
import { GAS_NOTE_STATE } from './mapgas-lazy.js'
import { readState, writeState } from './maplayers.js'

export function createGasNote(map, cfg) {
  const el = document.createElement('div')
  el.className = 'map-gas-note'
  const text = document.createElement('p')
  text.setAttribute('role', 'status')
  text.textContent = cfg.t.gasNote
  const close = document.createElement('button')
  close.type = 'button'
  close.className = 'map-gas-note__close'
  close.setAttribute('aria-label', cfg.t.close)
  close.textContent = '×'
  close.addEventListener('click', () => {
    el.hidden = true
    writeState({ ...readState(), [GAS_NOTE_STATE]: false })
    // The focused button is gone; leave a keyboard reader on the map.
    map.getCanvas().focus()
  })
  el.append(text, close)
  map.getContainer().appendChild(el)
  return { set(on) { el.hidden = !on } }
}
