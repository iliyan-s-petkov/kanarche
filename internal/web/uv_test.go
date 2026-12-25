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
	"kanarche.eu/internal/uv"
	"kanarche.eu/internal/web"
)

var uvZone = func() *time.Location {
	l, err := time.LoadLocation("Europe/Sofia")
	if err != nil {
		panic(err)
	}
	return l
}()

var uvTestNow = time.Date(2026, 7, 14, 14, 20, 0, 0, uvZone)

// uvDays is n full days from 14 July: peak at 13:00, and 12:00 rounds to the same number.
func uvDays(n int, peak float64) []uv.Hour {
	var out []uv.Hour
	first := time.Date(2026, 7, 14, 0, 0, 0, 0, uvZone)
	for t := first; t.Before(first.AddDate(0, 0, n)); t = t.Add(time.Hour) {
		v := 0.0
		switch h := t.Hour(); {
		case h == 13:
			v = peak
		case h == 12:
			v = peak - 0.5
		case h == 14:
			v = peak - 1
		case h >= 6 && h <= 20:
			v = 2
		}
		out = append(out, uv.Hour{At: t, Value: v})
	}
	return out
}

func uvSnapshot() *snapshot.Snapshot {
	snap := &snapshot.Snapshot{GeneratedAt: uvTestNow, KnownSlugs: map[string]snapshot.AreaMeta{}}
	for slug, names := range map[string][2]string{"sofia": {"София", "Sofia"}, "varna": {"Варна", "Varna"}, "ruse": {"Русе", "Ruse"}, "burgas": {"Бургас", "Burgas"}} {
		snap.KnownSlugs[slug] = snapshot.AreaMeta{Slug: slug, Kind: "city", NameBG: names[0], NameEN: names[1], Covered: true}
	}
	return snap
}

// uvRenderer has data for varna (two days, peak 8.4) and sofia (today only, peak 5), burgas peak 3; ruse has none.
func uvRenderer(t *testing.T, now time.Time) *web.Renderer {
	t.Helper()
	rr := renderer(t, uvSnapshot())
	cache := uv.NewCache(24 * time.Hour)
	cache.Store(map[string][]uv.Hour{"varna": uvDays(2, 8.4), "sofia": uvDays(1, 5), "burgas": uvDays(1, 3)}, uvTestNow.Add(-time.Hour))
	rr.SetUV(cache)
	rr.SetUVClockForTesting(func() time.Time { return now })
	return rr
}

func uvBlockOf(body string) string {
	i := strings.Index(body, `<section class="uv" id="uv"`)
	if i < 0 {
		return ""
	}
	return body[i : i+strings.Index(body[i:], "</section>")]
}

func TestAreaUVBlock(t *testing.T) {
	rr := uvRenderer(t, uvTestNow)
	for path, want := range map[string][]string{
		"/area/varna": {">UV индекс</h2>", "Най-високо днес: <strong>8, много висок</strong>, около 13 ч.", "Сега: 7, висок.",
			">Днес</figcaption>", ">Утре</figcaption>", "Пунктирана линия: стойност 3. От нея нагоре е нужна защита.",
			"Избягвайте да сте навън около обяд. Стойте на сянка. Дрехата с ръкави, шапката и слънцезащитният крем са задължителни. Съвет на СЗО.",
			`href="/uv">Какво значи UV индексът</a>`, "Това е прогноза от модел. Не е измерване и не е медицински съвет.",
			"Данни: Open-Meteo.com (CC BY 4.0)", "<title>13:00, 8, много висок</title>"},
		"/en/area/varna": {">UV index</h2>", "Highest today: <strong>8, very high</strong>, around 13:00.", "Now: 7, high.",
			">Today</figcaption>", ">Tomorrow</figcaption>", "Dashed line: value 3. Protection is needed from there up.",
			"Avoid being outside around midday.", "WHO advice.", `href="/en/uv">What the UV index means</a>`,
			"This is a model forecast. It is not a measurement and not medical advice.", "Data: Open-Meteo.com (CC BY 4.0)"},
		"/area/sofia": {"<strong>5, умерен</strong>", "Около обяд стойте на сянка."},
	} {
		block := uvBlockOf(fetch(t, rr, path).Body.String())
		for _, w := range want {
			if !strings.Contains(block, w) {
				t.Errorf("%s: block lacks %q", path, w)
			}
		}
		if strings.Contains(block, "style=") {
			t.Errorf("%s: the CSP forbids inline styles", path)
		}
	}
	// The dashed line sits at value 3, 11 units per step above the base at 122.
	if !strings.Contains(uvBlockOf(fetch(t, rr, "/area/varna").Body.String()), `<path class="g" d="M4 89H336"/>`) {
		t.Error("no line at value 3")
	}
	// The number sits on the highest bar, 13:00, also when a neighbour rounds to the same value.
	if n := strings.Count(uvBlockOf(fetch(t, rr, "/area/varna").Body.String()), `<text class="v" x="169"`); n != 2 {
		t.Errorf("peak numbers over 13:00 = %d, want 2", n)
	}
	// Hours before the current one are faded, today only; tomorrow is absent for sofia.
	varna := uvBlockOf(fetch(t, rr, "/area/varna").Body.String())
	if got := strings.Count(varna, `class="past"`); got != 8 {
		t.Errorf("faded bars = %d, want 8 (06:00 to 13:00)", got)
	}
	sofia := uvBlockOf(fetch(t, rr, "/area/sofia").Body.String())
	if strings.Contains(sofia, "Утре") || strings.Count(sofia, `role="img"`) != 1 {
		t.Error("an incomplete tomorrow has a chart")
	}
	if uvBlockOf(fetch(t, rr, "/area/ruse").Body.String()) != "" {
		t.Error("an area without data has a block")
	}
	if uvBlockOf(fetch(t, renderer(t, uvSnapshot()), "/area/varna").Body.String()) != "" {
		t.Error("a block without any UV data")
	}
	if uvBlockOf(fetch(t, uvRenderer(t, uvTestNow.Add(24*time.Hour)), "/area/varna").Body.String()) != "" {
		t.Error("stale data still shows the block")
	}
}

