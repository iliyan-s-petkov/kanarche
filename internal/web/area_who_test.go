package web_test

import (
	"strings"
	"testing"
	"time"
)

const (
	whoPill     = `<span class="who-pill">1.2× WHO over 24 h</span>`
	whoSentence = "The average PM2.5 over the last 24 hours is 18.3"
)

func TestAreaPageWHOBadge(t *testing.T) {
	rr := renderer(t, compareFixture(t, time.Now()))

	body := fetch(t, rr, "/en/area/mladost").Body.String()
	pill := strings.Index(body, whoPill)
	chip := strings.Index(body, `<span class="chip">`)
	if pill < 0 || chip < 0 || pill < chip {
		t.Fatalf("pill at %d, chip at %d", pill, chip)
	}
	if !strings.Contains(tagRe.ReplaceAllString(body, ""), whoSentence) {
		t.Errorf("neighbourhood page: missing the WHO sentence")
	}

	// The city comparison block already states the mean and the guideline.
	city := fetch(t, rr, "/en/area/plovdiv").Body.String()
	if !strings.Contains(city, whoPill) {
		t.Errorf("city page: missing the pill")
	}
	if strings.Contains(tagRe.ReplaceAllString(city, ""), whoSentence) {
		t.Errorf("city page: repeats the comparison")
	}
}
