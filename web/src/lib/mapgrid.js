// Several views hide the same layers (provinces, gases). A layer shows only when none of them hides it.
const holds = new WeakMap()

export const isHidden = (map, id) => [...(holds.get(map)?.values() ?? [])].some((ids) => ids.includes(id))

export function hideLayers(map, who, ids, on) {
  if (!holds.has(map)) holds.set(map, new Map())
  if (on) holds.get(map).set(who, ids)
  else holds.get(map).delete(who)
  for (const id of ids) {
    if (map.getLayer?.(id)) map.setLayoutProperty(id, 'visibility', isHidden(map, id) ? 'none' : 'visible')
  }
}