// The page is revalidated by a hash of its body, so the hour has to reach it.
func TestAreaETagChangesWithTheHour(t *testing.T) {
	a := fetch(t, uvRenderer(t, uvTestNow), "/area/varna").Header().Get("ETag")
	b := fetch(t, uvRenderer(t, uvTestNow.Add(time.Hour)), "/area/varna").Header().Get("ETag")
	if a == "" || a == b {
		t.Errorf("ETag %q then %q, want a change", a, b)
	}
}

var uvFAQPattern = regexp.MustCompile(`<h3>([^<]*)</h3>\s*<p>([^<]*)</p>`)

func TestUVPage(t *testing.T) {
	for _, c := range []struct {
		path, title, desc, h1, first string
		rows                         []string
	}{
		{"/uv", "UV индекс днес в България по градове | Канарче",
			"Прогноза за UV индекса днес в големите градове, скалата от 0 до 11 и повече, кога слънцето е най-силно и какво съветва СЗО за защита.",
			"UV индекс днес в България",
			"Най-високата прогнозна стойност за днес в големите градове е 8, много висок. Стойността за вашия град е в таблицата по-горе.",
			[]string{`href="/area/sofia">София</a>`, `href="/area/varna">Варна</a>`, "13 ч.", "Стойностите са закръглени до цяло число."}},
		{"/en/uv", "UV index today in Bulgaria by city | Kanarche",
			"UV index forecast for today in the big Bulgarian cities, the scale from 0 to 11 and above, when the sun is strongest and what WHO advises.",
			"UV index today in Bulgaria",
			"The highest value forecast for today in the big cities is 8, very high. The value for your city is in the table above.",
			[]string{`href="/en/area/sofia">Sofia</a>`, `href="/en/area/varna">Varna</a>`, "13:00", "Values are rounded to a whole number."}},
	} {
		rec := fetch(t, uvRenderer(t, uvTestNow), c.path)
		body := rec.Body.String()
		if rec.Code != 200 {
			t.Fatalf("%s: status %d", c.path, rec.Code)
		}
		prefix := strings.TrimSuffix(c.path, "/uv")
		want := append([]string{"<title>" + c.title + "</title>", `content="` + c.desc + `"`, `>` + c.h1 + `</h1>`,
			`rel="canonical" href="` + testBaseURL + prefix + `/uv"`, `hreflang="x-default" href="` + testBaseURL + `/uv"`,
			"radiation-the-ultraviolet-%28uv%29-index", "fact-sheets/detail/ultraviolet-radiation", "radiation-protecting-against-skin-cancer"}, c.rows...)
		for _, w := range want {
			if !strings.Contains(body, w) {
				t.Errorf("%s: lacks %q", c.path, w)
			}
		}
		if n := strings.Count(body, `</td><td class="w"><svg class="uv-sw"`); n != 5 {
			t.Errorf("%s: %d levels in the scale have a colour beside the name, want 5", c.path, n)
		}
		if strings.Count(body, "<h1") != 1 {
			t.Errorf("%s: want one h1", c.path)
		}
		if strings.Contains(body, `/area/ruse">Русе</a></td>`) || strings.Contains(body, `/area/ruse">Ruse</a></td>`) {
			t.Errorf("%s: a city without data has a row", c.path)
		}

		visible := uvFAQPattern.FindAllStringSubmatch(body, -1)
		if len(visible) != 8 {
			t.Fatalf("%s: %d visible questions, want 8", c.path, len(visible))
		}
		if got := html.UnescapeString(visible[0][2]); got != c.first {
			t.Errorf("%s: first answer %q", c.path, got)
		}
		var faq, crumbs int
		for _, n := range ldGraph(t, body) {
			raw, err := json.Marshal(n)
			if err != nil {
				t.Fatal(err)
			}
			switch {
			case strings.Contains(string(raw), "FAQPage"):
				faq++
			case strings.Contains(string(raw), "BreadcrumbList"):
				crumbs++
			}
		}
		if faq != 1 || crumbs != 1 {
			t.Errorf("%s: FAQPage=%d BreadcrumbList=%d, want one each", c.path, faq, crumbs)
		}
		for _, v := range visible {
			for _, s := range v[1:] {
				q, _ := json.Marshal(html.UnescapeString(s))
				if !strings.Contains(body[strings.Index(body, "application/ld+json"):], string(q)) {
					t.Errorf("%s: JSON-LD lacks %s", c.path, q)
				}
			}
		}
	}
}

