package web_test

import (
	"encoding/json"
	"encoding/xml"
	"html"
	"regexp"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"kanarche.eu/internal/snapshot"
	"kanarche.eu/internal/store"
	"kanarche.eu/internal/upstream/eea"
)

// stationReading is a station whose metrics all have hourly values up to last. Device ids count from firstID.
func stationReading(last time.Time, firstID int64, values map[string]float64) snapshot.StationReading {
	r := snapshot.StationReading{
		Values: values, Times: map[string]time.Time{}, Faulty: map[string]bool{},
		LastSeen: last, LastReading: last, Day24Mean: map[string]float64{},
		Hours: map[string][]store.Point{}, Last: map[string]store.OfficialLast{},
	}
	for i, m := range []string{"P1", "P2", "NO2", "O3", "SO2", "C6H6", "CO"} {
		v, ok := values[m]
		if !ok {
			continue
		}
		r.Times[m] = last
		r.Last[m] = store.OfficialLast{SensorID: firstID + int64(i), Time: last}
		for h := 30; h >= 0; h-- {
			r.Hours[m] = append(r.Hours[m], store.Point{Time: last.Add(-time.Duration(h) * time.Hour), Value: v + float64(h%5)})
		}
		if m == "P1" || m == "P2" {
			r.Day24Mean[m] = v + 2
		}
	}
	return r
}

// stationSnapshot has fresh data at Druzhba (PM10 and gases), Mladost (both PM), Hipodruma (gases only) and Shumen,
// a last reading 20 hours ago at Nadezhda and 31 days ago at Pavlovo, and no data anywhere else.
func stationSnapshot() *snapshot.Snapshot {
	snap := factsSnapshot()
	now := time.Now().Truncate(time.Hour)
	snap.GeneratedAt = now
	city := func(slug, bg, en string) {
		m := snap.KnownSlugs[slug]
		m.Slug, m.Kind, m.NameBG, m.NameEN = slug, "city", bg, en
		snap.KnownSlugs[slug] = m
	}
	for _, c := range [][3]string{
		{"sofia", "София", "Sofia"}, {"burgas", "Бургас", "Burgas"}, {"varna", "Варна", "Varna"}, {"plovdiv", "Пловдив", "Plovdiv"},
		{"vidin", "Видин", "Vidin"}, {"vratsa", "Враца", "Vratsa"}, {"shumen", "Шумен", "Shumen"}, {"kardzhali", "Кърджали", "Kardzhali"},
		{"ruse", "Русе", "Ruse"}, {"stara-zagora", "Стара Загора", "Stara Zagora"}, {"blagoevgrad", "Благоевград", "Blagoevgrad"},
		{"lovech", "Ловеч", "Lovech"}, {"sliven", "Сливен", "Sliven"}, {"dobrich", "Добрич", "Dobrich"}, {"smolyan", "Смолян", "Smolyan"},
		{"pernik", "Перник", "Pernik"}, {"pleven", "Плевен", "Pleven"},
	} {
		city(c[0], c[1], c[2])
	}
	snap.KnownSlugs["iskar"] = snapshot.AreaMeta{Slug: "iskar", Kind: "neighbourhood", NameBG: "Искър", NameEN: "Iskar",
		ParentSlug: "sofia", CentroidLon: 23.4, CentroidLat: 42.65, Covered: true, Stations: []string{"BG0052A"}}

	last := now.Add(-3 * time.Hour)
	snap.StationReadings = map[string]snapshot.StationReading{
		"BG0052A": stationReading(last, 9001, map[string]float64{"P1": 14.4, "NO2": 16.5, "O3": 53.5, "SO2": 21.6, "C6H6": 0.8}),
		"BG0079A": stationReading(last, 9101, map[string]float64{"P1": 30, "P2": 12, "NO2": 40}),
		"BG0050A": stationReading(last, 9201, map[string]float64{"NO2": 18, "O3": 44}),
		"BG0038A": stationReading(last, 9301, map[string]float64{"P1": 20, "SO2": 9}),
		"BG0040A": stationReading(now.Add(-20*time.Hour), 9401, map[string]float64{"P1": 77.7, "NO2": 66.6}),
		"BG0073A": {LastReading: now.Add(-31 * 24 * time.Hour), Last: map[string]store.OfficialLast{"P1": {SensorID: 9501, Time: now.Add(-31 * 24 * time.Hour)}}},
	}
	r := snap.StationReadings["BG0052A"]
	r.Near = []snapshot.NearSensor{{SensorID: 13028, P1: 5.5, Km: 0.61}, {SensorID: 3101, P1: 7.1, Km: 0.64}}
	snap.StationReadings["BG0052A"] = r

	snap.Stations = map[string]snapshot.OfficialStation{}
	for code, at := range map[string][2]float64{
		"BG0052A": {23.40, 42.66}, "BG0079A": {23.38, 42.65}, "BG0050A": {23.29, 42.68}, "BG0040A": {23.31, 42.73}, "BG0073A": {23.26, 42.67},
		"BG0038A": {26.93, 43.27}, "BG0084A": {24.60, 43.41}, "BG0045A": {25.98, 43.86}, "BG0076A": {27.83, 43.56}, "BG0053R": {24.74, 41.70},
	} {
		snap.Stations[code] = snapshot.OfficialStation{Code: code, Lon: at[0], Lat: at[1]}
	}
	snap.SensorLocations = map[int64]snapshot.SensorLocation{9001: {Slug: "iskar"}}
	return snap
}

