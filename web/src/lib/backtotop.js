// Floating back-to-top button, shown once the map (or, on a map-less page, the first screen) has scrolled out through the top.
export function createBackToTop({ doc = document, win = window, IO = win.IntersectionObserver } = {}) {
  const btn = doc.querySelector('.back-to-top')
  const target = doc.querySelector('.map-shell') ?? doc.querySelector('.back-to-top-sentinel')
  if (!btn || !target || !IO) return null

  // The observed band runs from mid-viewport down past the fold; a target above it (bottom <= band top) shows the button.
  // The observer fires only on a change, so a map below the fold must count as inside for a jump over it to register.
  const observer = new IO(([entry]) => {
    btn.classList.toggle('back-to-top--visible', !entry.isIntersecting && entry.boundingClientRect.bottom <= entry.rootBounds.top)
  }, { threshold: 0, rootMargin: '-50% 0px 1000000px 0px' })
  observer.observe(target)

  btn.addEventListener('click', () => {
    const reduce = win.matchMedia?.('(prefers-reduced-motion: reduce)').matches ?? false
    win.scrollTo({ top: 0, behavior: reduce ? 'instant' : 'smooth' })
    // The page heading is the first thing a screen reader should land on; preventScroll keeps the smooth scroll going.
    const heading = doc.querySelector('main h1')
    if (heading) {
      if (!heading.hasAttribute('tabindex')) heading.setAttribute('tabindex', '-1')
      heading.focus({ preventScroll: true })
    }
  })

  return { observer }
}
