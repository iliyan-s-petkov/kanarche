// The data-t-warnings-* attributes. The dataset itself is kept for the per-province name forms.
export function readWarningTexts(d) {
  const s = (k) => d[k] || ''
  return {
    layer: s('tWarningsLayer'),
    none: s('tWarningsNone'),
    title: s('tWarningsTitle'),
    levels: { 2: s('tWarningsLevelYellow'), 3: s('tWarningsLevelOrange'), 4: s('tWarningsLevelRed') },
    time: s('tWarningsTime'),
    source: s('tWarningsSource'),
    url: s('warningsUrl'),
    province: s('tWarningsProvince'),
    provinceForms: Object.fromEntries(['sofia-grad-oblast', 'sofiyska-oblast'].map((slug) => [
      slug, s(`tWarningsProvince${slug.replace(/(?:^|-)([a-z])/g, (_, c) => c.toUpperCase())}`),
    ])),
  }
}