var (
	pageTitleRE = regexp.MustCompile(`(?s)<title>(.*?)</title>`)
	pageDescRE  = regexp.MustCompile(`<meta name="description" content="([^"]*)"`)
	pageH1RE    = regexp.MustCompile(`(?s)<h1[^>]*>(.*?)</h1>`)
	pageMainRE  = regexp.MustCompile(`(?s)<main.*</main>`)
	spacesRE    = regexp.MustCompile(`\s+`)
)

func firstGroup(re *regexp.Regexp, body string) string {
	if m := re.FindStringSubmatch(body); m != nil {
		return html.UnescapeString(m[1])
	}
	return ""
}

// mainText is the visible and spoken text of <main> on one line.
func mainText(body string) string {
	return strings.TrimSpace(spacesRE.ReplaceAllString(html.UnescapeString(tagRE.ReplaceAllString(pageMainRE.FindString(body), " ")), " "))
}

func TestEveryStationPageRendersInBothLanguages(t *testing.T) {
	rr := renderer(t, stationSnapshot())
	titles, descs := map[string]string{}, map[string]string{}
	for _, code := range eea.StationCodes() {
		info, _ := eea.LookupStationInfo(code)
		for _, prefix := range []string{"", "/en"} {
			path := prefix + "/station/" + info.Slug
			rec := fetch(t, rr, path)
			if rec.Code != 200 {
				t.Errorf("%s = %d, want 200", path, rec.Code)
				continue
			}
			body := rec.Body.String()
			title, desc := firstGroup(pageTitleRE, body), firstGroup(pageDescRE, body)
			if n := utf8.RuneCountInString(title); n > 60 || n < 20 {
				t.Errorf("%s: title %q has %d characters", path, title, n)
			}
			if n := utf8.RuneCountInString(desc); n < 70 || n > 160 {
				t.Errorf("%s: description %q has %d characters", path, desc, n)
			}
			if other := titles[title]; other != "" {
				t.Errorf("%s and %s share the title %q", path, other, title)
			}
			if other := descs[desc]; other != "" {
				t.Errorf("%s and %s share the description %q", path, other, desc)
			}
			titles[title], descs[desc] = path, path
			if strings.Contains(body, "{") && regexp.MustCompile(`\{[a-z_]+\}`).MatchString(mainText(body)+title+desc) {
				t.Errorf("%s prints an unfilled placeholder", path)
			}
			for _, want := range []string{
				`<link rel="canonical" href="https://airbg.org` + path + `"`,
				`hreflang="bg" href="https://airbg.org/station/` + info.Slug + `"`,
				`hreflang="en" href="https://airbg.org/en/station/` + info.Slug + `"`,
				`hreflang="x-default" href="https://airbg.org/station/` + info.Slug + `"`,
			} {
				if noindexed(body, "") {
					break // a page without data declares no canonical, like every other noindex page
				}
				if !strings.Contains(body, want) {
					t.Errorf("%s lacks %s", path, want)
				}
			}
		}
	}
}

