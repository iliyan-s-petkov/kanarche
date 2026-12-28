import { readFileSync } from 'node:fs'
import { describe, it, expect } from 'vitest'

// installMapLoad fills a `subs` object the caller owns, and mount()'s returned
// `stop` optional-calls each property. Nothing executes that path in a test:
// the handler needs a real MapLibre map, and no caller in the app invokes
// `stop` at all (islands mount once per page load). So dropping an assignment,
// or misspelling one on either side, is invisible at runtime AND to the suite —
// the teardown just silently stops running and leaks a subscription per mount.
//
// Read from source rather than executed for that reason. It is a weaker test
// than calling the code, and it is the one that can exist today: it pins the
// two lists against each other, which is the whole contract between them.
const load = readFileSync('src/lib/mapload.js', 'utf8')
const island = readFileSync('src/islands/map.js', 'utf8')

const assigned = [...load.matchAll(/\bsubs\.(\w+)\s*=/g)].map((m) => m[1]).sort()
const released = [...island.matchAll(/\bsubs\.(\w+)\?\.\(\)/g)].map((m) => m[1]).sort()

// The numbers sit above the fill and below the markers.
describe('the UV layers', () => {
  it('are added fill, outline, number, then the markers', () => {
    const at = ['id: UV_FILL_LAYER_ID', 'id: UV_LINE_LAYER_ID', 'id: UV_NUMBER_LAYER_ID', 'id: LAYER_ID'].map((s) => load.indexOf(s))
    expect(at.every((i) => i > 0)).toBe(true)
    expect(at).toEqual([...at].sort((a, b) => a - b))
    expect(load).toMatch(/exclusive: 'province-fill',\s+apply: \(on\) => setPollen/)
    expect(load).toMatch(/exclusive: 'province-fill',\s+apply: \(on\) => setUV/)
    expect(load).toContain('...pollenViews, ...uvViews, ...fireViews, ...warningViews, boundaryView')
  })
})

describe('the load handler\'s teardown handles', () => {
  it('assigns the nine the island knows about', () => {
    expect(assigned).toEqual(['stopFires', 'stopWarnings', 'uncontrast', 'unfilter', 'unfilterFaulty', 'unfilterSource', 'unhashsensor', 'unprovide', 'unsubscribe'])
  })

  // A11Y-05: the basemap stays light in both themes, so the map outlines keep the dark ink and nothing repaints them.
  it('does not repaint the class outlines on a theme change', () => {
    expect(load).not.toMatch(/OutlineInk|watchTheme/)
  })

  // Both directions matter. An assignment with no release leaks; a release with
  // no assignment is a no-op hiding a teardown that was meant to run.
  it('releases exactly what it assigns', () => {
    expect(released).toEqual(assigned)
  })
})
