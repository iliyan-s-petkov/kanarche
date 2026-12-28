package web_test

import (
	"strings"
	"testing"
	"time"

	"kanarche.eu/internal/snapshot"
	"kanarche.eu/internal/store"
)

// heroPage renders one area page and returns its hero, up to the readings, and the whole body.
func heroPage(t *testing.T, path string, at time.Time, edit func(*snapshot.AreaMeta)) (hero, body string) {
	t.Helper()
	day := &snapshot.DayRange{Buckets: 100}
	for i := range 100 {
		// 10, then a peak of 30 and a low of 4.
		v := map[int]float64{40: 30, 70: 4}[i]
		if v == 0 {
			v = 10
		}
		pt := store.Point{Time: at.Add(time.Duration(i-99) * 5 * time.Minute), Value: v}
		day.Points = append(day.Points, pt)
		switch v {
		case 30:
			day.Max, day.MaxAt = v, pt.Time
		case 4:
			day.Min, day.MinAt = v, pt.Time
		}
	}
	m := snapshot.AreaMeta{Slug: "x", Kind: "city", NameBG: "Плевен", NameEN: "Pleven", Covered: true, SensorCount: 10,
		Values: map[string]float64{"P2": 6.8, "P1": 12, "temperature": 11.6}, Day: day,
		Day24Mean: map[string]float64{"P2": 20, "P1": 30}}
	if edit != nil {
		edit(&m)
	}
	snap := &snapshot.Snapshot{GeneratedAt: at, KnownSlugs: map[string]snapshot.AreaMeta{"x": m}}
	body = fetch(t, renderer(t, snap), path).Body.String()
	start, end := strings.Index(body, `<div class="area-summary">`), strings.Index(body, `class="area-now-block"`)
	if start < 0 || end < start {
		t.Fatalf("no hero before the readings: %d, %d", start, end)
	}
	return body[start:end], body
}

func wantAll(t *testing.T, hero string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(hero, w) {
			t.Errorf("hero lacks %q:\n%s", w, hero)
		}
	}
}

func wantNone(t *testing.T, hero string, bad ...string) {
	t.Helper()
	for _, b := range bad {
		if strings.Contains(hero, b) {
			t.Errorf("hero has %q:\n%s", b, hero)
		}
	}
}

func TestHeroFresh(t *testing.T) {
	hero, body := heroPage(t, "/area/x", time.Now(), nil)
	wantAll(t, hero,
		`<span class="aq-now__lead">Плевен сега: ФПЧ2.5 </span>`,
		`6,8 <span class="aq-now__unit">`,
		`<span class="aq-now__meta">Медиана от 10 сензора`,
		`<svg class="aq-hero__bar"`, `<rect width="1" height="1" fill="#50ccaa"`,
		`</svg>AQI (ЕС): задоволително</span>`,
		`class="aq-needle"`, `<li class="is-on">задоволително</li>`,
		`Скала на ЕАОС. Не е официалният индекс. <a class="link" href="/air-pollution">Какво означават цветовете</a>`,
		`Последните 24 часа <span class="aq-tag">ФПЧ2.5, `,
		`class="aq-line"`, `>30,0 <tspan`, `>4,0 <tspan`, `>Сега</text>`,
		`id="area-health-h"`, `<summary>Източник</summary>`,
		`<summary>Стойността е ориентировъчна. Това не е медицински съвет.</summary>`,
		`Някои граждански станции може да са стари или неизправни, а ние не ги калибрираме. За официални предупреждения следвайте официалните източници.`,
		`За 14 от 27-те областни центъра`,
	)
	// The sentence still reads whole, whatever the markup inside it.
	if text := strings.Join(strings.Fields(tagRe.ReplaceAllString(hero, "")), " "); !strings.Contains(text, "Плевен сега: ФПЧ2.5 6,8 µg/m³ микрограма на кубичен метър. Медиана от 10 сензора") {
		t.Errorf("the lead sentence changed: %s", text)
	}
	// Said once: no chip row, no PM2.5 card, no sub-line, no style attribute.
	wantNone(t, body, "area-chips", "readouts__sub", ` style="`)
	if n := strings.Count(body, `class="readout card"`); n != 2 {
		t.Errorf("%d cards, want PM10 and the temperature", n)
	}
	if n := strings.Count(body, "За 14 от 27-те"); n != 1 {
		t.Errorf("the boundary note shows %d times", n)
	}
}

