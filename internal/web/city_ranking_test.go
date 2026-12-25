package web_test

import (
	"html"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"kanarche.eu/internal/snapshot"
)

func rankDay(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

// week is a full week with the given daily values. A negative value is a day without data.
func week(first time.Time, prev float64, vals ...float64) *snapshot.Week {
	w := &snapshot.Week{First: first, PrevMean: prev, HasPrev: prev >= 0}
	for i, v := range vals {
		if v < 0 {
			continue
		}
		w.Daily[i], w.Has[i] = v, true
		w.Days++
		w.Mean += v
		if v > snapshot.WHODayPM25 {
			w.DaysOver++
		}
	}
	w.Mean /= float64(w.Days)
	return w
}

func rankingFixture(first time.Time) *snapshot.Snapshot {
	area := func(slug, kind, bg, en string, w *snapshot.Week) snapshot.AreaMeta {
		return snapshot.AreaMeta{Slug: slug, Kind: kind, NameBG: bg, NameEN: en, Covered: true, SensorCount: 5,
			Values: map[string]float64{"P2": 10}, Week: w}
	}
	known := map[string]snapshot.AreaMeta{}
	for _, m := range []snapshot.AreaMeta{
		area("sofia", "city", "София", "Sofia", week(first, 27.5, 10, 20, 30, -1, 20, 20, 20)), // 20.0
		area("plovdiv", "city", "Пловдив", "Plovdiv", week(first, 20, 30, 30, 30, 30, 30, 30, 30.7)),
		area("botevgrad", "town", "Ботевград", "Botevgrad", week(first, -1, 5, 5, 5, 5, 5, 5, 5)),
		area("varna", "city", "Варна", "Varna", week(first, 8.02, 8, 8, 8, 8, 8, 8, 8)),
		area("shumen", "city", "Шумен", "Shumen", nil),
		area("dobrich", "city", "Добрич", "Dobrich", nil),
		area("mladost", "neighbourhood", "Младост", "Mladost", week(first, 1, 99, 99, 99, 99, 99, 99, 99)),
		area("sofia-oblast", "oblast", "Софийска", "Sofia Province", week(first, 1, 98, 98, 98, 98, 98, 98, 98)),
	} {
		known[m.Slug] = m
	}
	return &snapshot.Snapshot{GeneratedAt: first.Add(8 * 24 * time.Hour), KnownSlugs: known}
}

var (
	rankRowRe = regexp.MustCompile(`(?s)<tr>\s*<td class="num ranking-pos">.*?</tr>`)
)

func plain(s string) string {
	return strings.Join(strings.Fields(html.UnescapeString(anyTag.ReplaceAllString(s, " "))), " ")
}

func TestRankingRowsAndCopy(t *testing.T) {
	rr := renderer(t, rankingFixture(rankDay(2026, 12, 18)))
	for _, c := range []struct {
		path, title, desc, h1 string
		rows, text            []string
	}{
		{"/ranking",
			"Класация на градовете по замърсяване на въздуха | Канарче",
			"Кои градове в България са с най-високи стойности на ФПЧ2.5 през последните 7 дни. Стойности по дни и промяна спрямо предишните 7 дни.",
			"Класация на градовете по замърсяване на въздуха",
			[]string{"1 Пловдив 30,1 7 от 7 +10,1", "2 София 20,0 5 от 6 −7,5", "3 Варна 8,0 0 от 7 0,0", "4 Ботевград 5,0 0 от 7 няма данни"},
			[]string{
				"Градовете са подредени по средната стойност на ФПЧ2.5 за последните 7 пълни дни, от 18 до 24 декември 2026 г. Най-високата стойност е отгоре. Класацията се обновява веднъж на ден.",
				"№ Град Средно за 7 дни, µg/m³ По дни Дни над 15 µg/m³ Спрямо предишните 7 дни",
				"Как да четете класацията",
				"Линията показва средната стойност за всеки от 7-те дни. Всички линии са в еднакъв мащаб. Пунктирът е на 15 µg/m³. Това е препоръката на СЗО за средна стойност за 24 часа.",
				"Използваме граждански сензори. Където те не са достатъчно, използваме станциите на ИАОС. Стойностите от граждански сензори са ориентировъчни.",
				"Град влиза в класацията, когато има достатъчно данни за поне 6 от 7-те дни. Сега извън нея са Добрич, Шумен.",
			}},
		{"/en/ranking",
			"Air pollution ranking of Bulgarian cities | Kanarche",
			"Which cities in Bulgaria had the highest PM2.5 over the last 7 days. Daily values and the change from the previous 7 days.",
			"Air pollution ranking of Bulgarian cities",
			[]string{"1 Plovdiv 30.1 7 of 7 +10.1", "2 Sofia 20.0 5 of 6 −7.5", "3 Varna 8.0 0 of 7 0.0", "4 Botevgrad 5.0 0 of 7 no data"},
			[]string{
				"Cities are ordered by average PM2.5 over the last 7 full days, from 18 to 24 December 2026. The highest value is at the top. The ranking is updated once a day.",
				"No. City 7-day average, µg/m³ By day Days above 15 µg/m³ Change from previous 7 days",
				"How to read the ranking",
				"The line shows the average for each of the 7 days. All lines use the same scale. The dashed line is at 15 µg/m³. This is the WHO guideline for a 24-hour average.",
				"We use citizen sensors. Where there are not enough of them, we use the IAOS stations. Values from citizen sensors are indicative.",
				"A city enters the ranking when it has enough data for at least 6 of the 7 days. Not in it now: Dobrich, Shumen.",
			}},
	} {
		rec := fetch(t, rr, c.path)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d, want 200", c.path, rec.Code)
		}
		body := rec.Body.String()
		if got := html.UnescapeString(pageTitle(t, body)); got != c.title {
			t.Errorf("%s title %q", c.path, got)
		}
		if got := html.UnescapeString(pageDescription(t, body)); got != c.desc {
			t.Errorf("%s description %q", c.path, got)
		}
		if !strings.Contains(body, `<h1 class="t-title">`+c.h1+`</h1>`) || strings.Count(body, "<h1") != 1 {
			t.Errorf("%s: wrong h1", c.path)
		}
		if strings.Contains(body, `content="noindex"`) {
			t.Errorf("%s is noindex", c.path)
		}
		var rows []string
		for _, r := range rankRowRe.FindAllString(body, -1) {
			rows = append(rows, plain(r))
		}
		if strings.Join(rows, "\n") != strings.Join(c.rows, "\n") {
			t.Errorf("%s rows:\n%s\nwant:\n%s", c.path, strings.Join(rows, "\n"), strings.Join(c.rows, "\n"))
		}
		text := plain(body)
		for _, want := range c.text {
			if !strings.Contains(text, want) {
				t.Errorf("%s lacks %q", c.path, want)
			}
		}
	}
}

