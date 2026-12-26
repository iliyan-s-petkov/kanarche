// Which sensors stand next to the open one on its chart. The ids live in the URL hash (viewstate),
// so this store only adds the mode, a colour slot per line and what each station is and reads.
import { getJSON } from './api.js'
import { getFreshness } from './freshness.svelte.js'
import { findSensor } from './sensors.svelte.js'
import { COMPARE_MAX } from './viewstate.js'

export function createCompare({ vs, embed = false, fetchJSON = getJSON, freshness = getFreshness() }) {
  // The open sensor the reader pressed "compare" on. Needed only while no other sensor is chosen yet.
  let startedFor = $state(null)
  // Stations outside the loaded area, by the id they were asked for.
  let located = $state.raw(new Map())

  const active = $derived(
    !embed && vs.sensorId !== null && (startedFor === vs.sensorId || vs.compareIds.length > 0),
  )

  function stationOf(id) {
    const found = findSensor(id)
    if (!found) return located.get(id) ?? emptyStation(id, false)
    // A faulty value is not a reading, here as in the panel.
    const values = Object.fromEntries(
      Object.entries(found.values).filter(([metric]) => !found.faulty?.includes(metric)),
    )
    return { id: found.id, name: found.stationName, values, sources: found.sources, known: true }
  }

  // Two devices of one station are one line, so a link that names both keeps the first.
  const chosen = $derived.by(() => {
    const seen = new Set([stationOf(vs.sensorId).id])
    return vs.compareIds.filter((id) => {
      const station = stationOf(id).id
      if (seen.has(station)) return false
      return seen.add(station)
    })
  })

  // Slot 0 is the open sensor. The others keep theirs while they stay, so a removal recolours nobody.
  let held = new Map()
  const slots = $derived.by(() => {
    const next = new Map(chosen.filter((id) => held.has(id)).map((id) => [id, held.get(id)]))
    for (const id of chosen) {
      if (next.has(id)) continue
      const taken = new Set(next.values())
      let slot = 1
      while (taken.has(slot)) slot += 1
      next.set(id, slot)
    }
    held = next
    return next
  })

  const stations = $derived(
    active
      ? [vs.sensorId, ...chosen].map((id) => ({ ...stationOf(id), key: id, slot: slots.get(id) ?? 0 }))
      : [],
  )

  async function locate(id, isStale) {
    let station = null
    try {
      station = (await fetchJSON(`/api/v1/sensor/${id}/locate`))?.station
    } catch (err) {
      if (isStale()) return
      // A refresh drops every request on the wire (api.js clearCache). That says nothing about the sensor.
      if (err?.name === 'AbortError') return locate(id, isStale)
      // Any failure but "gone" keeps what an earlier answer said.
      if (err?.status !== 404 && located.has(id)) return
    }
    if (isStale()) return
    const answer = station
      ? { id: station.id, name: station.name ?? '', values: station.values ?? {}, sources: station.sources ?? {}, known: true }
      : emptyStation(id, true)
    located = new Map(located).set(id, answer)
  }

  const fullListeners = new Set()

  const stop = $effect.root(() => {
    // Opening another sensor ends the comparison, so coming back does not find it on.
    $effect(() => {
      if (startedFor !== null && startedFor !== vs.sensorId) startedFor = null
    })
    const missing = $derived(
      active ? [vs.sensorId, ...vs.compareIds].filter((id) => !findSensor(id)).join() : '',
    )
    $effect(() => {
      void freshness.at
      if (!missing) return
      let stale = false
      for (const id of missing.split(',')) locate(Number(id), () => stale)
      return () => { stale = true }
    })
  })

  return {
    get active() { return active },
    get stations() { return stations },
    get full() { return chosen.length >= COMPARE_MAX },
    start() { startedFor = vs.sensorId },
    stop() {
      startedFor = null
      vs.setCompare([])
    },
    add(raw) {
      const { id } = stationOf(raw)
      if ([vs.sensorId, ...chosen].some((other) => stationOf(other).id === id)) return 'duplicate'
      if (chosen.length >= COMPARE_MAX) {
        for (const fn of fullListeners) fn()
        return 'full'
      }
      vs.setCompare([...chosen, id])
      return 'added'
    },
    // key is the id the hash carries. Removing the last one keeps the mode on.
    remove(key) {
      startedFor = vs.sensorId
      vs.setCompare(chosen.filter((id) => id !== key))
    },
    // Told when a sensor is refused, so the card can say why whoever asked (the map or the list).
    onFull(fn) {
      fullListeners.add(fn)
      return () => fullListeners.delete(fn)
    },
    destroy: stop,
  }
}

function emptyStation(id, known) {
  return { id, name: '', values: {}, sources: {}, known }
}

// One store per page: the map adds to what the chart draws.
let shared = null
export function getCompare(vs) {
  if (shared === null) shared = createCompare({ vs, embed: document.body.classList.contains('embed') })
  return shared
}

// TEST-ONLY reset seam, see the note on resetViewStateForTests.
export function resetCompareForTests() {
  shared?.destroy()
  shared = null
}
