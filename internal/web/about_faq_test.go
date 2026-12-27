package web_test

import (
	"encoding/json"
	"html"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

var (
	aboutFAQSectionRE = regexp.MustCompile(`(?s)<section class="about-faq"[^>]*>.*?</section>`)
	aboutFAQItemRE    = regexp.MustCompile(`(?s)<h3>(.*?)</h3>\s*<p>(.*?)</p>`)
	placeholderRE     = regexp.MustCompile(`\{[a-z0-9_]+\}`)
)

var aboutFAQQuestions = map[string][]string{
	"/en/about-the-data": {
		"Where does the air quality data come from?",
		"How often is the data updated?",
		"What are PM2.5 and PM10?",
		"What do the colours on the map mean?",
		"Why is a sensor hidden or marked as faulty?",
		"Why does an area sometimes have no value?",
		"How far back does the history go?",
		"Can I reuse the data?",
		"How accurate are low-cost sensors?",
		"What do the wind particles and arrows on the map show?",
		"What does Pollen show on the map?",
		"Does pollen count as PM?",
		"I turned on alerts but get nothing. What should I check?",
	},
	"/about-the-data": {
		"Откъде идват данните за въздуха?",
		"Колко често се обновяват данните?",
		"Какво са ФПЧ2.5 и ФПЧ10?",
		"Какво означават цветовете на картата?",
		"Защо някой сензор е скрит или отбелязан като неизправен?",
		"Защо понякога за даден район няма стойност?",
		"Колко назад във времето стига историята?",
		"Мога ли да използвам данните?",
		"Колко точни са нискобюджетните сензори?",
		"Какво показват частиците и стрелките за вятъра на картата?",
		"Какво показва „Прашец“ на картата?",
		"Може ли прашецът да се отчете като ФПЧ?",
		"Включих известията, но не получавам нищо. Какво да проверя?",
	},
}

// aboutFAQVisible returns the visible question and answer text of the About page FAQ.
func aboutFAQVisible(t *testing.T, body string) []faqEntry {
	t.Helper()
	sec := aboutFAQSectionRE.FindString(body)
	if sec == "" {
		t.Fatalf("no about FAQ section in page")
	}
	var out []faqEntry
	for _, m := range aboutFAQItemRE.FindAllStringSubmatch(sec, -1) {
		out = append(out, faqEntry{
			Q: html.UnescapeString(tagRE.ReplaceAllString(m[1], "")),
			A: html.UnescapeString(tagRE.ReplaceAllString(m[2], "")),
		})
	}
	return out
}

func TestAboutFAQKeysExistInBothCatalogues(t *testing.T) {
	for _, lang := range []string{"en", "bg"} {
		raw, err := os.ReadFile(filepath.Join("..", "i18n", lang+".json"))
		if err != nil {
			t.Fatal(err)
		}
		var cat map[string]string
		if err := json.Unmarshal(raw, &cat); err != nil {
			t.Fatal(err)
		}
		keys := []string{"about_faq.heading"}
		for _, n := range []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 15, 16, 17, 18} {
			keys = append(keys, "about_faq.q"+strconv.Itoa(n), "about_faq.a"+strconv.Itoa(n))
		}
		for _, k := range keys {
			if strings.TrimSpace(cat[k]) == "" {
				t.Errorf("%s.json is missing %s", lang, k)
			}
		}
	}
}

func TestAboutFAQRendersAllQuestionsInOrder(t *testing.T) {
	rr := renderer(t, fixture(t))
	for path, want := range aboutFAQQuestions {
		items := aboutFAQVisible(t, fetch(t, rr, path).Body.String())
		if len(items) != len(want) {
			t.Fatalf("%s: %d FAQ entries, want %d", path, len(items), len(want))
		}
		for i, it := range items {
			if it.Q != want[i] {
				t.Errorf("%s: question %d = %q, want %q", path, i+1, it.Q, want[i])
			}
			if strings.TrimSpace(it.A) == "" {
				t.Errorf("%s: answer %d is empty", path, i+1)
			}
		}
	}
}

func TestAboutFAQHasNoUnreplacedPlaceholders(t *testing.T) {
	rr := renderer(t, fixture(t))
	for path := range aboutFAQQuestions {
		body := fetch(t, rr, path).Body.String()
		if m := placeholderRE.FindString(aboutFAQSectionRE.FindString(body)); m != "" {
			t.Errorf("%s: unreplaced placeholder %s", path, m)
		}
		items := aboutFAQVisible(t, body)
		if !strings.Contains(items[1].A, " 5 ") {
			t.Errorf("%s: answer 2 does not carry the poll interval: %q", path, items[1].A)
		}
		if !strings.Contains(items[3].A, "µg/m³") || strings.Contains(items[3].A, "{") {
			t.Errorf("%s: answer 4 has no filled EAQI edges: %q", path, items[3].A)
		}
	}
}

func TestAboutFAQLinksSourcesAndLicences(t *testing.T) {
	rr := renderer(t, fixture(t))
	for _, c := range []struct{ path, licences string }{
		{"/en/about-the-data", `href="/en/licences"`},
		{"/about-the-data", `href="/licences"`},
	} {
		body := fetch(t, rr, c.path).Body.String()
		sec := aboutFAQSectionRE.FindString(body)
		for _, want := range []string{`href="#sources"`, c.licences} {
			if !strings.Contains(sec, want) {
				t.Errorf("%s: FAQ has no %s", c.path, want)
			}
		}
		if !strings.Contains(body, `id="sources"`) {
			t.Errorf("%s: the sources heading has no id to link to", c.path)
		}
	}
}

