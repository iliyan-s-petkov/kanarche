package web

import (
	"regexp"
	"testing"

	"kanarche.eu/internal/snapshot"
)

// officialArea has a citizen P2 headline with an official P2 beside it, and a
// P1 only the official stations report.
func officialArea() AreaRow {
	a := area("city", 5, map[string]float64{"P2": 12.4, "P1": 40})
	a.HeadlineSources = map[string]string{"P2": "community", "P1": "eea"}
	a.BySource = map[string]snapshot.SourceEntry{
		"eea":              {N: 1, Values: map[string]float64{"P2": 18, "P1": 40}},
		"sensor_community": {N: 4, Values: map[string]float64{"P2": 12.4}},
	}
	return a
}

func TestOfficialLine(t *testing.T) {
	citizenOnly := area("city", 5, map[string]float64{"P2": 12.4})
	citizenOnly.HeadlineSources = map[string]string{"P2": "community"}
	citizenOnly.BySource = map[string]snapshot.SourceEntry{"sensor_community": {N: 5, Values: map[string]float64{"P2": 12.4}}}
	unknown := officialArea()
	unknown.HeadlineSources = nil

	for _, c := range []struct {
		name, lang, metric string
		area               AreaRow
		want               string
	}{
		{"beside a citizen figure", "en", "P2", officialArea(), "ИАОС stations: 18.0 µg/m³"},
		{"in Bulgarian", "bg", "P2", officialArea(), "Станции на ИАОС: 18,0 µg/m³"},
		{"official fallback", "en", "P1", officialArea(), "ИАОС stations"},
		{"citizens only", "en", "P2", citizenOnly, ""},
		{"unknown source", "en", "P2", unknown, ""},
	} {
		got := areaPage(t, c.lang, c.area).officialLine(c.area, c.metric)
		if got = spokenRE.ReplaceAllString(got, ""); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// spokenRE is what a sighted reader does not see: the spoken unit and the tags.
var spokenRE = regexp.MustCompile(`<span class="visually-hidden">[^<]*</span>|<[^>]*>`)
