package web

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"kanarche.eu/internal/snapshot"
)

// areaPage is the PageData an area page carries, fresh as of now.
func areaPage(t *testing.T, lang string, a AreaRow) PageData {
	t.Helper()
	now := time.Now()
	return PageData{
		Lang: lang, Area: &a, DefaultMetric: "P2", cat: loadCat(t), GeneratedAt: now, Now: now,
		Metrics: []string{"P2", "P1", "temperature", "humidity", "pressure", "noise_LAeq", "noise_LA_max"},
	}
}

// area is the shorthand these cases are written in.
func area(kind string, sensors int, values map[string]float64) AreaRow {
	return AreaRow{Name: "Пловдив", Kind: kind, Covered: true, SensorCount: sensors, Values: values}
}

func panels(t *testing.T, lang string, a AreaRow) string {
	t.Helper()
	return string(areaPage(t, lang, a).areaPanelsHTML(a))
}

func has(t *testing.T, html string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(html, w) {
			t.Errorf("missing %q in\n%s", w, html)
		}
	}
}

func hasNot(t *testing.T, html string, bad ...string) {
	t.Helper()
	for _, b := range bad {
		if strings.Contains(html, b) {
			t.Errorf("unexpected %q in\n%s", b, html)
		}
	}
}

func fullArea() AreaRow {
	a := area("city", 21, map[string]float64{"P2": 6.8, "P1": 10.9, "NO2": 23.4, "O3": 60, "SO2": 5, "C6H6": 1.4, "CO": 390, "NOX": 32,
		"temperature": 11.6, "pressure": 1003.5, "humidity": 88, "noise_LAeq": 54})
	a.HeadlineSources = map[string]string{"P2": "community", "P1": "community"}
	a.BySource = map[string]snapshot.SourceEntry{"eea": {N: 2, Values: map[string]float64{"P1": 14.3, "NO2": 23.4}}}
	return a
}

func TestPM10PanelShowsBothSourcesOnOneScale(t *testing.T) {
	html := panels(t, "bg", fullArea())
	has(t, html, `<h2 id="aq-pm-h" class="aq-h">ФПЧ10</h2>`, `10,9 <span class="aq-row__unit">`, `</svg>добро</span>`,
		`</svg>Граждански</li>`, `Станции на ИАОС: 14,3 <span aria-hidden="true">µg/m³</span><span class="visually-hidden">`)
	pm := html[:strings.Index(html, `aq-gases`)]
	if n := strings.Count(pm, `class="aq-scale__bar"`); n != 1 {
		t.Errorf("%d scales in the PM10 panel, want 1", n)
	}
	// 10,9 of 0..15 in the first of six segments, 14,3 to the right of it. The solid needle is drawn last.
	dash, solid := strings.Index(pm, `class="aq-needle aq-needle--dash" d="M95.3 0V24"`), strings.Index(pm, `class="aq-needle" d="M72.7 0V24"`)
	if dash < 0 || solid < dash {
		t.Errorf("needles: dashed at %d, solid at %d in\n%s", dash, solid, pm)
	}
}

func TestPM10PanelWithoutACitizenFigure(t *testing.T) {
	a := fullArea()
	a.HeadlineSources["P1"] = "eea"
	html := panels(t, "bg", a)
	has(t, html, `<p class="aq-small">Станции на ИАОС</p>`, `class="aq-needle" d=`)
	hasNot(t, html, `aq-needle--dash`, `aq-key`)

	// No official value: no key, and the page does not name a source it does not know.
	a = area("city", 5, map[string]float64{"P1": 12})
	html = panels(t, "bg", a)
	hasNot(t, html, `aq-key`, `aq-small`, `ИАОС`)
	if html = panels(t, "bg", area("city", 5, map[string]float64{"P2": 12})); html != "" {
		t.Errorf("an area with nothing beside PM2.5 renders %q", html)
	}
	// A page that leads with PM10 shows PM2.5 here.
	b := area("city", 5, map[string]float64{"P1": 12, "P2": 6.8})
	p := areaPage(t, "bg", b)
	p.DefaultMetric = "P1"
	has(t, string(p.areaPanelsHTML(b)), `class="aq-h">ФПЧ2.5</h2>`)
}

func TestGasPanelRows(t *testing.T) {
	html := panels(t, "bg", fullArea())
	has(t, html, `Газове <span class="aq-tag">Станции на ИАОС · 2 станции</span>`)
	gases := html[strings.Index(html, `aq-gases`):strings.Index(html, `aq-weather`)]
	if n := strings.Count(html, "Станции на ИАОС ·"); n != 1 {
		t.Errorf("the source of the gases is named %d times", n)
	}
	last := -1
	for _, m := range []string{"NO2", "O3", "SO2", "C6H6", "CO", "NOX"} {
		at := strings.Index(gases, `<span class="aq-row__name">`+htmlEscape(areaPage(t, "bg", fullArea()).T("metric."+m))+`</span>`)
		if at < 0 || at < last {
			t.Errorf("%s is missing or out of order: %d after %d", m, at, last)
		}
		last = at
	}
	if n := strings.Count(gases, `class="aq-needle"`); n != 3 {
		t.Errorf("%d scales with a needle, want NO2, O3 and SO2", n)
	}
	if n := strings.Count(gases, `<span class="aq-row__none">без клас в европейския индекс</span>`); n != 3 {
		t.Errorf("%d rows without a class, want benzene, CO and NOx", n)
	}
	has(t, panels(t, "en", fullArea()), "no European index class", "2 stations")
}

