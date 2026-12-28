package web_test

import (
	"strings"
	"testing"
	"time"
)

const whoSentence = "The average PM2.5 over the last 24 hours is 18.3"

func TestAreaPageWHOSentence(t *testing.T) {
	rr := renderer(t, compareFixture(t, time.Now()))

	body := fetch(t, rr, "/en/area/mladost").Body.String()
	if !strings.Contains(tagRe.ReplaceAllString(body, ""), whoSentence) {
		t.Errorf("neighbourhood page: missing the WHO sentence")
	}

	// The city comparison block already states the mean and the guideline.
	city := fetch(t, rr, "/en/area/plovdiv").Body.String()
	if strings.Contains(tagRe.ReplaceAllString(city, ""), whoSentence) {
		t.Errorf("city page: repeats the comparison")
	}
}