func TestUVPageWithoutData(t *testing.T) {
	for name, rr := range map[string]*web.Renderer{"no cache": renderer(t, uvSnapshot()), "no snapshot": renderer(t, nil)} {
		for path, table := range map[string]string{"/uv": "Днес в големите градове", "/en/uv": "Today in the big cities"} {
			rec := fetch(t, rr, path)
			body := rec.Body.String()
			if rec.Code != 200 {
				t.Fatalf("%s %s: status %d", name, path, rec.Code)
			}
			if strings.Contains(body, table) {
				t.Errorf("%s %s: has the city table", name, path)
			}
			if n := len(uvFAQPattern.FindAllString(body, -1)); n != 7 {
				t.Errorf("%s %s: %d questions, want 7", name, path, n)
			}
			for _, gone := range []string{"Какъв е UV индексът днес?", "What is the UV index today?"} {
				if strings.Contains(body, gone) {
					t.Errorf("%s %s: still asks %q", name, path, gone)
				}
			}
		}
	}
}

func TestUVSitemapAndLLMS(t *testing.T) {
	for want, rr := range map[string]*web.Renderer{"2026-07-14": uvRenderer(t, uvTestNow), "2026-10-25": renderer(t, uvSnapshot())} {
		body := fetch(t, rr, "/sitemap.xml").Body.String()
		for _, prefix := range []string{"", "/en"} {
			loc := "<loc>" + testBaseURL + prefix + "/uv</loc>"
			i := strings.Index(body, loc)
			if i < 0 {
				t.Fatalf("sitemap lacks %s", loc)
			}
			if entry := body[i : i+strings.Index(body[i:], "</url>")]; !strings.Contains(entry, "<lastmod>"+want+"</lastmod>") {
				t.Errorf("%s: %s, want lastmod %s", loc, entry, want)
			}
		}
		if llms := fetch(t, rr, "/llms.txt").Body.String(); !strings.Contains(llms, "- [UV index]("+testBaseURL+"/uv): UV index forecast") {
			t.Error("llms.txt lacks the UV index entry")
		}
	}
}

// Data that arrives after the sitemap was built must reach it.
func TestUVSitemapCacheFollowsTheData(t *testing.T) {
	rr := renderer(t, uvSnapshot())
	fetch(t, rr, "/sitemap.xml")
	cache := uv.NewCache(24 * time.Hour)
	cache.Store(map[string][]uv.Hour{"varna": uvDays(1, 8)}, uvTestNow)
	rr.SetUV(cache)
	rr.SetUVClockForTesting(func() time.Time { return uvTestNow })
	body := fetch(t, rr, "/sitemap.xml").Body.String()
	entry := body[strings.Index(body, "<loc>"+testBaseURL+"/uv</loc>"):]
	if !strings.Contains(entry[:strings.Index(entry, "</url>")], "<lastmod>2026-07-14</lastmod>") {
		t.Error("cached sitemap kept the old UV lastmod")
	}
}

func TestUVCopyHasNoSemicolonsOrDashes(t *testing.T) {
	cat, err := i18n.Load()
	if err != nil {
		t.Fatal(err)
	}
	keys := []string{"uv.title", "uv.description", "uv.intro", "uv.faq.a1", "uv.faq.a8", "uv.factor.4.text", "uv.block.line"}
	for _, lang := range []string{"bg", "en"} {
		for _, k := range keys {
			if !cat.Has(lang, k) {
				t.Errorf("%s: missing %s", lang, k)
			}
		}
		for _, k := range uvKeys(t, lang) {
			if s := cat.T(lang, k); strings.ContainsAny(s, ";–—") {
				t.Errorf("%s %s: %q", lang, k, s)
			}
		}
	}
}

func uvKeys(t *testing.T, lang string) []string {
	t.Helper()
	data, err := os.ReadFile("../i18n/" + lang + ".json")
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]string
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	var out []string
	for k := range m {
		if strings.HasPrefix(k, "uv.") {
			out = append(out, k)
		}
	}
	return out
}