func TestGasPanelGaps(t *testing.T) {
	a := area("city", 5, map[string]float64{"SO2": 0, "CO": 390})
	html := panels(t, "bg", a)
	if n := strings.Count(html, `<span class="aq-row__none">няма измерване</span>`); n != 2 {
		t.Errorf("%d index gases without a reading, want NO2 and O3:\n%s", n, html)
	}
	// Zero is a reading. Benzene and NOx are not named where nobody measures them.
	has(t, html, `<span class="aq-row__val">0,0 `)
	if n := strings.Count(html, `<li class="aq-row">`); n != 4 {
		t.Errorf("%d rows, want 4", n)
	}
	hasNot(t, html, "aq-tag")
	hasNot(t, panels(t, "bg", area("city", 5, map[string]float64{"P1": 12})), "aq-gases")
}

func TestWeatherStrip(t *testing.T) {
	html := panels(t, "bg", fullArea())
	if !regexp.MustCompile(`(?s)class="aq-h">Времето</h2><dl><div><dt>Температура.*Атмосферно налягане.*Влажност.*</dl></section><div class="aq-weather"><dl><div><dt>[^<]*</dt><dd>54`).MatchString(html) {
		t.Errorf("weather and noise strips:\n%s", html)
	}
	has(t, html, "градуса по Целзий")
	hasNot(t, panels(t, "bg", area("city", 5, map[string]float64{"P1": 12})), "aq-weather")
}

func TestPanelsWhenStaleOrUncovered(t *testing.T) {
	a := fullArea()
	p := areaPage(t, "bg", a)
	p.GeneratedAt = p.Now.Add(-3 * time.Hour)
	html := string(p.areaPanelsHTML(a))
	has(t, html, `10,9 <`, `Станции на ИАОС: 14,3`, `class="aq-scale__bar"`)
	hasNot(t, html, `aq-needle`, `chip`, `добро`, `aq-key`)
	a.Covered = false
	if got := panels(t, "bg", a); got != "" {
		t.Errorf("an uncovered area renders %q", got)
	}
}

func TestNormBarTicks(t *testing.T) {
	p := areaPage(t, "bg", area("city", 1, nil))
	x := regexp.MustCompile(`x="([\d.]+)" y="12" text-anchor="(\w+)">([^<]*)<`)
	for _, c := range []struct {
		mean    float64
		who, eu int
		want    string
	}{
		{11.9, 15, 25, "163.4 middle СЗО 15|269.6 middle ЕС 2030 25"},
		{30, 45, 45, "269.6 middle СЗО и ЕС 2030 45"},
		{300, 15, 25, "17.8 end СЗО 15|27.1 start ЕС 2030 25"},
	} {
		var got []string
		for _, m := range x.FindAllStringSubmatch(p.normSVG(c.mean, c.who, c.eu, ""), -1) {
			got = append(got, m[1]+" "+m[2]+" "+m[3])
		}
		if s := strings.Join(got, "|"); s != c.want {
			t.Errorf("mean %v: %s, want %s", c.mean, s, c.want)
		}
	}
}

func TestDayShare(t *testing.T) {
	p := areaPage(t, "bg", area("city", 1, nil))
	for _, c := range []struct {
		over, total int
		width, text string
	}{{15, 119, "41.8", "15 от 119 дни"}, {1, 365, "3.0", "1 от 365 дни"}, {0, 90, "0.0", "0 от 90 дни"}} {
		has(t, p.whoShareHTML(c.over, c.total), `<b>`+c.text+`</b>`, `class="aq-fill" x="4" y="1" width="`+c.width+`"`)
	}
	if got := p.whoShareHTML(0, 0); got != "" {
		t.Errorf("no days renders %q", got)
	}
}

func TestRankStrip(t *testing.T) {
	rr := acRenderer(t)
	known := map[string]snapshot.AreaMeta{}
	for i, v := range []float64{4, 9, 6.8, 12, 30} {
		slug := fmt.Sprintf("a%d", i)
		known[slug] = snapshot.AreaMeta{Slug: slug, Kind: "oblast", NameBG: "Обл" + slug, NameEN: "Obl" + slug, Covered: true, Values: map[string]float64{"P2": v}}
	}
	known["other"] = snapshot.AreaMeta{Slug: "other", Kind: "city", NameBG: "Град", Covered: true, Values: map[string]float64{"P2": 5}}
	known["silent"] = snapshot.AreaMeta{Slug: "silent", Kind: "oblast", NameBG: "Тиха", Covered: true}
	snap := &snapshot.Snapshot{GeneratedAt: time.Now(), KnownSlugs: known}
	p := areaPage(t, "bg", rr.rowFrom(known["a2"], "bg"))
	html := string(rr.rankStripHTML(p, known["a2"], snap))
	has(t, html, `<title>Облa0, 4,0 µg/m³</title>`, `>медиана 9,0</text>`, `>Облa2 6,8</text>`, `aria-hidden="true"`)
	hasNot(t, html, "Град", "Тиха")
	if n := strings.Count(html, `class="aq-dot"`); n != 4 {
		t.Errorf("%d other areas, want 4", n)
	}
	// The roster is a map: the page must still be the same bytes every time.
	for range 20 {
		if string(rr.rankStripHTML(p, known["a2"], snap)) != html {
			t.Fatal("the strip changes between two renders")
		}
	}
}
