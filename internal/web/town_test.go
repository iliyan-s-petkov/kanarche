package web_test

import (
	"fmt"
	"html"
	"strings"
	"testing"
	"time"

	"kanarche.eu/internal/snapshot"
)

// townFixture adds two towns to the area fixture, one of them in a province with no capital.
func townFixture(t *testing.T) *snapshot.Snapshot {
	t.Helper()
	snap := areaPageFixture(t)
	snap.KnownSlugs["stara-zagora-oblast"] = snapshot.AreaMeta{Slug: "stara-zagora-oblast", Kind: "oblast",
		NameBG: "Стара Загора", NameEN: "Stara Zagora", CentroidLon: 25.6, CentroidLat: 42.4, DefaultZoom: 9, Covered: true, SensorCount: 20}
	for _, m := range []snapshot.AreaMeta{
		{Slug: "kazanlak", NameBG: "Казанлък", NameEN: "Kazanlak", ParentSlug: "stara-zagora-oblast", CentroidLon: 25.39, CentroidLat: 42.62},
		{Slug: "botevgrad", NameBG: "Ботевград", NameEN: "Botevgrad", ParentSlug: "sofiyska-oblast", CentroidLon: 23.79, CentroidLat: 42.91},
	} {
		m.Kind, m.DefaultZoom, m.Covered, m.SensorCount, m.Km2 = "town", 11, true, 999, 36.83
		m.Values = map[string]float64{"P1": 9, "P2": 1}
		snap.KnownSlugs[m.Slug] = m
	}
	snap.GeneratedAt = time.Now()
	return snap
}

func TestTownPageReadsLikeACityWithoutCapitalClaims(t *testing.T) {
	rr := renderer(t, townFixture(t))
	body := html.UnescapeString(fetch(t, rr, "/area/kazanlak").Body.String())
	for _, want := range []string{
		"Качество на въздуха в Казанлък",
		"Индекс за качество на въздуха в Казанлък",
		"В Казанлък ФПЧ2.5 е",
		"Казанлък е град в област Стара Загора.",
		"медиана за града",
		`href="/area/stara-zagora-oblast"`,
		`"@type":"BreadcrumbList"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("town page lacks %q", want)
		}
	}
	// The sensor card's attributes are control copy ("Най-близки сензори"), not page copy.
	body = strings.Replace(body, extractSensorCardHost(t, body), "", 1)
	for _, not := range []string{"областен център", "областни", "Район Казанлък", "Казанлък район", "Най-близки"} {
		if strings.Contains(body, not) {
			t.Errorf("town page contains %q", not)
		}
	}
	en := html.UnescapeString(fetch(t, rr, "/en/area/kazanlak").Body.String())
	if !strings.Contains(en, "Kazanlak is a town in ") || strings.Contains(en, "provincial capital") {
		t.Error("the English town page lacks the town lead or claims a capital")
	}
	if !strings.Contains(en, "The town boundary we use to assign sensors covers 37 km².") {
		t.Error("the English town page lacks the town boundary sentence")
	}
	sm := fetch(t, rr, "/sitemap.xml").Body.String()
	for _, want := range []string{"/area/kazanlak<", "/en/area/kazanlak<"} {
		if !strings.Contains(sm, want) {
			t.Errorf("sitemap lacks %s", want)
		}
	}
}

func TestTownsAreLinkedFromAreasAndTheirOblast(t *testing.T) {
	rr := renderer(t, townFixture(t))
	areas := fetch(t, rr, "/areas").Body.String()
	for _, slug := range []string{"kazanlak", "botevgrad"} {
		if !strings.Contains(areas, `href="/area/`+slug+`"`) {
			t.Errorf("/areas does not link %s", slug)
		}
	}
	for oblast, town := range map[string]string{"stara-zagora-oblast": "kazanlak", "sofiyska-oblast": "botevgrad"} {
		body := html.UnescapeString(fetch(t, rr, "/area/"+oblast).Body.String())
		_, after, ok := strings.Cut(body, "<h2>Градове</h2>")
		list, _, _ := strings.Cut(after, "</ul>")
		if !ok || !strings.Contains(list, `href="/area/`+town+`"`) {
			t.Errorf("%s does not list %s under its towns heading", oblast, town)
		}
		if strings.Contains(body, "Областен град") {
			t.Errorf("%s calls a town the provincial capital", oblast)
		}
	}
}

// TestTownsStayOutOfCapitalRanks: towns are cleaner and busier than every capital here, and still count nowhere.
func TestTownsStayOutOfCapitalRanks(t *testing.T) {
	snap := townFixture(t)
	for i := range 12 {
		slug := fmt.Sprintf("c%02d", i)
		snap.KnownSlugs[slug] = snapshot.AreaMeta{Slug: slug, Kind: "city", NameBG: "Град", NameEN: "City", CentroidLon: 25, CentroidLat: 42,
			DefaultZoom: 11, Covered: true, SensorCount: 5, Values: map[string]float64{"P2": 20 + float64(i)}}
	}
	cities := 0
	for _, m := range snap.KnownSlugs {
		if m.Kind == "city" && m.Values != nil {
			cities++
		}
	}
	rr := renderer(t, snap)
	body := html.UnescapeString(fetch(t, rr, "/area/c00").Body.String())
	if want := fmt.Sprintf("от %d областни центъра", cities); !strings.Contains(body, want) {
		t.Errorf("city rank lacks %q", want)
	}
	if strings.Contains(body, `href="/area/kazanlak"`) {
		t.Error("a city page lists a town among the capitals")
	}
	for _, path := range []string{"/", "/about"} {
		if strings.Contains(fetch(t, rr, path).Body.String(), `href="/area/kazanlak"`) {
			t.Errorf("%s lists a town among the capitals", path)
		}
	}
	town := html.UnescapeString(fetch(t, rr, "/area/kazanlak").Body.String())
	if strings.Contains(town, " място от ") {
		t.Error("a town page prints a rank")
	}
}
