package web_test

import (
	"bytes"
	"image/png"
	"net/http"
	"strings"
	"testing"
	"time"
)

// checkShareCard requires the og and twitter image tags of body to agree on one
// served PNG of the declared size, and returns its URL and alt.
func checkShareCard(t *testing.T, path string, fetchPath func(string) (int, []byte), body string) (string, string) {
	t.Helper()
	url := cardImage(t, path, body)
	alt := tagAttr(t, body, `<meta property="og:image:alt" content="`)
	if alt == "" {
		t.Errorf("%s: og:image:alt is empty", path)
	}
	if tw := tagAttr(t, body, `<meta name="twitter:image:alt" content="`); tw != alt {
		t.Errorf("%s: twitter:image:alt = %q, want %q", path, tw, alt)
	}
	status, raw := fetchPath(strings.TrimPrefix(url, "https://airbg.org"))
	if status != http.StatusOK {
		t.Fatalf("%s: %s served status %d", path, url, status)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("%s: %s is not a PNG: %v", path, url, err)
	}
	if cfg.Width != 1200 || cfg.Height != 630 {
		t.Errorf("%s: %s is %dx%d, want 1200x630", path, url, cfg.Width, cfg.Height)
	}
	if !hasMarker(body, `<meta property="og:image:width" content="1200">`) ||
		!hasMarker(body, `<meta property="og:image:height" content="630">`) {
		t.Errorf("%s: declared size is not 1200x630", path)
	}
	return url, alt
}

// TestNonAreaPagesUseTheirCard pins which card and alt each page gets.
func TestNonAreaPagesUseTheirCard(t *testing.T) {
	// A ranking week, without which /ranking answers 503.
	rr := newsRendererOn(t, rankingFixture(time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)))
	get := func(p string) (int, []byte) { r := fetch(t, rr, p); return r.Code, r.Body.Bytes() }
	const bg, en = "Карта на качеството на въздуха в България, Канарче", "Air quality map of Bulgaria, Kanarche"
	for _, c := range []struct{ path, card, altBG, altEN string }{
		{"/", "home", bg, en},
		{"/pm25", "pm25", "Какво са фини прахови частици ФПЧ2.5?, Канарче", "What is PM2.5, fine particulate matter?, Kanarche"},
		{"/pm10", "pm10", "Какво са фини прахови частици ФПЧ10?, Канарче", "What is PM10, particulate matter?, Kanarche"},
		{"/air-pollution", "air", "Замърсяване на въздуха: какво дишаме и откъде идва, Канарче", "Air pollution: what we breathe and where it comes from, Kanarche"},
		{"/ranking", "ranking", "Класация на градовете по замърсяване на въздуха, Канарче", "Air pollution ranking of Bulgarian cities, Kanarche"},
		{"/uv", "uv", "UV индекс днес в България, Канарче", "UV index today in Bulgaria, Kanarche"},
		{"/pollen", "pollen", "Прашец (полени) днес в България, Канарче", "Pollen today in Bulgaria, Kanarche"},
		{"/bathing-water", "bathing", "Качество на водата за къпане в Черно море, Канарче", "Bathing water quality on the Black Sea, Kanarche"},
		{"/build-a-sensor", "build", "Как да си направите сензор за въздуха, Канарче", "Build your own air quality sensor, Kanarche"},
		{"/privacy", "home", bg, en},
		{"/news", "home", bg, en},
		{"/news/2026-09-sofia", "home", bg, en},
	} {
		for _, l := range []struct{ lang, prefix, alt string }{{"bg", "", c.altBG}, {"en", "/en", c.altEN}} {
			path := l.prefix + c.path
			url, alt := checkShareCard(t, path, get, fetch(t, rr, path).Body.String())
			if want := "https://airbg.org/static/og/" + l.lang + "/page-" + c.card + ".png?"; !strings.HasPrefix(url, want) {
				t.Errorf("%s: og:image = %q, want the hashed %s", path, url, want)
			}
			if alt != l.alt {
				t.Errorf("%s: og:image:alt = %q, want %q", path, alt, l.alt)
			}
		}
	}
	for _, path := range []string{"/news/2026-09-sofia", "/en/news/2026-09-sofia"} {
		body := fetch(t, rr, path).Body.String()
		if want := `"image":"` + cardImage(t, path, body) + `"`; !strings.Contains(body, want) {
			t.Errorf("%s: Article JSON-LD does not carry %s", path, want)
		}
	}
}

// TestEveryIndexableRouteHasAShareCard walks the registered routes and the
// sitemap, so a new page cannot ship with a missing or wrong-sized image.
func TestEveryIndexableRouteHasAShareCard(t *testing.T) {
	// A ranking week, without which /ranking answers 503.
	rr := newsRendererOn(t, rankingFixture(time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)))
	get := func(p string) (int, []byte) { r := fetch(t, rr, p); return r.Code, r.Body.Bytes() }
	paths := map[string]bool{}
	for _, pattern := range rr.RoutePatterns() {
		p, ok := strings.CutPrefix(pattern, "GET ")
		p = strings.TrimSuffix(p, "{$}")
		if !ok || strings.Contains(p, "{") || strings.HasPrefix(p, "/static/") || strings.HasSuffix(p, "/embed") {
			continue
		}
		r := fetch(t, rr, p)
		if strings.HasPrefix(r.Header().Get("Content-Type"), "text/html") && r.Code < 300 {
			paths[p] = true
		} else if r.Code >= 400 {
			t.Errorf("%s: status %d", p, r.Code)
		}
	}
	for _, loc := range strings.Split(fetch(t, rr, "/sitemap.xml").Body.String(), "<loc>")[1:] {
		loc, _, _ = strings.Cut(loc, "</loc>")
		if p := strings.TrimPrefix(loc, "https://airbg.org"); !strings.Contains(p, "/area/") {
			paths[p] = true
		}
	}
	// Guards the walk itself: a static, a data and a post page in both languages.
	for _, p := range []string{"/terms", "/en/uv", "/ranking", "/en/news/2026-09-sofia", "/en/"} {
		if !paths[p] {
			t.Errorf("walk missed %s", p)
		}
	}
	for path := range paths {
		t.Run(path, func(t *testing.T) {
			lang := "bg"
			if path == "/en/" || strings.HasPrefix(path, "/en/") {
				lang = "en"
			}
			url, _ := checkShareCard(t, path, get, fetch(t, rr, path).Body.String())
			if !strings.HasPrefix(url, "https://airbg.org/static/og/"+lang+"/") {
				t.Errorf("og:image = %q, want a %s card", url, lang)
			}
		})
	}
}
