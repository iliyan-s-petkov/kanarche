package web_test

import (
	"html"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"

	"kanarche.eu/internal/api"
	"kanarche.eu/internal/i18n"
)

// TestPMPageTitlesAndH1 pins the owner-chosen title core and H1 of each
// explainer page. The title may carry the brand suffix, so only the core is
// matched at the start of <title>.
func TestPMPageTitlesAndH1(t *testing.T) {
	rr := renderer(t, fixture(t))
	cases := []struct{ path, title, h1 string }{
		{"/pm25", "ФПЧ2.5: фини прахови частици във въздуха", "Какво са фини прахови частици ФПЧ2.5?"},
		{"/pm10", "ФПЧ10: фини прахови частици във въздуха", "Какво са фини прахови частици ФПЧ10?"},
		{"/en/pm25", "PM2.5: fine particulate matter in the air", "What is PM2.5, fine particulate matter?"},
		{"/en/pm10", "PM10: particulate matter in the air", "What is PM10, particulate matter?"},
	}
	for _, c := range cases {
		body := fetch(t, rr, c.path).Body.String()
		if !strings.Contains(body, "<title>"+c.title) {
			t.Errorf("%s: title does not start with %q", c.path, c.title)
		}
		if !strings.Contains(body, ">"+c.h1+"</h1>") {
			t.Errorf("%s: h1 %q missing", c.path, c.h1)
		}
	}
}

var pmPages = []struct{ path, metric, other string }{
	{"/pm25", "P2", "/pm10"},
	{"/pm10", "P1", "/pm25"},
	{"/en/pm25", "P2", "/en/pm10"},
	{"/en/pm10", "P1", "/en/pm25"},
}

func TestPMPagesRenderInBothLanguages(t *testing.T) {
	rr := renderer(t, fixture(t))
	for _, c := range pmPages {
		rec := fetch(t, rr, c.path)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d, want 200", c.path, rec.Code)
		}
		body := rec.Body.String()
		prefix := strings.TrimSuffix(strings.TrimSuffix(c.path, "/pm25"), "/pm10")
		wants := []string{
			"<h1", "<title>", `<meta name="description"`,
			`<link rel="canonical" href="https://airbg.org` + c.path + `"`,
			`hreflang="en"`, `hreflang="bg"`,
			`href="` + c.other + `"`,
			`href="` + prefix + `/areas"`,
			`href="` + prefix + `/about-the-data"`,
			`href="https://www.eea.europa.eu/en/topics/in-depth/air-pollution" rel="noopener`,
		}
		for _, want := range wants {
			if !strings.Contains(body, want) {
				t.Errorf("%s: missing %q", c.path, want)
			}
		}
	}
}

func TestPMPagesTitlesDiffer(t *testing.T) {
	rr := renderer(t, fixture(t))
	seen := map[string]string{}
	for _, c := range pmPages {
		body := fetch(t, rr, c.path).Body.String()
		i, j := strings.Index(body, "<title>"), strings.Index(body, "</title>")
		if i < 0 || j < i {
			t.Fatalf("%s: no title", c.path)
		}
		title := body[i:j]
		if prev, dup := seen[title]; dup {
			t.Errorf("%s and %s share title %q", c.path, prev, title)
		}
		seen[title] = c.path
	}
}

func TestPMPagesBandsAreFilled(t *testing.T) {
	rr := renderer(t, fixture(t))
	edges := map[string][]string{}
	for _, s := range api.Scales() {
		if s.Name != "eaqi" {
			continue
		}
		for _, b := range s.Bands {
			if b.Upper != nil {
				edges[s.Metric] = append(edges[s.Metric], strconv.FormatFloat(*b.Upper, 'f', -1, 64))
			}
		}
	}
	for _, c := range pmPages {
		body := fetch(t, rr, c.path).Body.String()
		start := strings.Index(body, "<main")
		if start < 0 {
			t.Fatalf("%s: no <main>", c.path)
		}
		if strings.Contains(body[start:], "{p") {
			t.Errorf("%s: raw placeholder left", c.path)
		}
		if len(edges[c.metric]) != 5 {
			t.Fatalf("%s: %d edges for %s", c.path, len(edges[c.metric]), c.metric)
		}
		for _, e := range edges[c.metric] {
			if !strings.Contains(body[start:], e+" µg/m³") && !strings.Contains(body[start:], e+",") && !strings.Contains(body[start:], e+" и") {
				t.Errorf("%s: band edge %s not rendered", c.path, e)
			}
		}
	}
}