// All lines share one scale, a day without data breaks the line, and the label carries the values.
func TestRankingSparkline(t *testing.T) {
	body := fetch(t, renderer(t, rankingFixture(rankDay(2026, 12, 18))), "/ranking").Body.String()
	rows := rankRowRe.FindAllString(body, -1)
	if len(rows) != 4 {
		t.Fatalf("%d rows, want 4", len(rows))
	}
	who := regexp.MustCompile(`class="ranking-who" d="([^"]+)"`)
	for _, r := range rows[1:] {
		if a, b := who.FindString(rows[0]), who.FindString(r); a == "" || a != b {
			t.Errorf("dashed lines differ: %q and %q", a, b)
		}
	}
	line := func(r string) string {
		m := regexp.MustCompile(`class="ranking-line" d="([^"]+)"`).FindStringSubmatch(r)
		if m == nil {
			t.Fatalf("no line in %s", r)
		}
		return m[1]
	}
	if n := strings.Count(line(rows[0]), "M"); n != 1 {
		t.Errorf("full week has %d segments, want 1", n)
	}
	if n := strings.Count(line(rows[1]), "M"); n != 2 {
		t.Errorf("week with a gap has %d segments, want 2", n)
	}
	if want := `aria-label="10,0; 20,0; 30,0; няма данни; 20,0; 20,0; 20,0 µg/m³"`; !strings.Contains(html.UnescapeString(rows[1]), want) {
		t.Errorf("label: want %s in %s", want, rows[1])
	}
}