func TestUnknownStationIs404(t *testing.T) {
	rr := renderer(t, stationSnapshot())
	for _, path := range []string{"/station/no-such-station", "/en/station/BG0052A"} {
		if code := fetch(t, rr, path).Code; code != 404 {
			t.Errorf("%s = %d, want 404", path, code)
		}
	}
	if code := fetch(t, renderer(t, nil), "/station/sofia-druzhba").Code; code != 503 {
		t.Errorf("without a snapshot = %d, want 503", code)
	}
}

func TestStationCopyIsTheApprovedCopy(t *testing.T) {
	rr := renderer(t, stationSnapshot())
	sofia, err := time.LoadLocation("Europe/Sofia")
	if err != nil {
		t.Fatal(err)
	}
	last := time.Now().Truncate(time.Hour).Add(-3 * time.Hour).In(sofia)
	for _, c := range []struct{ path, title, desc, h1 string }{
		{"/station/sofia-druzhba", "Станция Дружба, София: качество на въздуха | Канарче",
			"ФПЧ10 на станция Дружба в София е 14,4 µg/m³ към " + last.Format("02.01, 15:04") + " ч. Официални измервания на ИАОС с графика за 24 часа и 7 дни.",
			"Измервателна станция Дружба, София"},
		{"/en/station/sofia-druzhba", "Druzhba station, Sofia: air quality | Kanarche",
			"PM10 at Druzhba station in Sofia is 14.4 µg/m³ at " + last.Format("15:04") + " on " + last.Format("Jan 2") + ". Official ExEA measurements with a 24 hour and 7 day chart.",
			"Druzhba monitoring station, Sofia"},
		{"/station/varna-chayka", "Станция Чайка, Варна: качество на въздуха | Канарче",
			"Официални измервания на ИАОС от станция Чайка във Варна: последни стойности и графика за 24 часа и 7 дни.", "Измервателна станция Чайка, Варна"},
		{"/station/vratsa-railway-station", "Станция Жп гара, Враца: качество на въздуха | Канарче",
			"Официални измервания на ИАОС от станция Жп гара във Враца: последни стойности и графика за 24 часа и 7 дни.", "Измервателна станция Жп гара, Враца"},
		// The English name already ends in "station".
		{"/en/station/vratsa-railway-station", "Railway station, Vratsa: air quality | Kanarche",
			"Official ExEA measurements from Railway station in Vratsa: latest values and a 24 hour and 7 day chart.", "Railway station, Vratsa"},
		// The station carries the city's name.
		{"/station/vidin", "Станция Видин: качество на въздуха | Канарче",
			"Официални измервания на ИАОС от станция Видин: последни стойности и графика за 24 часа и 7 дни.", "Измервателна станция Видин"},
		{"/en/station/nesebar", "Nesebar station: air quality | Kanarche",
			"Official ExEA measurements from Nesebar station: latest values and a 24 hour and 7 day chart.", "Nesebar monitoring station"},
		// A town without a city page still names the town.
		{"/station/devnya-izvorite", "Станция Изворите, Девня: качество на въздуха | Канарче",
			"Официални измервания на ИАОС от станция Изворите в Девня: последни стойности и графика за 24 часа и 7 дни.", "Измервателна станция Изворите, Девня"},
		{"/station/rozhen", "Станция Рожен: качество на въздуха | Канарче",
			"Официални измервания на ИАОС от станция Рожен: последни стойности и графика за 24 часа и 7 дни.", "Измервателна станция Рожен"},
		{"/stations", "Станции за качество на въздуха в България | Канарче",
			"Показваме данни от 32 официални станции на ИАОС. Всяка има страница с последните стойности и графика.", "Официални станции за качество на въздуха"},
		{"/en/stations", "Air quality stations in Bulgaria | Kanarche",
			"We show data from 32 official ExEA stations. Each has a page with its latest values and a chart.", "Official air quality stations"},
	} {
		body := fetch(t, rr, c.path).Body.String()
		if got := firstGroup(pageTitleRE, body); got != c.title {
			t.Errorf("%s title = %q, want %q", c.path, got, c.title)
		}
		if got := firstGroup(pageDescRE, body); got != c.desc {
			t.Errorf("%s description = %q, want %q", c.path, got, c.desc)
		}
		if got := firstGroup(pageH1RE, body); got != c.h1 {
			t.Errorf("%s h1 = %q, want %q", c.path, got, c.h1)
		}
	}
}

