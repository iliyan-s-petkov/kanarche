// The data-t-fires-* attributes.
export function readFireTexts(d) {
  const s = (k) => d[k] || ''
  return {
    layer: s('tViewFires'),
    note: s('tFiresNote'),
    none: s('tFiresNone'),
    unavailable: s('tFiresUnavailable'),
    title: s('tFiresTitle'),
    detected: s('tFiresDetected'),
    satellite: s('tFiresSatellite'),
    confidence: s('tFiresConfidence'),
    levels: { nominal: s('tFiresConfidenceNominal'), high: s('tFiresConfidenceHigh') },
    power: s('tFiresPower'),
    notConfirmed: s('tFiresNotConfirmed'),
    static: s('tFiresStatic'),
    source: s('tFiresSource'),
  }
}
