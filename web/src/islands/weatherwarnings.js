// The weather warnings of one province, on the pages of the areas in it. Hidden while there are none or nothing is known.
import { byProvince, warningBox, watchWarnings } from '../lib/warnings.js'
import { readWarningTexts } from '../lib/warningtexts.js'

export function mount(el, load) {
  const texts = readWarningTexts(el.dataset)
  const lang = document.documentElement.lang
  let shown = ''
  return watchWarnings((list) => {
    const warnings = byProvince(list ?? []).get(el.dataset.province) ?? []
    // Another province's change must not redraw this box under the reader.
    const key = JSON.stringify(warnings)
    if (key === shown) return
    shown = key
    el.replaceChildren(...warnings.map((w) => warningBox(w, texts, lang, { titleTag: 'h2' })))
    el.hidden = !warnings.length
  }, load)
}
