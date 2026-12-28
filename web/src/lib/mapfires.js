// The satellite heat detections: flames on the map, the card a flame opens and the lines in the layers menu.
import { getFresh } from './api.js'
import { createCard } from './mapcard.js'
import { emptyCollection } from './mapfeatures.js'
import { readThemeVar } from './mappollen.js'

export const FIRES_SOURCE_ID = 'kanarche-fires'
export const FIRES_LAYER_ID = 'kanarche-fires'
export const REFRESH_MS = 10 * 60 * 1000
const FIRE_IMAGE_ID = 'kanarche-fire'
const STATIC_IMAGE_ID = 'kanarche-fire-static'

// Half of the 44 px target around a flame, and how far the pointer may slip and still click (MapLibre's own limit).
const HIT_PX = 22
const SLIP_PX = 3

const FLAME = 'M24 3C30 14 42 20 40 31C39 41 32 45 24 45C16 45 8 40 8 31C8 23 15 20 17 13C22 17 23 20 23 23C27 18 27 10 24 3Z'

function flameImage(fill) {
  const canvas = document.createElement('canvas')
  canvas.width = canvas.height = 48
  const g = canvas.getContext('2d')
  const flame = new Path2D(FLAME)
  for (const [width, colour] of [[6, 'white'], [2.5, readThemeVar('--weather-ink').trim()]]) {
    g.lineWidth = width
    g.strokeStyle = colour
    g.stroke(flame)
  }
  g.fillStyle = fill
  g.fill(flame)
  return g.getImageData(0, 0, 48, 48)
}

