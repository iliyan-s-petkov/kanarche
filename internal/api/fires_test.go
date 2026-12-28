package api_test

import (
	"net/http"
	"testing"
	"time"

	"kanarche.eu/internal/fires"
)

const firesPath = "/api/v1/fires"

var firesNow = time.Date(2026, 12, 27, 14, 0, 0, 0, time.UTC)

func TestFiresBody(t *testing.T) {
	d := deps(t, fixture(t))
	d.Clock = func() time.Time { return firesNow }
	d.Config.Fires.MaxAge = 5 * time.Minute
	d.Fires = fires.NewCache(24 * time.Hour)
	d.Fires.Store("NOAA-20", []fires.Fire{{
		Lat: 42.72, Lon: 24.17, Detected: firesNow.Add(-2 * time.Hour), Satellite: "NOAA-20",
		Confidence: "high", FRP: 12.5, Static: true,
	}}, firesNow.Add(-time.Hour))
	rec := serve(t, d, get(firesPath, "203.0.113.9"))
	want := `{"satellites":["NOAA-20"],"fires":[{"lat":42.72,"lon":24.17,"detected":"2026-12-27T12:00:00Z",` +
		`"satellite":"NOAA-20","confidence":"high","frp":12.5,"static":true}]}`
	if rec.Code != http.StatusOK || rec.Body.String() != want {
		t.Errorf("GET = %d %s\nwant %s", rec.Code, rec.Body, want)
	}
	if got := rec.Header().Get("Cache-Control"); got != "public, max-age=300" {
		t.Errorf("Cache-Control = %q", got)
	}
	if rec.Header().Get("ETag") == "" {
		t.Error("no ETag")
	}
}

func TestNoFiresIsAnEmptyListAndNoDataIs503(t *testing.T) {
	d := deps(t, fixture(t))
	d.Clock = func() time.Time { return firesNow }
	// A nil cache is also what a disabled config never fills.
	for name, c := range map[string]*fires.Cache{"nil": nil, "never fetched": fires.NewCache(24 * time.Hour)} {
		d.Fires = c
		if rec := serve(t, d, get(firesPath, "203.0.113.9")); rec.Code != http.StatusServiceUnavailable {
			t.Errorf("%s cache: %d", name, rec.Code)
		}
	}
	d.Fires = fires.NewCache(24 * time.Hour)
	d.Fires.Store("NOAA-20", nil, firesNow)
	if rec := serve(t, d, get(firesPath, "203.0.113.9")); rec.Code != http.StatusOK || rec.Body.String() != `{"satellites":["NOAA-20"],"fires":[]}` {
		t.Errorf("empty: %d %s", rec.Code, rec.Body)
	}
}