func TestAboutFAQPageJSONLDMatchesVisibleText(t *testing.T) {
	rr := renderer(t, fixture(t))
	for path := range aboutFAQQuestions {
		body := fetch(t, rr, path).Body.String()
		start := strings.Index(body, ldOpen) + len(ldOpen)
		end := strings.Index(body[start:], "</script>")
		var doc struct {
			Graph []json.RawMessage `json:"@graph"`
		}
		if err := json.Unmarshal([]byte(body[start:start+end]), &doc); err != nil {
			t.Fatalf("%s: JSON-LD does not parse: %v", path, err)
		}
		type node struct {
			Type       string `json:"@type"`
			MainEntity []struct {
				Type           string `json:"@type"`
				Name           string `json:"name"`
				AcceptedAnswer struct {
					Type string `json:"@type"`
					Text string `json:"text"`
				} `json:"acceptedAnswer"`
			} `json:"mainEntity"`
		}
		var faq *node
		types := map[string]bool{}
		for _, raw := range doc.Graph {
			var n node
			if err := json.Unmarshal(raw, &n); err != nil {
				t.Fatal(err)
			}
			types[n.Type] = true
			if n.Type == "FAQPage" {
				faq = &n
			}
		}
		if !types["Dataset"] {
			t.Errorf("%s: Dataset node missing from the graph", path)
		}
		if faq == nil {
			t.Fatalf("%s: no FAQPage node in the graph", path)
		}
		visible := aboutFAQVisible(t, body)
		if len(faq.MainEntity) != 13 || len(visible) != 13 {
			t.Fatalf("%s: %d JSON-LD entries and %d visible, want 13 each", path, len(faq.MainEntity), len(visible))
		}
		for i, q := range faq.MainEntity {
			if q.Type != "Question" || q.AcceptedAnswer.Type != "Answer" {
				t.Errorf("%s: entry %d types = %q/%q", path, i+1, q.Type, q.AcceptedAnswer.Type)
			}
			if q.Name != visible[i].Q || q.AcceptedAnswer.Text != visible[i].A {
				t.Errorf("%s: entry %d JSON-LD differs from visible text:\n ld  %q / %q\n vis %q / %q",
					path, i+1, q.Name, q.AcceptedAnswer.Text, visible[i].Q, visible[i].A)
			}
		}
	}
}

func TestAboutPageDropsSensorsSection(t *testing.T) {
	rr := renderer(t, fixture(t))
	for path, heading := range map[string]string{
		"/en/about-the-data": "The sensors are not reference instruments",
		"/about-the-data":    "Сензорите не са референтни уреди",
	} {
		if strings.Contains(fetch(t, rr, path).Body.String(), heading) {
			t.Errorf("%s still renders the old sensors heading", path)
		}
	}
}

func TestAboutFAQSitsBetweenReferenceAndCities(t *testing.T) {
	rr := renderer(t, fixture(t))
	body := fetch(t, rr, "/en/about-the-data").Body.String()
	ref := strings.Index(body, "This map is for reference only")
	faq := strings.Index(body, `class="about-faq"`)
	cities := strings.Index(body, "City areas are not all the same kind of thing")
	if ref < 0 || faq < ref || cities < faq {
		t.Errorf("want reference < FAQ < cities, got %d, %d, %d", ref, faq, cities)
	}
}

var rziFAQURLs = []string{"https://rzi-varna.example/results", "https://rzi-burgas.example/results", "https://rzi-dobrich.example/results"}

// TestAboutFAQShots. The question about missing alerts shows where the switches are: every
// screenshot has a caption and an alt text, and every image it points at is served.
func TestAboutFAQShots(t *testing.T) {
	rr := renderer(t, fixture(t))
	for path, lang := range map[string]string{"/en/about-the-data": "en", "/about-the-data": "bg"} {
		body := fetch(t, rr, path).Body.String()
		figures := regexp.MustCompile(`(?s)<figure class="faq__shot">.*?</figure>`).FindAllString(aboutFAQSectionRE.FindString(body), -1)
		if len(figures) != 3 {
			t.Fatalf("%s: %d FAQ screenshots, want 3", path, len(figures))
		}
		for i, name := range []string{"test", "mac", "brave"} {
			fig := figures[i]
			if !regexp.MustCompile(`<figcaption>[^<]{10,}</figcaption>`).MatchString(fig) || strings.Contains(fig, "about_faq.") {
				t.Errorf("%s: %s screenshot has no caption", path, name)
			}
			files := []string{name + "-" + lang + "-light", name + "-" + lang + "-dark"}
			if name == "mac" {
				files = []string{"mac"}
			}
			if n := len(regexp.MustCompile(`alt="[^"]{20,}"`).FindAllString(fig, -1)); n != len(files) {
				t.Errorf("%s: %s screenshot has %d alt texts, want %d", path, name, n, len(files))
			}
			for _, file := range files {
				m := regexp.MustCompile(`src="(/static/about/faq-` + file + `[^"]*\.webp[^"]*)"`).FindStringSubmatch(fig)
				if m == nil {
					t.Errorf("%s: no image %s", path, file)
					continue
				}
				if rec := fetch(t, rr, m[1]); rec.Code != http.StatusOK {
					t.Errorf("GET %s = %d, want 200", m[1], rec.Code)
				}
			}
		}
	}
}
