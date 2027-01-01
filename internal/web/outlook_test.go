package web_test

import (
	"math"
	"regexp"
	"strings"
	"testing"
	"time"

	"kanarche.eu/internal/snapshot"
	"kanarche.eu/internal/store"
)

func sofiaTime(t *testing.T, s string) time.Time {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Sofia")
	if err != nil {
		t.Fatal(err)
	}
	at, err := time.ParseInLocation("2006-01-02 15:04", s, loc)
	if err != nil {
		t.Fatal(err)
	}
	return at
}

func f64(v float64) *float64 { return &v }

// usualDay is dirty at 20 and cleanest from 13 to 16.
func usualDay() *snapshot.HourProfile {
	p := &snapshot.HourProfile{Days: 14, DayMean: 20, HasWindow: true, WindowStart: 13, WindowEnd: 16}
	for h := range p.Hours {
		p.Hours[h], p.HasHour[h] = 20, true
	}
	p.Hours[20], p.Hours[13], p.Hours[14], p.Hours[15] = 31.5, 9, 8.2, 9
	return p
}

// twoDays is a run of 28 December with these means for today and tomorrow.
func twoDays(today, tomorrow float64) []store.AirForecast {
	at := time.Date(2026, 12, 28, 9, 15, 0, 0, time.UTC)
	return []store.AirForecast{
		{Day: "2026-12-28", FetchedAt: at, PM10: today, Hours: 24},
		{Day: "2026-12-29", FetchedAt: at, PM10: tomorrow, Hours: 24},
	}
}

// outlookPage renders the area page at a Sofia time and returns the whole page.
func outlookPage(t *testing.T, path, now string, hours *snapshot.HourProfile, air []store.AirForecast) string {
	t.Helper()
	snap := areaPageFixture(t)
	for slug, meta := range snap.KnownSlugs {
		meta.HourProfile, meta.AirForecast = hours, air
		snap.KnownSlugs[slug] = meta
	}
	rr := renderer(t, snap)
	at := sofiaTime(t, now)
	rr.SetUVClockForTesting(func() time.Time { return at })
	return fetch(t, rr, path).Body.String()
}

// outlookOf cuts the section out of a page, or returns "" when there is none.
func outlookOf(t *testing.T, page string) string {
	t.Helper()
	_, rest, ok := strings.Cut(page, `<section class="aq-outlook`)
	if !ok {
		if strings.Contains(page, "aq-outlook") || strings.Contains(page, "Днес и утре") {
			t.Error("parts of the block without its section")
		}
		return ""
	}
	block, _, _ := strings.Cut(rest, `id="area-map-h"`)
	return block
}

func outlook(t *testing.T, now string, hours *snapshot.HourProfile, air []store.AirForecast) string {
	t.Helper()
	return outlookOf(t, outlookPage(t, "/area/plovdiv", now, hours, air))
}

var onState = regexp.MustCompile(`<li class="is-on" aria-current="true"><span aria-hidden="true">.</span> ([^<]+)</li>`)

// direction is the word in the active box, or "" without a forecast.
func direction(t *testing.T, block string) string {
	t.Helper()
	m := onState.FindAllStringSubmatch(block, -1)
	if len(m) == 0 {
		return ""
	}
	if len(m) != 1 {
		t.Errorf("%d active boxes, want 1", len(m))
	}
	return m[0][1]
}

const outlookNow = "2026-12-28 15:51"