func TestPMPagesCarryJSONLDAndSitemap(t *testing.T) {
	rr := renderer(t, fixture(t))
	for _, c := range pmPages {
		body := fetch(t, rr, c.path).Body.String()
		for _, want := range []string{`"@type":"Article"`, `"@type":"BreadcrumbList"`} {
			if !strings.Contains(body, want) {
				t.Errorf("%s: JSON-LD lacks %s", c.path, want)
			}
		}
	}
	doc := fetchSitemap(t)
	for _, c := range pmPages {
		found := false
		for _, u := range doc.URLs {
			if u.Loc == "https://airbg.org"+c.path {
				found = true
			}
		}
		if !found {
			t.Errorf("sitemap lacks %s", c.path)
		}
	}
}

func TestFooterLinksToPMPages(t *testing.T) {
	rr := renderer(t, fixture(t))
	for prefix, wants := range map[string][]string{"": {`href="/pm25"`, `href="/pm10"`}, "/en": {`href="/en/pm25"`, `href="/en/pm10"`}} {
		body := fetch(t, rr, prefix+"/about-the-data").Body.String()
		for _, want := range wants {
			if !strings.Contains(body, want) {
				t.Errorf("%s/about-the-data lacks link %s", prefix, want)
			}
		}
	}
}

// visibleFAQ returns the questions and plain answers of the folded FAQ.
func visibleFAQ(body string) (questions, answers []string) {
	for _, m := range summaryRe.FindAllStringSubmatch(body, -1) {
		questions = append(questions, html.UnescapeString(m[1]))
	}
	for _, m := range answerRe.FindAllStringSubmatch(body, -1) {
		answers = append(answers, html.UnescapeString(m[1]))
	}
	return questions, answers
}

func TestPMFAQPageMatchesVisibleDetails(t *testing.T) {
	rr := renderer(t, fixture(t))
	for _, c := range pmPages {
		body := fetch(t, rr, c.path).Body.String()
		visibleQ, visibleA := visibleFAQ(body)
		if n := strings.Count(body, `<details class="faq__item">`); n != 4 || len(visibleQ) != 4 || len(visibleA) != 4 {
			t.Errorf("%s: %d details, %d questions, %d answers, want 4 of each", c.path, n, len(visibleQ), len(visibleA))
		}
		pages := 0
		var ldQ, ldA []string
		for _, n := range ldGraph(t, body) {
			if n.Type != "FAQPage" {
				continue
			}
			pages++
			for _, q := range n.MainEntity {
				ldQ = append(ldQ, q.Name)
				ldA = append(ldA, q.AcceptedAnswer.Text)
			}
		}
		if pages != 1 {
			t.Errorf("%s: %d FAQPage nodes, want 1", c.path, pages)
		}
		if !slices.Equal(ldQ, visibleQ) {
			t.Errorf("%s: FAQPage questions %q differ from visible %q", c.path, ldQ, visibleQ)
		}
		if !slices.Equal(ldA, visibleA) {
			t.Errorf("%s: FAQPage answers %q differ from visible %q", c.path, ldA, visibleA)
		}
	}
}

func TestPMFAQHasNoUnfilledPlaceholder(t *testing.T) {
	rr := renderer(t, fixture(t))
	for _, c := range pmPages {
		body := fetch(t, rr, c.path).Body.String()
		if !strings.Contains(body, `<section class="faq"`) {
			t.Errorf("%s: no FAQ section", c.path)
		}
		for _, bad := range []string{"{p1_", "{p2_"} {
			if strings.Contains(body, bad) {
				t.Errorf("%s: unfilled placeholder %s", c.path, bad)
			}
		}
	}
}

