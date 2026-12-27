// The (i) dialogs for the pollen, UV and bathing-water legend sections: a title,
// some paragraphs and outbound links. Same native <dialog> and classes as the
// metric scale dialog (scaledialog.js), so Escape, focus trap and focus return
// are browser behaviour here too.

export const POLLEN_LINKS = {
  thresholds: 'https://climate-adapt.eea.europa.eu/en/observatory/publications-data/analysis-data/cams-ground-level-pollen-forecast',
  chart: 'https://atmosphere.copernicus.eu/charts/packages/cams_air_quality/products/europe-air-quality-forecast-pollens',
}

export const SEA_LINKS = {
  map: 'https://www.eea.europa.eu/en/analysis/maps-and-charts/state-of-bathing-waters-in-2025',
  eea: 'https://www.eea.europa.eu/en/topics/in-depth/bathing-water',
}

// Dialog content from the data-t-pollen-info-* texts; `href` is the localised pollen page, set on the home map only.
export function pollenInfoContent(info, href) {
  return {
    title: info.title,
    paragraphs: [info.body, info.hourly],
    links: [
      ...(href ? [{ label: info.linkPage, href, sameTab: true }] : []),
      { label: info.linkThresholds, href: POLLEN_LINKS.thresholds },
      { label: info.linkChart, href: POLLEN_LINKS.chart },
    ],
  }
}

// Dialog content from the data-t-uv-info-* texts; `href` is the localised UV page.
export function uvInfoContent(info, href) {
  return { title: info.title, paragraphs: [info.body, info.note], links: [{ label: info.link, href, sameTab: true }] }
}

// Dialog content from the data-t-sea-info-* texts. info.rzi is empty unless RZI is enabled,
// and the dialog drops empty paragraphs. The Datahub dataset link
// exists only when the API reported a supplement, and only for an https url.
export function seaInfoContent(info, supplementURL = '') {
  const links = [
    { label: info.linkMap, href: SEA_LINKS.map },
    { label: info.linkEea, href: SEA_LINKS.eea },
  ]
  if (typeof supplementURL === 'string' && supplementURL.startsWith('https://')) {
    links.push({ label: info.linkDatahub, href: supplementURL })
  }
  return { title: info.title, paragraphs: [info.body, info.rzi].filter(Boolean), links }
}

let nextId = 0

// Built once; `show` repaints it from a content object and opens it.
export function createInfoDialog(doc, { closeLabel }) {
  const el = doc.createElement('dialog')
  el.className = 'scaleinfo'
  // The heading names the dialog; the counter keeps ids unique.
  const titleId = `infodialog-title-${nextId++}`
  el.setAttribute('aria-labelledby', titleId)

  const dismiss = doc.createElement('button')
  dismiss.type = 'button'
  dismiss.className = 'scaleinfo__dismiss'
  dismiss.setAttribute('aria-label', closeLabel || '')
  dismiss.addEventListener('click', () => el.close())

  const heading = doc.createElement('h2')
  heading.className = 'scaleinfo__title'
  heading.id = titleId

  const body = doc.createElement('div')

  const close = doc.createElement('button')
  close.type = 'button'
  close.className = 'scaleinfo__close'
  close.textContent = closeLabel || ''
  close.addEventListener('click', () => el.close())

  el.append(dismiss, heading, body, close)

  return {
    el,
    show({ title, paragraphs, links }) {
      heading.textContent = title
      const nodes = paragraphs.filter(Boolean).map((text) => {
        const p = doc.createElement('p')
        p.className = 'scaleinfo__notes'
        p.textContent = text
        return p
      })
      for (const { label, href, sameTab } of links) {
        const a = doc.createElement('a')
        a.className = 'link scaleinfo__source'
        a.textContent = label
        a.href = href
        // Outbound: the opener stays unreachable from the other site. Our own pages open here.
        if (!sameTab) {
          a.target = '_blank'
          a.rel = 'noopener noreferrer'
        }
        nodes.push(a)
      }
      body.replaceChildren(...nodes)
      if (!el.open) el.showModal()
    },
  }
}