func TestOutlookDirectionBand(t *testing.T) {
	for _, c := range []struct {
		name            string
		today, tomorrow float64
		want            string
	}{
		{"upper edge", 20, 20 * math.Exp(0.22), "Подобен"},
		{"over the upper edge", 20, 20 * math.Exp(0.221), "По-замърсен"},
		{"lower edge", 20, 20 * math.Exp(-0.22), "Подобен"},
		{"under the lower edge", 20, 20 * math.Exp(-0.221), "По-чист"},
		{"equal", 20, 20, "Подобен"},
		{"zero has no ratio", 0, 20, ""},
	} {
		if got := direction(t, outlook(t, outlookNow, nil, twoDays(c.today, c.tomorrow))); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestOutlookNeedsBothDaysAndAFreshRun(t *testing.T) {
	for _, c := range []struct {
		name string
		now  string
		edit func([]store.AirForecast) []store.AirForecast
		show bool
	}{
		{"18 h", outlookNow, func(a []store.AirForecast) []store.AirForecast { a[0].Hours, a[1].Hours = 18, 18; return a }, true},
		{"17 h today", outlookNow, func(a []store.AirForecast) []store.AirForecast { a[0].Hours = 17; return a }, false},
		{"17 h tomorrow", outlookNow, func(a []store.AirForecast) []store.AirForecast { a[1].Hours = 17; return a }, false},
		{"no tomorrow", outlookNow, func(a []store.AirForecast) []store.AirForecast { return a[:1] }, false},
		{"run of 35 h 59 min", outlookNow, func(a []store.AirForecast) []store.AirForecast {
			for i := range a {
				a[i].FetchedAt = sofiaTime(t, outlookNow).Add(-36*time.Hour + time.Minute)
			}
			return a
		}, true},
		{"run of 36 h", outlookNow, func(a []store.AirForecast) []store.AirForecast {
			for i := range a {
				a[i].FetchedAt = sofiaTime(t, outlookNow).Add(-36 * time.Hour)
				a[i].Dust = f64(80)
			}
			return a
		}, false},
	} {
		block := outlook(t, c.now, nil, c.edit(twoDays(30, 15)))
		if got := block != ""; got != c.show {
			t.Errorf("%s: section shown is %v, want %v", c.name, got, c.show)
		}
	}
}

// The day turns at midnight in Sofia with the same snapshot, also on days of 23 and 25 hours.
func TestOutlookDayTurnsAtSofiaMidnight(t *testing.T) {
	for _, c := range []struct{ d1, d2, d3 string }{
		{"2026-12-28", "2026-12-29", "2026-12-30"},
		{"2026-10-25", "2026-10-26", "2026-10-27"}, // 25 hours
		{"2026-03-28", "2026-03-29", "2026-03-30"}, // tomorrow has 23
	} {
		at := sofiaTime(t, c.d1+" 11:15")
		air := []store.AirForecast{
			{Day: c.d1, FetchedAt: at, PM10: 30, Hours: 24},
			{Day: c.d2, FetchedAt: at, PM10: 15, Hours: 23},
			{Day: c.d3, FetchedAt: at, PM10: 40, Hours: 24},
		}
		for now, want := range map[string]string{
			c.d1 + " 00:10": "По-чист", c.d1 + " 23:59": "По-чист", c.d2 + " 00:00": "По-замърсен",
		} {
			if got := direction(t, outlook(t, now, nil, air)); got != want {
				t.Errorf("at %s: %q, want %q", now, got, want)
			}
		}
	}
}

// A page kept by a browser or a proxy has to be checked again on every view.
func TestOutlookPageIsRevalidated(t *testing.T) {
	snap := areaPageFixture(t)
	meta := snap.KnownSlugs["plovdiv"]
	run := twoDays(30, 15)
	meta.AirForecast = append(run, store.AirForecast{Day: "2026-12-30", FetchedAt: run[0].FetchedAt, PM10: 40, Hours: 24})
	snap.KnownSlugs["plovdiv"] = meta
	rr := renderer(t, snap)
	var tags [2]string
	for i, now := range []string{"2026-12-28 23:59", "2026-12-29 00:00"} {
		at := sofiaTime(t, now)
		rr.SetUVClockForTesting(func() time.Time { return at })
		rec := fetch(t, rr, "/area/plovdiv")
		if cc := rec.Header().Get("Cache-Control"); cc != "public, max-age=0, must-revalidate" {
			t.Errorf("Cache-Control is %q", cc)
		}
		tags[i] = rec.Header().Get("ETag")
	}
	if tags[0] == tags[1] {
		t.Error("the page keeps its ETag over midnight")
	}
}

func TestOutlookDust(t *testing.T) {
	const today, tomorrow, both = "прах от Сахара в Пловдив днес.", "прах от Сахара в Пловдив утре.", "прах от Сахара в Пловдив днес и утре."
	for _, c := range []struct {
		name string
		a, b *float64
		want string
	}{
		{"20 is not over", f64(20), f64(20), ""},
		{"today", f64(20.1), f64(20), today},
		{"tomorrow", nil, f64(20.1), tomorrow},
		{"both", f64(35), f64(20.1), both},
	} {
		air := twoDays(30, 15)
		air[0].Dust, air[1].Dust = c.a, c.b
		block := outlook(t, outlookNow, nil, air)
		if got := strings.Contains(block, "Сахара"); got != (c.want != "") || !strings.Contains(block, c.want) {
			t.Errorf("%s: want %q in %s", c.name, c.want, block)
		}
		if n := strings.Count(block, "Copernicus"); n != 1 {
			t.Errorf("%s: %d credits, want 1", c.name, n)
		}
	}

	// Without tomorrow there is no direction and the line for today stays, with the credit in sight.
	air := twoDays(30, 15)[:1]
	air[0].Dust = f64(35)
	block := outlook(t, outlookNow, nil, air)
	if !strings.Contains(block, today) || strings.Contains(block, "aq-panel") || strings.Contains(block, "<details") || strings.Count(block, "Copernicus") != 1 {
		t.Errorf("dust alone: %s", block)
	}
	air[0].Hours = 17
	if block := outlook(t, outlookNow, nil, air); block != "" {
		t.Errorf("dust of a 17 h day: %s", block)
	}
}

func TestOutlookStates(t *testing.T) {
	flat := usualDay()
	flat.HasWindow, flat.WindowStart, flat.WindowEnd = false, 0, 0
	const sentence = `Въздухът в Пловдив обикновено е най-чист между 13 и 16 часа по ФПЧ10.`
	for _, c := range []struct {
		name            string
		hours           *snapshot.HourProfile
		air             []store.AirForecast
		bars, forecast  bool
		sentenceVisible bool
	}{
		{"both", usualDay(), twoDays(30, 15), true, true, false},
		{"hours only", usualDay(), nil, true, false, true},
		{"forecast only", nil, twoDays(30, 15), false, true, false},
		{"flat profile", flat, twoDays(30, 15), false, true, false},
		{"flat profile alone", flat, nil, false, false, false},
		{"nothing", nil, nil, false, false, false},
	} {
		block := outlook(t, outlookNow, c.hours, c.air)
		if got := block != ""; got != (c.bars || c.forecast) {
			t.Errorf("%s: section shown is %v", c.name, got)
		}
		if got := strings.Contains(block, "aq-hours__svg"); got != c.bars {
			t.Errorf("%s: bars shown is %v", c.name, got)
		}
		if got := direction(t, block) != ""; got != c.forecast {
			t.Errorf("%s: forecast shown is %v", c.name, got)
		}
		if got := strings.Contains(block, `aria-label="`+sentence+`"`); got != c.bars {
			t.Errorf("%s: text alternative present is %v", c.name, got)
		}
		if got := strings.Contains(block, ">"+sentence); got != c.sentenceVisible {
			t.Errorf("%s: visible sentence is %v", c.name, got)
		}
		if got := strings.Contains(block, "Copernicus"); got != c.forecast {
			t.Errorf("%s: credit shown is %v", c.name, got)
		}
		if strings.Contains(block, "style=") {
			t.Errorf("%s: inline style, which the CSP blocks", c.name)
		}
	}
}

func TestOutlookHourBars(t *testing.T) {
	p := usualDay()
	p.HasHour[3] = false
	block := outlook(t, outlookNow, p, nil)
	if n := strings.Count(block, `<rect class="aq-bar"`); n != 20 {
		t.Errorf("%d plain bars, want 20", n)
	}
	if n := strings.Count(block, `aq-bar--win`); n != 3 {
		t.Errorf("%d bars in the window, want 3", n)
	}
	// 15:51 marks the bar of 15.
	for _, want := range []string{">12<", ">13 до 16 ч.<", `<path class="aq-now-mark" d="M209 114`, ">Сега<"} {
		if !strings.Contains(block, want) {
			t.Errorf("no %s in %s", want, block)
		}
	}
}

func TestOutlookAccuracyByPlace(t *testing.T) {
	for path, want := range map[string]string{
		"/area/sofia":             "в 50 от 100 дни и беше обратна в 7.",
		"/area/mladost":           "в 50 от 100 дни и беше обратна в 7.",
		"/area/sofia-grad-oblast": "в 50 от 100 дни и беше обратна в 7.",
		"/area/plovdiv":           "в 57 от 100 дни и беше обратна в 3.",
		"/area/sofiyska-oblast":   "в 57 от 100 дни и беше обратна в 3.",
		"/en/area/plovdiv":        "on 57 days in 100 and was the opposite on 3.",
	} {
		if block := outlookOf(t, outlookPage(t, path, outlookNow, nil, twoDays(30, 15))); !strings.Contains(block, want) {
			t.Errorf("%s: no %q", path, want)
		}
	}
}

// The model's numbers stay off the page, in both languages.
func TestOutlookForecastHasNoNumbers(t *testing.T) {
	texts := regexp.MustCompile(`(?s)<p class="aq-fc__text">(.*?)</p>|<p class="aq-dust">(.*?)</p>|<ol class="aq-dir">(.*?)</ol>`)
	for _, c := range []struct{ path, heading, sentence string }{
		{"/area/plovdiv", "Днес и утре", "Компютърен модел очаква утре въздухът в Пловдив да е по-чист от днес по ФПЧ10."},
		{"/en/area/plovdiv", "Today and tomorrow", "A computer model expects the air in Plovdiv to be cleaner tomorrow than today for PM10."},
		{"/en/area/mladost", "Today and tomorrow", "the air in Mladost district to be cleaner"},
	} {
		air := twoDays(33.7, 12.9)
		air[1].Dust = f64(44.4)
		block := outlookOf(t, outlookPage(t, c.path, outlookNow, usualDay(), air))
		if !strings.Contains(block, c.heading) || !strings.Contains(block, c.sentence) {
			t.Errorf("%s: %s", c.path, block)
		}
		found := texts.FindAllString(block, -1)
		if len(found) != 3 {
			t.Fatalf("%s: %d forecast texts, want 3", c.path, len(found))
		}
		for _, s := range found {
			if strings.ContainsAny(strings.NewReplacer("ФПЧ10", "", "PM10", "").Replace(s), "0123456789") {
				t.Errorf("%s: a number in %s", c.path, s)
			}
		}
		for _, n := range []string{"33,7", "33.7", "12,9", "12.9", "44,4", "44.4"} {
			if strings.Contains(block, n) {
				t.Errorf("%s: forecast value %s on the page", c.path, n)
			}
		}
		if strings.Contains(block, "{") || strings.Contains(block, "area.outlook") {
			t.Errorf("%s: unfilled text in %s", c.path, block)
		}
	}
}
