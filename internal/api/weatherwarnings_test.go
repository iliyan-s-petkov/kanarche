package api_test

import (
	"net/http"
	"testing"
	"time"

	"kanarche.eu/internal/api"
	"kanarche.eu/internal/meteoalarm"
)

const warningsPath = "/api/v1/weather-warnings"

var warningsNow = time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)

func testWarning(level int, expires time.Time) meteoalarm.Warning {
	return meteoalarm.Warning{
		Level: level, Slugs: []string{"kardzhali-oblast", "smolyan-oblast"},
		Sent: warningsNow.Add(-2 * time.Hour), Onset: warningsNow.Add(10 * time.Hour), Expires: expires,
		BG: meteoalarm.Text{Headline: "Дъжд", Description: "До 40 mm <b>"},
		EN: meteoalarm.Text{Headline: "Rain", Description: "Up to 40 mm"},
	}
}

func warningsDeps(t *testing.T, fetched time.Time, w ...meteoalarm.Warning) api.Deps {
	t.Helper()
	d := deps(t, fixture(t))
	d.Clock = func() time.Time { return warningsNow }
	d.Warnings = meteoalarm.NewCache(7 * time.Minute)
	d.Warnings.Store(w, fetched)
	return d
}

func TestWeatherWarningsBody(t *testing.T) {
	d := warningsDeps(t, warningsNow, testWarning(3, warningsNow.Add(34*time.Hour)), testWarning(2, warningsNow))
	d.Config.MeteoAlarm.MaxAge = time.Minute
	rec := serve(t, d, get(warningsPath, "203.0.113.9"))
	want := `{"warnings":[{"level":3,"areas":["kardzhali-oblast","smolyan-oblast"],"sent":"2026-12-21T10:00:00Z",` +
		`"onset":"2026-12-21T22:00:00Z","expires":"2026-12-22T22:00:00Z",` +
		`"bg":{"headline":"Дъжд","description":"До 40 mm \u003cb\u003e"},"en":{"headline":"Rain","description":"Up to 40 mm"}}]}`
	if got := rec.Body.String(); rec.Code != http.StatusOK || got != want {
		t.Errorf("status = %d, body = %s\nwant 200, %s", rec.Code, got, want)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "public, max-age=60" {
		t.Errorf("Cache-Control = %q", cc)
	}
}

func TestNoWeatherWarningsIsAnEmptyList(t *testing.T) {
	rec := serve(t, warningsDeps(t, warningsNow), get(warningsPath, "203.0.113.9"))
	if got := rec.Body.String(); rec.Code != http.StatusOK || got != `{"warnings":[]}` {
		t.Errorf("status = %d, body = %s, want 200 and an empty list", rec.Code, got)
	}
}

// An unknown state must not read as "no warnings".
func TestWeatherWarningsWithoutFreshDataAre503(t *testing.T) {
	live := testWarning(3, warningsNow.Add(time.Hour))
	off := warningsDeps(t, warningsNow, live)
	off.Warnings = nil
	never := warningsDeps(t, warningsNow, live)
	never.Warnings = meteoalarm.NewCache(7 * time.Minute)
	for name, d := range map[string]api.Deps{
		"off": off, "never fetched": never,
		"stale": warningsDeps(t, warningsNow.Add(-7*time.Minute-time.Second), live),
	} {
		rec := serve(t, d, get(warningsPath, "203.0.113.9"))
		if cc := rec.Header().Get("Cache-Control"); rec.Code != http.StatusServiceUnavailable || cc != "no-store" {
			t.Errorf("%s: status = %d, Cache-Control = %q, want 503 and no-store", name, rec.Code, cc)
		}
	}
}