func TestRankingDateRange(t *testing.T) {
	for _, c := range []struct {
		first  time.Time
		bg, en string
	}{
		{rankDay(2026, 11, 28), "от 28 ноември до 4 декември 2026 г.", "from 28 November to 4 December 2026."},
		{rankDay(2026, 12, 28), "от 28 декември 2026 г. до 3 януари 2027 г.", "from 28 December 2026 to 3 January 2027."},
	} {
		rr := renderer(t, rankingFixture(c.first))
		for path, want := range map[string]string{"/ranking": c.bg, "/en/ranking": c.en} {
			if text := plain(fetch(t, rr, path).Body.String()); !strings.Contains(text, want) {
				t.Errorf("%s lacks %q", path, want)
			}
		}
	}
}

func TestRankingWithoutLeftOutCities(t *testing.T) {
	snap := rankingFixture(rankDay(2026, 12, 18))
	delete(snap.KnownSlugs, "shumen")
	delete(snap.KnownSlugs, "dobrich")
	rr := renderer(t, snap)
	for path, bad := range map[string]string{"/ranking": "Сега извън нея", "/en/ranking": "Not in it now"} {
		if strings.Contains(fetch(t, rr, path).Body.String(), bad) {
			t.Errorf("%s names left-out cities with none left out", path)
		}
	}
}

func TestRankingWithOneLeftOutCity(t *testing.T) {
	snap := rankingFixture(rankDay(2026, 12, 18))
	delete(snap.KnownSlugs, "shumen")
	rr := renderer(t, snap)
	for path, want := range map[string]string{"/ranking": "Сега извън нея е Добрич.", "/en/ranking": "Not in it now: Dobrich."} {
		if text := plain(fetch(t, rr, path).Body.String()); !strings.Contains(text, want) {
			t.Errorf("%s lacks %q", path, want)
		}
	}
}

func TestRankingHeadSitemapAndLinks(t *testing.T) {
	rr := renderer(t, rankingFixture(rankDay(2026, 12, 18)))
	sitemap := fetch(t, rr, "/sitemap.xml").Body.String()
	for _, c := range []struct{ pre, home, link string }{
		{"", "/", "Класация на градовете за последните 7 дни"},
		{"/en", "/en/", "City ranking for the last 7 days"},
	} {
		path := c.pre + "/ranking"
		body := fetch(t, rr, path).Body.String()
		for _, want := range []string{
			`<link rel="canonical" href="` + testBaseURL + path + `"`,
			`hreflang="bg" href="` + testBaseURL + `/ranking"`,
			`hreflang="en" href="` + testBaseURL + `/en/ranking"`,
			`hreflang="x-default" href="` + testBaseURL + `/ranking"`,
		} {
			if !strings.Contains(body, want) {
				t.Errorf("%s lacks %s", path, want)
			}
		}
		// The page changes on the day after the last ranked day.
		if want := "<loc>" + testBaseURL + path + "</loc>\n    <lastmod>2026-12-25</lastmod>"; !strings.Contains(sitemap, want) {
			t.Errorf("sitemap lacks %s", want)
		}
		for _, from := range []string{c.home, c.pre + "/areas"} {
			if want := `<a class="link" href="` + path + `">` + c.link + `</a>`; !strings.Contains(fetch(t, rr, from).Body.String(), want) {
				t.Errorf("%s lacks %s", from, want)
			}
		}
	}
	if !strings.Contains(fetch(t, rr, "/llms.txt").Body.String(), "("+testBaseURL+"/ranking)") {
		t.Error("llms.txt does not link /ranking")
	}
}

// The first minutes after a restart have no daily series: the page asks to retry and nothing points to it.
func TestRankingWithoutData(t *testing.T) {
	snap := rankingFixture(rankDay(2026, 12, 18))
	for slug, m := range snap.KnownSlugs {
		m.Week = nil
		snap.KnownSlugs[slug] = m
	}
	rr := renderer(t, snap)
	if rec := fetch(t, rr, "/ranking"); rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Retry-After") == "" {
		t.Errorf("status %d, Retry-After %q", rec.Code, rec.Header().Get("Retry-After"))
	}
	for _, path := range []string{"/", "/areas", "/sitemap.xml"} {
		if strings.Contains(fetch(t, rr, path).Body.String(), "/ranking") {
			t.Errorf("%s points to the ranking without data", path)
		}
	}
}
