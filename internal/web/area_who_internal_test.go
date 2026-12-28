package web

import (
	"strings"
	"testing"
	"time"
)

func TestAreaWHODaySentence(t *testing.T) {
	rr := acRenderer(t)
	t0 := time.Date(2026, 9, 27, 12, 0, 0, 0, time.UTC)
	row := func(metric string, mean float64) AreaRow {
		return AreaRow{Covered: true, HasValue: true, Values: map[string]float64{metric: 500}, Day24Mean: map[string]float64{metric: mean}}
	}
	for _, c := range []struct {
		lang, metric string
		mean         float64
		badge, text  string
	}{
		{"bg", "P2", 22.5, "1,5× СЗО за 24 ч.", "Средната стойност на ФПЧ2.5 за последните 24 часа е 22,5 µg/m³. Препоръчителната стойност на СЗО е 15 µg/m³."},
		{"en", "P2", 22.5, "1.5× WHO over 24 h", "The average PM2.5 over the last 24 hours is 22.5 µg/m³. The WHO guideline is 15 µg/m³."},
		{"en", "P1", 90, "2.0× WHO over 24 h", "The average PM10 over the last 24 hours is 90.0 µg/m³. The WHO guideline is 45 µg/m³."},
		// 15.7/15 rounds to 1.0, 15.8/15 to 1.1. The live value (500) never counts.
		{"en", "P2", 15.7, "", ""},
		{"en", "P2", 15.8, "1.1× WHO over 24 h", "The average PM2.5 over the last 24 hours is 15.8 µg/m³. The WHO guideline is 15 µg/m³."},
		{"en", "temperature", 90, "", ""},
	} {
		p := acPageData(rr, c.lang, t0, t0)
		p.DefaultMetric = c.metric
		r := row(c.metric, c.mean)
		p.Area = &r
		if got := p.areaWHOBadge(r); got != c.badge {
			t.Errorf("%s %s %v: badge = %q, want %q", c.lang, c.metric, c.mean, got, c.badge)
		}
		got := stripSpoken(string(p.areaWHODayHTML(r)))
		want := ""
		if c.text != "" {
			want = `<p class="area-day">` + c.text + `</p>`
		}
		if got != want {
			t.Errorf("%s %s %v: sentence = %q, want %q", c.lang, c.metric, c.mean, got, want)
		}
	}

	p := acPageData(rr, "en", t0, t0.Add(48*time.Hour))
	r := row("P2", 30)
	p.DefaultMetric, p.Area = "P2", &r
	if got := string(p.areaWHODayHTML(r)) + p.areaWHOBadge(r); got != "" {
		t.Errorf("stale text = %q", got)
	}
	p = acPageData(rr, "en", t0, t0)
	r.Day24Mean = nil
	p.DefaultMetric, p.Area = "P2", &r
	if got := string(p.areaWHODayHTML(r)) + p.areaWHOBadge(r); got != "" {
		t.Errorf("text without a 24h mean = %q", got)
	}
}

// stripSpoken drops the screen-reader unit words and the aria wrapper, leaving the visible text.
func stripSpoken(s string) string {
	for {
		i := strings.Index(s, `<span class="visually-hidden">`)
		if i < 0 {
			break
		}
		j := strings.Index(s[i:], `</span>`)
		s = s[:i] + s[i+j+len(`</span>`):]
	}
	return strings.ReplaceAll(strings.ReplaceAll(s, `<span aria-hidden="true">`, ""), `</span>`, "")
}