// API rows as pins for the card. Throws on a row it cannot read, so a broken answer is never "no fires".
function pinReader(cfg, button) {
  const t = cfg.t.fires
  const lang = cfg.lang === 'en' ? 'en-GB' : cfg.lang
  const part = (locale, options) => new Intl.DateTimeFormat(locale, { timeZone: 'Europe/Sofia', ...options })
  const day = part(lang, { day: '2-digit', month: cfg.lang === 'en' ? 'short' : '2-digit', year: 'numeric' })
  // The Bulgarian clock would add its own word for the hour.
  const clock = part('en-GB', { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' })
  const number = new Intl.NumberFormat(lang, { maximumFractionDigits: 2 })
  return (row) => {
    if (!Number.isFinite(row.lat) || !Number.isFinite(row.lon)) throw new Error('fires: a row without a place')
    const at = new Date(row.detected)
    const detected = t.detected.replace('{time}', `${day.format(at)}, ${clock.format(at)}`)
    const lines = [
      ['', detected],
      ['', t.satellite.replace('{name}', () => row.satellite)],
      ['', t.confidence.replace('{level}', () => t.levels[row.confidence] ?? row.confidence)],
      ['', t.power.replace('{value}', number.format(row.frp))],
      ...(row.static ? [['warning__headline', t.static]] : []),
      ['warning__headline', t.notConfirmed],
      ['warning__source', t.source],
    ]
    return {
      key: JSON.stringify(row),
      at: [row.lon, row.lat],
      static: row.static === true,
      name: t.title,
      label: `${t.title}, ${detected}`,
      button,
      content() {
        const box = document.createElement('div')
        box.className = 'warning'
        box.append(...lines.map(([cls, text]) => {
          const p = document.createElement('p')
          p.className = cls
          p.textContent = text
          return p
        }))
        return [box]
      },
    }
  }
}

// say(...lines) writes under the layers menu. set(on) returns the state asked for: a failure is not a reason to untick.
// Marker comes from the map chunk: an import here would move MapLibre into a chunk of its own.
export function createFires(map, state, cfg, say, Marker, {
  load = () => getFresh('/api/v1/fires', AbortSignal.timeout(60_000)), image = flameImage,
} = {}) {
  const t = cfg.t.fires
  const canvas = map.getCanvas()
  const card = createCard(map, cfg, 'fire-card')

  // The flames are on the canvas, so one button stands in for them on the keyboard. The arrows move it between flames.
  const button = document.createElement('button')
  button.type = 'button'
  button.className = 'fire-pin'
  button.setAttribute('aria-haspopup', 'dialog')
  button.setAttribute('aria-expanded', 'false')
  const marker = new Marker({ element: button })
  const readPin = pinReader(cfg, button)

  let pins = []
  let chosen = null
  let timer = null
  let turn = 0

  map.addImage(FIRE_IMAGE_ID, image(readThemeVar('--fire').trim()), { pixelRatio: 2 })
  map.addImage(STATIC_IMAGE_ID, image(readThemeVar('--fire-static').trim()), { pixelRatio: 2 })
  map.addSource(FIRES_SOURCE_ID, { type: 'geojson', data: emptyCollection() })
  map.addLayer({
    id: FIRES_LAYER_ID,
    type: 'symbol',
    source: FIRES_SOURCE_ID,
    layout: {
      'icon-image': ['case', ['get', 'static'], STATIC_IMAGE_ID, FIRE_IMAGE_ID],
      'icon-size': map.getContainer().clientWidth < 600 ? 0.8 : 1,
      'icon-allow-overlap': true,
      'icon-ignore-placement': true,
      // An industrial spot never covers another flame.
      'symbol-sort-key': ['case', ['get', 'static'], 0, 1],
    },
  })

  // The detections are of the last 24 hours, so a replayed hour shows none of them.
  const shown = () => (state.replayOpen ? [] : pins)
  const inView = () => {
    const { clientWidth, clientHeight } = map.getContainer()
    return shown().filter((pin) => {
      const { x, y } = map.project(pin.at)
      return x >= 0 && y >= 0 && x <= clientWidth && y <= clientHeight
    })
  }

  const choose = (pin) => {
    chosen = pin
    if (!pin) {
      marker.remove()
      return
    }
    button.setAttribute('aria-label', pin.label)
    marker.setLngLat(pin.at)
    if (!button.isConnected) marker.addTo(map)
  }
  // A button outside the map would scroll the page to it on focus. While a card is open the button stays with its flame.
  const placeButton = () => {
    const list = inView()
    const wanted = card.pin() ?? chosen
    choose(list.includes(wanted) ? wanted : (!card.pin() && list[0]) || null)
  }
  const draw = () => {
    if (card.pin() && !shown().includes(card.pin())) card.close()
    map.getSource(FIRES_SOURCE_ID).setData({
      type: 'FeatureCollection',
      features: shown().map((pin) => ({
        type: 'Feature', geometry: { type: 'Point', coordinates: pin.at }, properties: { static: pin.static },
      })),
    })
    placeButton()
  }
  const toggle = (pin) => {
    choose(pin)
    if (card.isFor(pin)) card.close()
    else card.open(pin)
  }

  button.addEventListener('click', (e) => {
    e.stopPropagation()
    toggle(chosen)
  })
  button.addEventListener('keydown', (e) => {
    const step = { ArrowRight: 1, ArrowDown: 1, ArrowLeft: -1, ArrowUp: -1 }[e.key]
    if (!step) return
    // The arrows would pan the map.
    e.preventDefault()
    e.stopPropagation()
    const list = inView()
    choose(list[list.indexOf(chosen) + step] ?? chosen)
  })

  // Taken before MapLibre sees the click, so the cell, sensor or province under the flame does not open.
  const box = map.getCanvasContainer()
  let down = null
  box.addEventListener('mousedown', (e) => { down = e }, true)
  box.addEventListener('click', (e) => {
    if (e.target !== canvas) return
    if (down && Math.hypot(e.clientX - down.clientX, e.clientY - down.clientY) > SLIP_PX) return
    const frame = canvas.getBoundingClientRect()
    let nearest = null
    let least = HIT_PX
    for (const pin of shown()) {
      const at = map.project(pin.at)
      const far = Math.hypot(e.clientX - frame.left - at.x, e.clientY - frame.top - at.y)
      if (far > least) continue
      nearest = pin
      least = far
    }
    if (!nearest) return
    e.stopPropagation()
    toggle(nearest)
  }, true)
  map.on('mouseenter', FIRES_LAYER_ID, () => { canvas.style.cursor = 'pointer' })
  map.on('mouseleave', FIRES_LAYER_ID, () => { canvas.style.cursor = '' })
  map.on('moveend', placeButton)
  state.onReplay = draw

  const ask = async () => {
    if (document.hidden) return
    const mine = ++turn
    let next = null
    try {
      const body = await load()
      if (!Array.isArray(body?.fires)) throw new Error('fires: no list')
      const held = new Map(pins.map((pin) => [pin.key, pin]))
      // West to east, the order the arrow keys follow. A detection already drawn keeps its pin, and with it an open card.
      next = body.fires.map(readPin).map((pin) => held.get(pin.key) ?? pin).sort((a, b) => a.at[0] - b.at[0])
    } catch (err) {
      console.warn('fires unavailable:', err)
    }
    if (mine !== turn) return
    pins = next ?? []
    draw()
    if (!next) say(t.unavailable)
    else if (!next.length) say(t.none, t.note)
    else say(t.note)
  }

  return {
    set(on) {
      if (on && timer === null) {
        timer = setInterval(ask, REFRESH_MS)
        document.addEventListener('visibilitychange', ask)
        ask()
      }
      if (!on && timer !== null) {
        clearInterval(timer)
        timer = null
        document.removeEventListener('visibilitychange', ask)
        turn++
        pins = []
        draw()
        say()
      }
      return on
    },
  }
}
