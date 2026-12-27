package web_test

import (
	"encoding/json"
	"html"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"kanarche.eu/internal/i18n"
	"kanarche.eu/internal/snapshot"
	"kanarche.eu/internal/store"
	"kanarche.eu/internal/web"
)

var pollenHubCities = [][3]string{
	{"sofia", "София", "Sofia"}, {"plovdiv", "Пловдив", "Plovdiv"}, {"varna", "Варна", "Varna"}, {"burgas", "Бургас", "Burgas"},
	{"ruse", "Русе", "Ruse"}, {"stara-zagora", "Стара Загора", "Stara Zagora"}, {"pleven", "Плевен", "Pleven"}, {"blagoevgrad", "Благоевград", "Blagoevgrad"},
}

// pollenHub is a snapshot in which every city has zeros for every plant and day from day0,
// then change edits the map of means, keyed "slug/species/day index".
func pollenHub(t *testing.T, day0 string, change func(map[string]float64)) *snapshot.Snapshot {
	t.Helper()
	cfg := testConfig(t).Pollen
	first, err := time.Parse(time.DateOnly, day0)
	if err != nil {
		t.Fatal(err)
	}
	days := []string{day0, first.AddDate(0, 0, 1).Format(time.DateOnly), first.AddDate(0, 0, 2).Format(time.DateOnly)}
	snap := &snapshot.Snapshot{GeneratedAt: first.Add(9 * time.Hour), KnownSlugs: map[string]snapshot.AreaMeta{}}
	means := map[string]float64{}
	for _, c := range pollenHubCities {
		snap.KnownSlugs[c[0]] = snapshot.AreaMeta{Slug: c[0], Kind: "city", NameBG: c[1], NameEN: c[2], Covered: true}
		for _, sp := range cfg.Species {
			for _, i := range []string{"0", "1", "2"} {
				means[c[0]+"/"+sp.Name+"/"+i] = 0
			}
		}
	}
	if change != nil {
		change(means)
	}
	var rows []store.AreaPollenDay
	for k, m := range means {
		p := strings.Split(k, "/")
		rows = append(rows, store.AreaPollenDay{Slug: p[0], Species: p[1], Day: days[p[2][0]-'0'], Mean: m, Max: m})
	}
	for slug, v := range snapshot.PollenViewForTesting(rows, cfg, days) {
		if err := snap.SetPollenForTesting(slug, v, cfg, first.Add(9*time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	return snap
}

func pollenHubRenderer(t *testing.T, snap *snapshot.Snapshot, today string) *web.Renderer {
	t.Helper()
	at, err := time.ParseInLocation(time.DateOnly, today, uvZone)
	if err != nil {
		t.Fatal(err)
	}
	rr := renderer(t, snap)
	rr.SetUVClockForTesting(func() time.Time { return at.Add(12 * time.Hour) })
	return rr
}

func pollenHubBody(t *testing.T, snap *snapshot.Snapshot, today, path string) string {
	t.Helper()
	rec := fetch(t, pollenHubRenderer(t, snap, today), path)
	if rec.Code != 200 {
		t.Fatalf("%s: status %d", path, rec.Code)
	}
	return html.UnescapeString(rec.Body.String())
}

var pollenRowPattern = regexp.MustCompile(`(?s)<tr><th scope="row"><a class="link" href="[^"]*/area/([a-z-]+)#pollen">[^<]*</a></th>(.*?)</tr>`)

// pollenHubRows is slug to its three cells as "Level Plant".
func pollenHubRows(body string) map[string][]string {
	out := map[string][]string{}
	tag := regexp.MustCompile(`<[^>]+>`)
	for _, m := range pollenRowPattern.FindAllStringSubmatch(body, -1) {
		for _, cell := range strings.Split(strings.TrimSpace(m[2]), "</td>") {
			if strings.TrimSpace(cell) != "" {
				out[m[1]] = append(out[m[1]], strings.Join(strings.Fields(tag.ReplaceAllString(cell, " ")), " "))
			}
		}
	}
	return out
}

const (
	pollenQuietBG  = "Днес и в следващите два дни нивото е ниско и за шестте растения в големите градове."
	pollenQuietEN  = "Today and over the next two days the level is low for all six plants in the big cities."
	pollenWinterBG = "В поленовия календар за 2026 г. първият прашец е през февруари."
	pollenAskBG    = "<h3>Какво е нивото на прашеца (полени) днес?</h3>"
	pollenLowBG    = "Днес нивото е ниско и за шестте растения в големите градове."
)

func inSeason(m map[string]float64) {
	m["sofia/ragweed/0"], m["sofia/grass/0"] = 12, 9 // both moderate: the earlier plant in the catalogue
	m["sofia/grass/1"] = 60                          // high beats a moderate that comes earlier
	m["sofia/ragweed/1"] = 12
	m["varna/grass/0"] = 5
	m["burgas/birch/2"] = 100
	delete(m, "ruse/olive/0")
}

func TestPollenHubPage(t *testing.T) {
	for _, c := range []struct {
		path, title, desc, h1, first string
		want, sofia, burgas          []string
	}{
		{"/pollen", "Прашец (полени) днес в България по градове | Канарче",
			"Прогноза за цветния прашец (полени) за три дни в големите градове, сезонът на тревите, пелина и амброзията и какво значат нивата.",
			"Прашец (полени) днес в България",
			"Най-високото ниво днес в големите градове е умерено, от амброзия. Нивото за всеки град е в таблицата по-горе.",
			[]string{"вт 11.08", "href=\"/area/sofia#pollen\">София</a>", "За тревите и амброзията умереното започва от 3"},
			[]string{"Умерен Амброзия", "Висок Треви", "Нисък"}, []string{"Нисък", "Нисък", "Висок Бреза"}},
		{"/en/pollen", "Pollen forecast today in Bulgaria by city | Kanarche",
			"Three-day pollen forecast for the big Bulgarian cities, the season for grasses, mugwort and ragweed, and what the levels mean.",
			"Pollen today in Bulgaria",
			"The highest level today in the big cities is moderate, from ragweed. The level for each city is in the table above.",
			[]string{"Tue 11.08", "href=\"/en/area/sofia#pollen\">Sofia</a>", "For grasses and ragweed, moderate starts at 3"},
			[]string{"Moderate Ragweed", "High Grasses", "Low"}, []string{"Low", "Low", "High Birch"}},
	} {
		body := pollenHubBody(t, pollenHub(t, "2026-08-09", inSeason), "2026-08-09", c.path)
		prefix := strings.TrimSuffix(c.path, "/pollen")
		for _, w := range append([]string{"<title>" + c.title + "</title>", `content="` + c.desc + `"`, ">" + c.h1 + "</h1>",
			`rel="canonical" href="` + testBaseURL + prefix + `/pollen"`, `hreflang="x-default" href="` + testBaseURL + `/pollen"`,
			`hreflang="bg" href="` + testBaseURL + `/pollen"`, `hreflang="en" href="` + testBaseURL + `/en/pollen"`,
			"https://allergy-society.bg/pollen-calendar/", "climate-adapt.eea.europa.eu", "https://open-meteo.com/en/docs/air-quality-api"}, c.want...) {
			if !strings.Contains(body, w) {
				t.Errorf("%s: lacks %q", c.path, w)
			}
		}
		if n := len([]rune(c.title)); n > 60 {
			t.Errorf("%s: title has %d characters", c.path, n)
		}
		if n := len([]rune(c.desc)); n < 70 || n > 160 {
			t.Errorf("%s: description has %d characters", c.path, n)
		}
		if strings.Count(body, "<h1") != 1 || strings.Contains(body[strings.Index(body, "<main"):], ` style="`) {
			t.Errorf("%s: want one h1 and no inline style, which the CSP blocks", c.path)
		}
		rows := pollenHubRows(body)
		if len(rows) != 8 {
			t.Errorf("%s: %d city rows, want 8", c.path, len(rows))
		}
		for slug, want := range map[string][]string{"sofia": c.sofia, "burgas": c.burgas} {
			if got := strings.Join(rows[slug], "|"); got != strings.Join(want, "|") {
				t.Errorf("%s %s: %q, want %q", c.path, slug, got, want)
			}
		}
		// A plant without a value today: "low" would claim something nobody forecast.
		if got := rows["ruse"]; len(got) != 3 || !strings.HasPrefix(got[0], "—") || strings.HasPrefix(got[1], "—") {
			t.Errorf("%s ruse: %q, want no value today only", c.path, got)
		}

		visible := uvFAQPattern.FindAllStringSubmatch(body, -1)
		if len(visible) != 6 || visible[0][2] != c.first {
			t.Fatalf("%s: %d questions, first answer %q", c.path, len(visible), visible[0][2])
		}
		pollenFAQMatches(t, c.path, body, visible)
	}
}

// pollenFAQMatches: the JSON-LD questions and answers are the visible ones, in order.
func pollenFAQMatches(t *testing.T, path, body string, visible [][]string) {
	t.Helper()
	var got []string
	crumbs := 0
	for _, n := range ldGraph(t, body) {
		raw, err := json.Marshal(n)
		if err != nil {
			t.Fatal(err)
		}
		var node struct {
			Type string `json:"@type"`
			Main []struct {
				Name   string `json:"name"`
				Answer struct {
					Text string `json:"text"`
				} `json:"acceptedAnswer"`
			} `json:"mainEntity"`
		}
		if err := json.Unmarshal(raw, &node); err != nil {
			t.Fatal(err)
		}
		if node.Type == "BreadcrumbList" {
			crumbs++
		}
		for _, q := range node.Main {
			got = append(got, q.Name+"\n"+q.Answer.Text)
		}
	}
	var want []string
	for _, v := range visible {
		want = append(want, v[1]+"\n"+v[2])
	}
	if crumbs != 1 || strings.Join(got, "\n\n") != strings.Join(want, "\n\n") {
		t.Errorf("%s: %d breadcrumb lists, JSON-LD FAQ\n%s\nvisible\n%s", path, crumbs, strings.Join(got, "\n\n"), strings.Join(want, "\n\n"))
	}
}

func TestPollenHubQuiet(t *testing.T) {
	for _, c := range []struct {
		day    string
		winter bool
	}{{"2026-10-31", false}, {"2026-11-01", true}, {"2026-12-27", true}, {"2027-01-31", true}, {"2027-02-01", false}} {
		body := pollenHubBody(t, pollenHub(t, c.day, nil), c.day, "/pollen")
		if !strings.Contains(body, pollenQuietBG) || strings.Contains(body, `class="pollen-table`) {
			t.Errorf("%s: want the quiet sentence instead of the table", c.day)
		}
		if strings.Contains(body, pollenWinterBG) != c.winter {
			t.Errorf("%s: winter line shown = %v", c.day, !c.winter)
		}
		if n := strings.Count(body, `#pollen">`); n != 8 {
			t.Errorf("%s: %d city links, want 8", c.day, n)
		}
		visible := uvFAQPattern.FindAllStringSubmatch(body, -1)
		if len(visible) != 6 || visible[0][2] != pollenLowBG {
			t.Errorf("%s: %d questions, first %v", c.day, len(visible), visible[0])
		}
		pollenFAQMatches(t, c.day, body, visible)
	}
	if body := pollenHubBody(t, pollenHub(t, "2026-12-27", nil), "2026-12-27", "/en/pollen"); !strings.Contains(body, pollenQuietEN) {
		t.Error("no English quiet sentence")
	}
}

// One moderate value on any of the three days brings the table.
func TestPollenHubTableWhenOnlyALaterDayIsModerate(t *testing.T) {
	for _, day := range []string{"1", "2"} {
		body := pollenHubBody(t, pollenHub(t, "2026-08-09", func(m map[string]float64) { m["pleven/mugwort/"+day] = 10 }), "2026-08-09", "/pollen")
		if strings.Contains(body, pollenQuietBG) || len(pollenHubRows(body)) != 8 {
			t.Errorf("day %s: want the table", day)
		}
		if !strings.Contains(body, "<p>"+pollenLowBG+"</p>") {
			t.Errorf("day %s: the first answer is about today, which is low", day)
		}
	}
}

// Low everywhere, but one value or one city is missing: the page must not say that all is low.
func TestPollenHubMissingValueIsNotLow(t *testing.T) {
	for name, change := range map[string]func(map[string]float64){
		"one value": func(m map[string]float64) { delete(m, "varna/birch/0") },
		"one city": func(m map[string]float64) {
			for k := range m {
				if strings.HasPrefix(k, "varna/") {
					delete(m, k)
				}
			}
		},
	} {
		body := pollenHubBody(t, pollenHub(t, "2026-12-27", change), "2026-12-27", "/pollen")
		if strings.Contains(body, pollenQuietBG) || strings.Contains(body, pollenLowBG) || strings.Contains(body, pollenAskBG) {
			t.Errorf("%s missing: the page says every level is low", name)
		}
		if len(pollenHubRows(body)) == 0 {
			t.Errorf("%s missing: no table", name)
		}
	}
}

// Two cities at the same level: the first answer names the plant that is earlier in the catalogue.
func TestPollenHubAnswerTieBetweenCities(t *testing.T) {
	body := pollenHubBody(t, pollenHub(t, "2026-08-09", func(m map[string]float64) {
		m["sofia/grass/0"], m["blagoevgrad/ragweed/0"] = 5, 5
	}), "2026-08-09", "/pollen")
	if !strings.Contains(body, "е умерено, от амброзия.") {
		t.Error("the answer does not name ragweed")
	}
}

func TestPollenHubWithoutAForecastForToday(t *testing.T) {
	for name, body := range map[string]string{
		"no snapshot": pollenHubBody(t, nil, "2026-08-09", "/pollen"),
		"no forecast": pollenHubBody(t, uvSnapshot(), "2026-08-09", "/pollen"),
		"yesterday's": pollenHubBody(t, pollenHub(t, "2026-08-08", inSeason), "2026-08-09", "/pollen"),
	} {
		for _, gone := range []string{"Прогноза за големите градове", pollenQuietBG, pollenAskBG, `class="pollen-table`} {
			if strings.Contains(body, gone) {
				t.Errorf("%s: has %q", name, gone)
			}
		}
		if n := len(uvFAQPattern.FindAllString(body, -1)); n != 5 {
			t.Errorf("%s: %d questions, want 5", name, n)
		}
		if !strings.Contains(body, "Сезон на прашеца в България") {
			t.Errorf("%s: the season table is gone", name)
		}
	}
}

func TestPollenHubSitemapAndLLMS(t *testing.T) {
	entry := func(rr *web.Renderer, loc string) string {
		body := fetch(t, rr, "/sitemap.xml").Body.String()
		i := strings.Index(body, "<loc>"+testBaseURL+loc+"</loc>")
		if i < 0 {
			t.Fatalf("sitemap lacks %s", loc)
		}
		return body[i : i+strings.Index(body[i:], "</url>")]
	}
	static := entry(renderer(t, uvSnapshot()), "/about")
	static = static[strings.Index(static, "<lastmod>"):strings.Index(static, "</lastmod>")]
	quiet := pollenHubRenderer(t, pollenHub(t, "2026-08-09", nil), "2026-08-09")
	season := pollenHubRenderer(t, pollenHub(t, "2026-08-09", inSeason), "2026-08-09")
	for _, loc := range []string{"/pollen", "/en/pollen"} {
		if got := entry(quiet, loc); !strings.Contains(got, static) {
			t.Errorf("quiet %s: %s, want %s", loc, got, static)
		}
		if got := entry(season, loc); !strings.Contains(got, "<lastmod>2026-08-09</lastmod>") || !strings.Contains(got, `hreflang="en" href="`+testBaseURL+`/en/pollen"`) {
			t.Errorf("season %s: %s", loc, got)
		}
	}
	// The same snapshot a day later is not today's forecast, so the cached body must go.
	season.SetUVClockForTesting(func() time.Time { return time.Date(2026, 8, 10, 12, 0, 0, 0, uvZone) })
	if got := entry(season, "/pollen"); !strings.Contains(got, static) {
		t.Errorf("cached sitemap kept the old lastmod: %s", got)
	}
	if llms := fetch(t, quiet, "/llms.txt").Body.String(); !strings.Contains(llms, "- [Pollen]("+testBaseURL+"/pollen): Three-day pollen forecast") {
		t.Error("llms.txt lacks the pollen entry")
	}
}

func TestPollenHubIsLinked(t *testing.T) {
	rr := renderer(t, pollenHub(t, "2026-08-09", nil))
	for path, want := range map[string]string{
		"/uv":            `<a href="/pollen">Прашец днес</a>`,
		"/en/uv":         `<a href="/en/pollen">Pollen today</a>`,
		"/area/sofia":    `<p class="pollen-more"><a class="link" href="/pollen">Сезон и нива на прашеца</a></p>`,
		"/en/area/sofia": `<p class="pollen-more"><a class="link" href="/en/pollen">Pollen season and levels</a></p>`,
		"/":              `data-pollen-href="/pollen"`,
		"/en/":           `data-t-pollen-info-link-page="Pollen season and levels"`,
	} {
		if !strings.Contains(html.UnescapeString(fetch(t, rr, path).Body.String()), want) {
			t.Errorf("%s lacks %s", path, want)
		}
	}
}

func TestPollenHubCopyHasNoSemicolonsOrDashes(t *testing.T) {
	cat, err := i18n.Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, lang := range []string{"bg", "en"} {
		data, err := os.ReadFile("../i18n/" + lang + ".json")
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]string
		if err := json.Unmarshal(data, &m); err != nil {
			t.Fatal(err)
		}
		n := 0
		for k := range m {
			if strings.HasPrefix(k, "pollen_page.") {
				n++
				if s := cat.T(lang, k); strings.ContainsAny(s, ";–—") {
					t.Errorf("%s %s: %q", lang, k, s)
				}
			}
		}
		if n == 0 {
			t.Errorf("%s: no pollen_page keys", lang)
		}
	}
}

func TestAirPollutionRagweedSeason(t *testing.T) {
	rr := renderer(t, fixture(t))
	for path, want := range map[string]string{
		"/air-pollution":    "Пелинът е най-силен през август, а амброзията през втората половина на август. До средата на септември прашецът от амброзия още е много.",
		"/en/air-pollution": "Mugwort peaks in August, and ragweed in the second half of August. Ragweed pollen is still high until mid September.",
	} {
		if !strings.Contains(html.UnescapeString(fetch(t, rr, path).Body.String()), want) {
			t.Errorf("%s lacks %q", path, want)
		}
	}
}