// The copy calls 30 (PM2.5) and 60 (PM10) "moderate", so the EAQI tables must agree.
func TestPMFAQExampleValuesAreModerate(t *testing.T) {
	cat, err := i18n.Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		key, metric, value string
	}{{"pm25.faq.q1", "P2", "30"}, {"pm10.faq.q2", "P1", "60"}} {
		for _, lang := range []string{"bg", "en"} {
			if q := cat.T(lang, c.key); !strings.Contains(q, c.value+" µg/m³") {
				t.Errorf("%s %s = %q, want the value %s", lang, c.key, q, c.value)
			}
		}
		v, _ := strconv.ParseFloat(c.value, 64)
		found := false
		for _, s := range api.Scales() {
			if s.Metric != c.metric || s.Name != "eaqi" {
				continue
			}
			found = true
			// Bands run good, fair, moderate.
			if fair, moderate := *s.Bands[1].Upper, *s.Bands[2].Upper; v <= fair || v > moderate {
				t.Errorf("%s: %v is outside moderate (%v to %v]", c.metric, v, fair, moderate)
			}
		}
		if !found {
			t.Errorf("no EAQI scale for %s", c.metric)
		}
	}
}

func TestPMFAQQuestionsAreUniqueAcrossPages(t *testing.T) {
	cat, err := i18n.Load()
	if err != nil {
		t.Fatal(err)
	}
	rr := renderer(t, fixture(t))
	for lang, prefix := range map[string]string{"bg": "", "en": "/en"} {
		seen := map[string]string{}
		add := func(q, where string) {
			if first, dup := seen[q]; dup {
				t.Errorf("%s: question %q is on %s and %s", lang, q, first, where)
			}
			seen[q] = where
		}
		for _, page := range []string{"/pm25", "/pm10", "/air-pollution"} {
			questions, _ := visibleFAQ(fetch(t, rr, prefix+page).Body.String())
			if len(questions) == 0 {
				t.Errorf("%s%s: no questions", prefix, page)
			}
			for _, q := range questions {
				add(q, page)
			}
		}
		about := 0
		for _, n := range ldGraph(t, fetch(t, rr, prefix+"/about-the-data").Body.String()) {
			for _, q := range n.MainEntity {
				about++
				add(q.Name, "/about-the-data")
			}
		}
		if about == 0 {
			t.Errorf("%s/about-the-data: no questions", prefix)
		}
		for n := 1; n <= 5; n++ {
			add(cat.T(lang, "faq.q"+strconv.Itoa(n)), "/area")
		}
	}
}

func TestPMFAQAnswersLinkTheirSources(t *testing.T) {
	const (
		eaqi        = "https://airindex.eea.europa.eu/AQI/index.html"
		who2021     = "https://www.who.int/publications/i/item/9789240034228"
		whoPersonal = "https://www.who.int/europe/publications/m/item/personal-level-actions-to-reduce-air-pollution-exposure"
		whoTypes    = "https://www.who.int/teams/environment-climate-change-and-health/air-quality-and-health/health-impacts/types-of-pollutants"
		epaIndoor   = "https://www.epa.gov/indoor-air-quality-iaq/sources-indoor-particulate-matter-pm"
		epaPM       = "https://www.epa.gov/pm-pollution/particulate-matter-pm-basics"
	)
	rr := renderer(t, fixture(t))
	for _, c := range pmPages {
		dir2024 := "https://eur-lex.europa.eu/legal-content/BG/TXT/?uri=CELEX:32024L2881"
		if strings.HasPrefix(c.path, "/en/") {
			dir2024 = "https://eur-lex.europa.eu/legal-content/EN/TXT/?uri=CELEX:32024L2881"
		}
		want := map[int][]string{1: {eaqi, who2021}, 2: {epaIndoor}, 3: {whoPersonal}, 4: {whoPersonal}}
		if c.metric == "P1" {
			want = map[int][]string{1: {whoTypes}, 2: {dir2024, eaqi}, 3: {dir2024}, 4: {epaPM}}
		}
		got := explainerSourceLinks(t, c.path, fetch(t, rr, c.path).Body.String())
		for n, hrefs := range want {
			if !slices.Equal(got[n], hrefs) {
				t.Errorf("%s: answer %d links %v, want %v", c.path, n, got[n], hrefs)
			}
		}
	}
}
