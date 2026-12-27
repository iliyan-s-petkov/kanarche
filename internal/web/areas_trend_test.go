package web_test

import (
	"html"
	"regexp"
	"strings"
	"testing"

	"kanarche.eu/internal/snapshot"
)

var trendRowRe = regexp.MustCompile(`(?s)<tr data-name=.*?</tr>`)

// trendFixture has one place per label in each tier, plus one without a previous week.
func trendFixture() *snapshot.Snapshot {
	first := rankDay(2026, 12, 20)
	known := map[string]snapshot.AreaMeta{}
	add := func(slug, kind, parent, bg, en string, w *snapshot.Week) {
		known[slug] = snapshot.AreaMeta{Slug: slug, Kind: kind, ParentSlug: parent, NameBG: bg, NameEN: en, Covered: true,
			SensorCount: 5, Values: map[string]float64{"P2": 10}, Week: w}
	}
	flat := func(prev, v float64) *snapshot.Week { return week(first, prev, v, v, v, v, v, v, v) }
	add("vidin-oblast", "oblast", "", "Видин", "Vidin", flat(10, 20))
	add("varna-oblast", "oblast", "", "Варна", "Varna", flat(3, 4))
	add("sofia-grad", "oblast", "", "София-град", "Sofia-City", flat(20, 10))
	add("yambol-oblast", "oblast", "", "Ямбол", "Yambol", nil)
	add("vidin", "city", "vidin-oblast", "Видин", "Vidin", flat(10, 20))
	add("varna", "city", "varna-oblast", "Варна", "Varna", flat(3, 4))
	add("sofia", "city", "sofia-grad", "София", "Sofia", flat(20, 10))
	add("yambol", "city", "yambol-oblast", "Ямбол", "Yambol", flat(-1, 9))
	add("lozenets", "neighbourhood", "sofia", "Лозенец", "Lozenets", flat(20, 10))
	return &snapshot.Snapshot{GeneratedAt: first.AddDate(0, 0, 7), KnownSlugs: known}
}

func TestAreasTrendLabels(t *testing.T) {
	rr := renderer(t, trendFixture())
	for _, c := range []struct {
		path, col, better, stable, worse, none string
		text                                   []string
	}{
		{"/areas", "Спрямо предишните 7 дни", "По-добре", "Стабилно", "По-лошо", "няма данни", []string{
			"Сравняваме средната стойност на ФПЧ2.5 за 7 дни, от 20 до 26 декември 2026 г., с предишните 7 дни.",
			"„По-добре“ и „По-лошо“ означават промяна от поне 25% и поне 2 µg/m³. При по-малка промяна пише „Стабилно“.",
			"Пише „няма данни“, когато някоя от двете седмици има данни за по-малко от 6 дни или сензорите са се променили твърде много.",
			"До всяко място пише как се е променила средната стойност на ФПЧ2.5 спрямо предишните 7 дни.",
		}},
		{"/en/areas", "Change from previous 7 days", "Better", "Stable", "Worse", "no data", []string{
			"We compare average PM2.5 over 7 days, from 20 to 26 December 2026, with the previous 7 days.",
			"“Better” and “Worse” mean a change of at least 25% and at least 2 µg/m³. For a smaller change the label is “Stable”.",
			"The label is “no data” when either week has data for fewer than 6 days or the sensors have changed too much.",
			"Next to each place is how its average PM2.5 changed from the previous 7 days.",
		}},
	} {
		body := fetch(t, rr, c.path).Body.String()
		text := plain(body)
		for _, want := range c.text {
			if strings.Count(text, want) != 1 {
				t.Errorf("%s: %q appears %d times, want 1", c.path, want, strings.Count(text, want))
			}
		}
		if !strings.Contains(body, `data-sort-key="trend">`+c.col+`</th>`) {
			t.Errorf("%s lacks the sortable column", c.path)
		}
		label := map[string]string{
			"vidin":  `<span class="trend trend--worse"><span class="trend__icon" aria-hidden="true">↑</span>` + c.worse + `</span>`,
			"varna":  `<span class="trend trend--stable"><span class="trend__icon" aria-hidden="true">=</span>` + c.stable + `</span>`,
			"sofia":  `<span class="trend trend--better"><span class="trend__icon" aria-hidden="true">↓</span>` + c.better + `</span>`,
			"yambol": `<span class="trend nodata">` + c.none + `</span>`,
		}
		sortKey := map[string]string{"vidin": ` data-trend="1"`, "varna": ` data-trend="0"`, "sofia": ` data-trend="-1"`}
		rows := trendRowRe.FindAllString(body, -1)
		if len(rows) != 4 {
			t.Fatalf("%s: %d rows, want 4", c.path, len(rows))
		}
		for _, row := range rows {
			for slug, want := range label {
				if !strings.Contains(row, "/area/"+slug+"-") {
					continue
				}
				if !strings.Contains(row, want) {
					t.Errorf("%s row %s lacks %s in %s", c.path, slug, want, row)
				}
				if key := sortKey[slug]; !strings.Contains(row, key) || key == "" && strings.Contains(row, "data-trend") {
					t.Errorf("%s row %s: want sort key %q in %s", c.path, slug, key, row)
				}
			}
		}
		dir := body[strings.Index(body, `class="areas-directory"`):]
		for slug, want := range map[string]string{"vidin": label["vidin"], "varna": label["varna"], "sofia": label["sofia"],
			"yambol": label["yambol"], "lozenets": label["sofia"], "vidin-oblast": label["vidin"]} {
			if !regexp.MustCompile(`/area/` + slug + `">[^<]*</a> ` + regexp.QuoteMeta(want)).MatchString(dir) {
				t.Errorf("%s directory: %s lacks %s", c.path, slug, want)
			}
		}
	}
}

// Both pages say no data for a city whose previous week is missing.
func TestAreasTrendAgreesWithRankingOnNoData(t *testing.T) {
	rr := renderer(t, trendFixture())
	rank := fetch(t, rr, "/ranking").Body.String()
	for _, r := range rankRowRe.FindAllString(rank, -1) {
		if got, want := strings.Contains(plain(r), "няма данни"), strings.Contains(r, `/area/yambol"`); got != want {
			t.Errorf("no data = %v, want %v in %s", got, want, plain(r))
		}
	}
	for path, want := range map[string]string{
		"/ranking":    "Пише „няма данни“, когато някоя от двете седмици има данни за по-малко от 6 дни или сензорите са се променили твърде много.",
		"/en/ranking": "The label is “no data” when either week has data for fewer than 6 days or the sensors have changed too much.",
	} {
		if !strings.Contains(plain(fetch(t, rr, path).Body.String()), want) {
			t.Errorf("%s lacks %q", path, want)
		}
	}
}

// Until the nightly cache fills there is nothing to compare, so the page shows no trace of the labels.
func TestAreasTrendHiddenWithoutWeeks(t *testing.T) {
	snap := trendFixture()
	for slug, m := range snap.KnownSlugs {
		m.Week = nil
		snap.KnownSlugs[slug] = m
	}
	rr := renderer(t, snap)
	for _, path := range []string{"/areas", "/en/areas"} {
		body := html.UnescapeString(fetch(t, rr, path).Body.String())
		for _, bad := range []string{`class="trend`, `data-trend`, `data-sort-key="trend"`, "25%", "предишните 7 дни", "previous 7 days"} {
			if strings.Contains(body, bad) {
				t.Errorf("%s contains %q", path, bad)
			}
		}
	}
}
