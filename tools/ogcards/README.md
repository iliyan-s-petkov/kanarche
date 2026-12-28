Generates the og:image cards (1200x630, 32-colour palette PNG) into `internal/web/static/og/<lang>/`: `<slug>.png` per area and `page-<name>.png` for the pages in `pageCards` (internal/web/render.go). A page card shows that page's heading, so rerun after changing one. The PNGs are committed, CI does not regenerate. Needs `pngquant` and `cd web && npm ci`.

Run: `node tools/ogcards/gen.mjs`

Font: the page stack is `"IBM Plex Sans", "Helvetica Neue", Arial`. Plex is not installed on the generating machine, so the cards render in Helvetica Neue (the generator prints the resolved font).