func TestStationPageShowsTheCurrentValues(t *testing.T) {
	body := fetch(t, renderer(t, stationSnapshot()), "/station/sofia-druzhba").Body.String()
	text := mainText(body)
	for _, want := range []string{
		"Официална станция на ИАОС. Градска фонова станция. Код BG0052A.",
		"14,4", "Азотен диоксид 16,5", "Бензен 0,8", "без клас в европейския индекс",
		"Средната стойност за последните 24 часа е 16,4 µg/m³ за ФПЧ10. Насоката на СЗО от 2021 г. за 24 часа е 45 µg/m³ за ФПЧ10.",
		"СЗО и ЕС 2030 45", "Средни часови стойности за часа от", "Данните от официалните станции пристигат с няколко часа закъснение.",
		"Граждански сензори наблизо", "Сензор 13028 5,5 0,6 км",
		"Официални станции в София", "Дружба градска фонова станция тази станция", "Младост градска транспортна станция",
		"Качество на въздуха в район Искър", "Качество на въздуха в София", "Всички официални станции",
		"Адрес", "Измерва ФПЧ10, азотен диоксид, озон, серен диоксид, бензен",
		"Градска фонова станция. Мястото е избрано така, че да отчита общото ниво от всички източници, без един да преобладава.",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("page lacks %q in\n%s", want, text)
		}
	}
	for _, want := range []string{
		`data-sensor-map="{&#34;C6H6&#34;:9006,&#34;NO2&#34;:9003,&#34;O3&#34;:9004,&#34;P1&#34;:9001,&#34;SO2&#34;:9005}"`,
		`data-metric="P1"`, `data-metrics="P1,NO2,O3,SO2,C6H6"`, `data-area-metrics="P1,NO2,O3,SO2,C6H6"`,
		`href="/#sensor=9001"`, `href="/#sensor=13028"`, `href="/area/iskar"`, `href="/area/sofia"`, `href="/station/sofia-mladost"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %s", want)
		}
	}
	// Four scales with a needle: PM10, NO2, O3 and SO2. Benzene has no bands.
	if n := strings.Count(body, `class="aq-needle"`); n != 4 {
		t.Errorf("%d needles, want 4", n)
	}
	if n := strings.Count(body, `class="aq-mini"`); n != 4 {
		t.Errorf("%d small lines, want one per gas", n)
	}
	if strings.Contains(fetch(t, renderer(t, stationSnapshot()), "/en/station/sofia-druzhba").Body.String(), "Address") {
		t.Error("the English page prints the Bulgarian address")
	}
}

// A value over 13 hours old is not shown as current. The limit itself still is.
func TestStationPageHidesValuesOver13Hours(t *testing.T) {
	for _, c := range []struct {
		age  time.Duration
		show bool
	}{{13*time.Hour - time.Minute, true}, {13*time.Hour + time.Minute, false}} {
		snap := stationSnapshot()
		snap.StationReadings["BG0040A"] = stationReading(time.Now().Add(-c.age), 9401, map[string]float64{"P1": 77.7, "NO2": 66.6})
		body := fetch(t, renderer(t, snap), "/station/sofia-nadezhda").Body.String()
		text := mainText(body)
		for _, value := range []string{"77,7", "66,6"} {
			if strings.Contains(text, value) != c.show {
				t.Errorf("age %v: %s shown = %v, want %v", c.age, value, !c.show, c.show)
			}
		}
		if strings.Contains(firstGroup(pageDescRE, body), "77,7") != c.show {
			t.Errorf("age %v: description = %q", c.age, firstGroup(pageDescRE, body))
		}
		if strings.Contains(body, `class="aq-needle"`) != c.show {
			t.Errorf("age %v: needle shown = %v, want %v", c.age, !c.show, c.show)
		}
		if strings.Contains(text, "В момента няма нови данни от тази станция.") == c.show ||
			strings.Contains(text, "Последно измерване:") == c.show {
			t.Errorf("age %v: wrong notice in\n%s", c.age, text)
		}
		if noindexed(body, "") {
			t.Errorf("age %v: page is noindex", c.age)
		}
	}
}

// A faulty device's value is no measurement.
func TestStationPageHidesFaultyValues(t *testing.T) {
	snap := stationSnapshot()
	r := snap.StationReadings["BG0052A"]
	r.Faulty = map[string]bool{"P1": true}
	snap.StationReadings["BG0052A"] = r
	body := fetch(t, renderer(t, snap), "/station/sofia-druzhba").Body.String()
	if strings.Contains(mainText(body), "14,4") || strings.Contains(firstGroup(pageDescRE, body), "14,4") {
		t.Error("a faulty value is shown")
	}
}

func TestStationPageWithGasesOnly(t *testing.T) {
	body := fetch(t, renderer(t, stationSnapshot()), "/station/sofia-hipodruma").Body.String()
	text := mainText(body)
	if strings.Contains(text, "Средно за последните 24 часа") || strings.Contains(body, "aq-now__val") {
		t.Error("a station without PM shows a PM block")
	}
	for _, want := range []string{"Азотен диоксид 18,0", "Средни часови стойности за часа от"} {
		if !strings.Contains(text, want) {
			t.Errorf("page lacks %q in\n%s", want, text)
		}
	}
	if !strings.Contains(body, `data-metric="NO2"`) {
		t.Error("the chart does not start on a metric the station measures")
	}
}

func TestStationPageWithBothPMMetrics(t *testing.T) {
	text := mainText(fetch(t, renderer(t, stationSnapshot()), "/station/sofia-mladost").Body.String())
	for _, want := range []string{"ФПЧ10 30,0", "ФПЧ2.5 12,0", "СЗО 15", "ЕС 2030 25"} {
		if !strings.Contains(text, want) {
			t.Errorf("page lacks %q in\n%s", want, text)
		}
	}
}

func TestSingleStationCityListsTheNearestStations(t *testing.T) {
	body := fetch(t, renderer(t, stationSnapshot()), "/station/shumen").Body.String()
	text := mainText(body)
	if strings.Contains(text, "Официални станции в") {
		t.Error("the only station of a city lists the city's stations")
	}
	i := strings.Index(text, "Най-близки официални станции")
	if i < 0 {
		t.Fatalf("no nearest stations in\n%s", text)
	}
	a, b := strings.Index(text[i:], "Хан Аспарух, Добрич"), strings.Index(text[i:], "Възраждане, Русе")
	if a < 0 || b < a {
		t.Errorf("nearest stations out of order in %s", text[i:])
	}
	if strings.Contains(body, `href="/#sensor=9301"`) {
		t.Error("the map link names a sensor the map does not know")
	}
}

// 30 days without data: noindex and no sitemap entry. Otherwise the entry carries the day of the last measurement.
func TestStationWithoutDataFor30DaysIsNoindexAndNotInTheSitemap(t *testing.T) {
	snap := stationSnapshot()
	doc, get := guardSitemap(t, snap)
	lastmod := map[string]string{}
	for _, u := range doc.URLs {
		lastmod[u.Loc] = u.LastMod
	}
	indexable := 0
	for _, code := range eea.StationCodes() {
		info, _ := eea.LookupStationInfo(code)
		last := snap.StationReadings[code].LastReading
		want := !last.IsZero() && snap.GeneratedAt.Sub(last) <= 30*24*time.Hour
		if want {
			indexable++
		}
		for _, path := range []string{"/station/" + info.Slug, "/en/station/" + info.Slug} {
			body, header, _ := get(path)
			if noindexed(body, header) == want {
				t.Errorf("%s: noindex = %v, want %v", path, want, !want)
			}
			day, listed := lastmod["https://airbg.org"+path]
			if listed != want {
				t.Errorf("%s: in sitemap = %v, want %v", path, listed, want)
			}
			if listed && day != last.UTC().Format("2006-01-02") {
				t.Errorf("%s: lastmod = %q, want the day of the last measurement", path, day)
			}
		}
	}
	if indexable != 5 {
		t.Errorf("%d indexable stations in the fixture, want 5", indexable)
	}
	if _, ok := lastmod["https://airbg.org/stations"]; !ok {
		t.Error("/stations is not in the sitemap")
	}
}

func TestStationsHubListsEveryStation(t *testing.T) {
	rr := renderer(t, stationSnapshot())
	for _, prefix := range []string{"", "/en"} {
		body := fetch(t, rr, prefix+"/stations").Body.String()
		for _, code := range eea.StationCodes() {
			info, _ := eea.LookupStationInfo(code)
			if !strings.Contains(body, `href="`+prefix+`/station/`+info.Slug+`"`) {
				t.Errorf("%s/stations lacks %s", prefix, info.Slug)
			}
		}
	}
	var got []string
	for _, m := range regexp.MustCompile(`(?s)<h2[^>]*>(.*?)</h2>`).FindAllStringSubmatch(pageMainRE.FindString(fetch(t, rr, "/stations").Body.String()), -1) {
		got = append(got, m[1])
	}
	if len(got) != 23 || strings.Join(got[:5], " ") != "София Бургас Варна Пловдив Благоевград" || got[22] != "Други" {
		t.Errorf("cities = %q", got)
	}
}

func TestStationStructuredDataMatchesTheVisibleBreadcrumb(t *testing.T) {
	rr := renderer(t, stationSnapshot())
	for path, want := range map[string]string{
		"/station/sofia-druzhba":    "Карта › Станции › Дружба",
		"/en/station/sofia-druzhba": "Map › Stations › Druzhba",
		"/stations":                 "Карта › Станции",
	} {
		body := fetch(t, rr, path).Body.String()
		var graph struct {
			Graph []struct {
				Type  string `json:"@type"`
				Name  string
				Items []struct{ Name, Item string } `json:"itemListElement"`
				Geo   struct{ Latitude, Longitude float64 }
				In    struct {
					Name, URL string
					In        struct{ Name string } `json:"containedInPlace"`
				} `json:"containedInPlace"`
			} `json:"@graph"`
		}
		raw := regexp.MustCompile(`(?s)<script type="application/ld\+json"[^>]*>(.*?)</script>`).FindStringSubmatch(body)
		if raw == nil {
			t.Fatalf("%s has no structured data", path)
		}
		if err := json.Unmarshal([]byte(raw[1]), &graph); err != nil {
			t.Fatal(err)
		}
		var names []string
		place := false
		for _, n := range graph.Graph {
			switch n.Type {
			case "BreadcrumbList":
				for _, i := range n.Items {
					names = append(names, i.Name)
				}
			case "Place":
				place = true
				if n.Geo.Latitude != 42.66 || n.Geo.Longitude != 23.40 || n.In.URL == "" || n.In.In.Name == "" {
					t.Errorf("%s: place = %+v", path, n)
				}
			}
		}
		if got := strings.Join(names, " › "); got != want {
			t.Errorf("%s: BreadcrumbList = %q, want %q", path, got, want)
		}
		var visible []string
		nav := regexp.MustCompile(`(?s)<nav class="breadcrumb".*?</nav>`).FindString(body)
		for _, li := range regexp.MustCompile(`(?s)<li[^>]*>(.*?)</li>`).FindAllStringSubmatch(nav, -1) {
			visible = append(visible, strings.TrimSpace(html.UnescapeString(tagRE.ReplaceAllString(li[1], ""))))
		}
		if got := strings.Join(visible, " › "); got != want {
			t.Errorf("%s: visible breadcrumb = %q, want %q", path, got, want)
		}
		if place != strings.Contains(path, "/station/") {
			t.Errorf("%s: Place node = %v", path, place)
		}
	}
}

func TestStationPagesAreLinked(t *testing.T) {
	rr := renderer(t, officialSnapshot())
	table := officialTableRE.FindString(fetch(t, rr, "/en/area/shumen").Body.String())
	for _, want := range []string{`href="/en/station/shumen"`, `href="/en/station/sofia-hipodruma"`} {
		if !strings.Contains(table, want) {
			t.Errorf("the area table lacks %s", want)
		}
	}
	for path, want := range map[string]string{"/": `<a href="/stations">Станции</a>`, "/en/about": `<a href="/en/stations">Stations</a>`} {
		if foot := footerOf(t, fetch(t, rr, path).Body.String()); !strings.Contains(foot, want) {
			t.Errorf("%s: footer lacks %s", path, want)
		}
	}
}

// The page's SVG is well-formed XML, like the rest of the site's.
func TestStationSVGIsWellFormed(t *testing.T) {
	body := fetch(t, renderer(t, stationSnapshot()), "/station/sofia-mladost").Body.String()
	svgs := regexp.MustCompile(`(?s)<svg.*?</svg>`).FindAllString(pageMainRE.FindString(body), -1)
	if len(svgs) < 6 {
		t.Fatalf("%d SVGs in the page", len(svgs))
	}
	for _, s := range svgs {
		if err := xml.Unmarshal([]byte(s), new(struct{})); err != nil {
			t.Errorf("%v in %s", err, s)
		}
	}
}
