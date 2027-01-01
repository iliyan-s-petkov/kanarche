package web_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"kanarche.eu/internal/snapshot"
)

// fewCitizens is Shumen covered by an official PM10 station, with one citizen
// sensor on PM2.5: below the threshold, so the area has no PM2.5 value.
func fewCitizens() *snapshot.Snapshot {
	snap := factsSnapshot()
	snap.GeneratedAt = time.Now()
	m := snap.KnownSlugs["shumen"]
	m.SensorCount = 2
	m.Values = map[string]float64{"P1": 20}
	m.HeadlineSource, m.HeadlineSources = "eea", map[string]string{"P1": "eea"}
	m.BySource = map[string]snapshot.SourceEntry{
		"sensor.community": {N: 1, Values: map[string]float64{"P2": 77.7}},
		"eea":              {N: 1, Values: map[string]float64{"P1": 20}},
	}
	snap.KnownSlugs["shumen"] = m
	return snap
}

func TestAreaPageWithoutPM25FromOneCitizenSensor(t *testing.T) {
	rr := renderer(t, fewCitizens())
	for path, want := range map[string]struct{ none, wrong, value string }{
		"/area/shumen": {
			"В момента в Шумен няма достатъчно сензори с данни за обща стойност. Показваме стойност, когато поне три места подават измервания.",
			"нито един не измерва", "77,7"},
		"/en/area/shumen": {
			"There are not enough sensors with data in Shumen for an overall value right now. We show a value when at least three places report measurements.",
			"none of them measuring", "77.7"},
	} {
		body := fetch(t, rr, path).Body.String()
		if !strings.Contains(body, `<p class="area-now">`+want.none+`</p>`) {
			t.Errorf("%s: now sentence is not %q", path, want.none)
		}
		// The official PM10 has a class of its own beside the hero, the hero has none.
		hero := body[strings.Index(body, `class="area-summary `):strings.Index(body, `class="aq-side"`)]
		for _, bad := range []string{`class="aq-aqi"`, `class="chip"`, `class="aq-needle"`} {
			if strings.Contains(hero, bad) {
				t.Errorf("%s: hero contains %q", path, bad)
			}
		}
		for _, bad := range []string{want.wrong, want.value, "NaN", "&lt;nil&gt;", ": null"} {
			if strings.Contains(body, bad) {
				t.Errorf("%s: page contains %q", path, bad)
			}
		}

		start := strings.Index(body, ldOpen) + len(ldOpen)
		ld := body[start : start+strings.Index(body[start:], "</script>")]
		if !json.Valid([]byte(ld)) {
			t.Errorf("%s: JSON-LD does not parse", path)
		}
		var answer bool
		for _, item := range faqVisible(t, body) {
			answer = answer || strings.HasPrefix(item.A, want.none)
		}
		if !answer || !strings.Contains(ld, want.none) {
			t.Errorf("%s: the no-value answer is not in both the FAQ and the JSON-LD", path)
		}
		// The no-value answer names no EAQI class, so it cites no EAQI document.
		faq := faqSection(t, body)
		if i := strings.Index(faq, want.none); strings.Contains(faq[max(i, 0):], "airindex.eea.europa.eu") {
			t.Errorf("%s: the no-value answer cites the EAQI", path)
		}
	}
}

func TestAreaWithoutPM25IsUnranked(t *testing.T) {
	rr := renderer(t, fewCitizens())
	if facts := factsText(t, fetch(t, rr, "/en/area/pleven").Body.String()); !strings.Contains(facts, "of 26 provincial capitals") {
		t.Errorf("pleven facts = %q, want a rank of 26", facts)
	}
	if facts := factsText(t, fetch(t, rr, "/en/area/shumen").Body.String()); strings.Contains(facts, "currently ranks") {
		t.Errorf("shumen has a rank without a PM2.5 value: %q", facts)
	}
	if s := badgeFetch(t, fewCitizens(), "/en/badge/shumen.svg").Body.String(); !strings.Contains(s, "Not enough data") {
		t.Errorf("badge = %s, want no data", s)
	}
}

// Three sensors can cover an area with every metric below the threshold.
func TestAreaPageCoveredWithoutAnyValue(t *testing.T) {
	snap := fewCitizens()
	m := snap.KnownSlugs["shumen"]
	m.SensorCount, m.Values, m.HeadlineSource, m.HeadlineSources = 3, map[string]float64{}, "", map[string]string{}
	m.BySource = map[string]snapshot.SourceEntry{"sensor.community": {N: 3, Values: map[string]float64{"P2": 77.7}}}
	snap.KnownSlugs["shumen"] = m
	body := fetch(t, renderer(t, snap), "/en/area/shumen").Body.String()
	if !strings.Contains(body, `<p class="area-now">There are not enough sensors with data in Shumen`) {
		t.Error("no no-value sentence")
	}
	for _, bad := range []string{"77.7", `class="aq-needle"`, "NaN", "&lt;nil&gt;", ": null"} {
		if strings.Contains(body, bad) {
			t.Errorf("page contains %q", bad)
		}
	}
}