func TestHeroHighPollution(t *testing.T) {
	hero, _ := heroPage(t, "/en/area/x", time.Now(), func(m *snapshot.AreaMeta) { m.Values["P2"], m.Values["P1"] = 640, 700 })
	wantAll(t, hero, `<li class="is-on">extremely poor</li>`, `class="aq-needle" d="M596.0 0V24"`, `AQI (EU): extremely poor`)
}

func TestHeroStale(t *testing.T) {
	hero, _ := heroPage(t, "/area/x", time.Now().Add(-2*time.Hour), nil)
	wantAll(t, hero, `<p class="area-now">`, `class="aq-scale"`, `class="aq-line"`, `<summary>Стойността е ориентировъчна.`)
	wantNone(t, hero, "aq-needle", "is-on", "aq-hero__bar", `class="chip"`, "area-health-h", ">Сега<", "aq-now-pt", "aq-now__val")
}

func TestHeroWithoutData(t *testing.T) {
	hero, body := heroPage(t, "/area/x", time.Now(), func(m *snapshot.AreaMeta) {
		m.Covered, m.SensorCount, m.Values, m.Day, m.Day24Mean = false, 0, nil, nil, nil
	})
	wantAll(t, hero, `<p class="area-now">`)
	wantNone(t, hero, "aq-scale", "aq-hero__cols", "aq-day", "area-health-h", "<details", `class="chip"`, "aq-hero__bar")
	wantAll(t, body, `<div class="notice">`)
}

func TestHeroWithoutADaySeries(t *testing.T) {
	hero, _ := heroPage(t, "/area/x", time.Now(), func(m *snapshot.AreaMeta) { m.Day = nil })
	wantAll(t, hero, "aq-scale", "area-health-h")
	wantNone(t, hero, "aq-day")
}

// The PM2.5 card carried the source of the figure, so the hero does now.
func TestHeroNamesTheSource(t *testing.T) {
	hero, _ := heroPage(t, "/area/x", time.Now(), func(m *snapshot.AreaMeta) {
		m.BySource = map[string]snapshot.SourceEntry{"eea": {N: 1, Values: map[string]float64{"P2": 9.1}}, "sensor.community": {N: 9, Values: map[string]float64{"P2": 6.8}}}
		m.HeadlineSource = "community"
	})
	wantAll(t, hero, `<p class="aq-small">Станции на ИАОС: 9,1 `)

	only, _ := heroPage(t, "/area/x", time.Now(), func(m *snapshot.AreaMeta) {
		m.BySource = map[string]snapshot.SourceEntry{"eea": {N: 1, Values: map[string]float64{"P2": 6.8}}}
		m.HeadlineSource = "eea"
	})
	wantAll(t, only, `<p class="aq-small">Станции на ИАОС</p>`)

	citizen, _ := heroPage(t, "/area/x", time.Now(), nil)
	wantNone(t, citizen, "ИАОС")
}

// A province, a town and a district share the template. Only a city has the boundary note.
func TestHeroPerKind(t *testing.T) {
	for _, kind := range []string{"oblast", "town", "neighbourhood"} {
		hero, _ := heroPage(t, "/en/area/x", time.Now(), func(m *snapshot.AreaMeta) { m.Kind = kind })
		wantAll(t, hero, "aq-now__val", "aq-needle", "aq-line", "area-health-h", "<details")
		wantNone(t, hero, "14 of the 27")
		// Kinds without the city comparison state the 24 h mean under the chart.
		if got, want := strings.Contains(hero, "over the last 24 hours is"), kind != "town"; got != want {
			t.Errorf("%s: WHO sentence shown = %v, want %v", kind, got, want)
		}
	}
}
