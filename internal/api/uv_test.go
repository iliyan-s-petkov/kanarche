package api_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"kanarche.eu/internal/api"
	"kanarche.eu/internal/snapshot"
	"kanarche.eu/internal/uv"
)

var uvNow = time.Date(2026, 7, 14, 11, 20, 0, 0, time.UTC)

// uvHours is 14 July in Sofia, flat zero with one hour at peak.
func uvHours(t *testing.T, peak float64) []uv.Hour {
	t.Helper()
	zone, err := time.LoadLocation("Europe/Sofia")
	if err != nil {
		t.Fatal(err)
	}
	var out []uv.Hour
	first := time.Date(2026, 7, 14, 0, 0, 0, 0, zone)
	for h := first; h.Before(first.AddDate(0, 0, 1)); h = h.Add(time.Hour) {
		v := 0.0
		if h.Hour() == 13 {
			v = peak
		}
		out = append(out, uv.Hour{At: h, Value: v})
	}
	return out
}

// uvDeps has three provinces and a city, and a cache holding peaks (nil peaks: no cache).
func uvDeps(t *testing.T, fetched time.Time, peaks map[string]float64) api.Deps {
	t.Helper()
	snap := fixture(t)
	for slug, kind := range map[string]string{"varna-oblast": "oblast", "burgas-oblast": "oblast", "ruse-oblast": "oblast", "varna": "city"} {
		snap.KnownSlugs[slug] = snapshot.AreaMeta{Slug: slug, Kind: kind}
	}
	d := deps(t, snap)
	d.Clock = func() time.Time { return uvNow }
	if peaks != nil {
		d.UV = uv.NewCache(time.Hour)
		hours := map[string][]uv.Hour{}
		for slug, p := range peaks {
			hours[slug] = uvHours(t, p)
		}
		d.UV.Store(hours, fetched)
	}
	return d
}

func TestUVMapServesTodaysPeakPerProvince(t *testing.T) {
	d := uvDeps(t, uvNow, map[string]float64{"varna-oblast": 2.5, "burgas-oblast": 8.4, "varna": 9})
	rec := serve(t, d, get("/api/v1/uv", "203.0.113.9"))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	want := `{"date":"2026-07-14","forecast":true,"areas":[{"slug":"burgas-oblast","value":8,"level":3},{"slug":"varna-oblast","value":3,"level":1}],` +
		`"attribution":{"text":"UV index forecast by Open-Meteo.com, CC BY 4.0","url":"https://open-meteo.com/"}}`
	if got := rec.Body.String(); got != want {
		t.Errorf("body = %s\nwant %s", got, want)
	}
	if cc := rec.Header().Get("Cache-Control"); !strings.HasPrefix(cc, "public") {
		t.Errorf("Cache-Control = %q, want public", cc)
	}
}

func TestUVMapETag(t *testing.T) {
	peaks := map[string]float64{"varna-oblast": 5}
	etag := serve(t, uvDeps(t, uvNow, peaks), get("/api/v1/uv", "203.0.113.9")).Header().Get("ETag")
	req := get("/api/v1/uv", "203.0.113.9")
	req.Header.Set("If-None-Match", etag)
	if rec := serve(t, uvDeps(t, uvNow, peaks), req); etag == "" || rec.Code != http.StatusNotModified {
		t.Errorf("ETag %q: status = %d, want 304", etag, rec.Code)
	}
	req = get("/api/v1/uv", "203.0.113.9")
	req.Header.Set("If-None-Match", etag)
	if rec := serve(t, uvDeps(t, uvNow, map[string]float64{"varna-oblast": 6}), req); rec.Code != http.StatusOK || rec.Header().Get("ETag") == etag {
		t.Errorf("changed value: status = %d, ETag = %q", rec.Code, rec.Header().Get("ETag"))
	}
}

func TestUVMapWithoutAForecastIs503(t *testing.T) {
	for name, d := range map[string]api.Deps{
		"nil cache":   uvDeps(t, uvNow, nil),
		"empty cache": uvDeps(t, uvNow, map[string]float64{}),
		"stale":       uvDeps(t, uvNow.Add(-2*time.Hour), map[string]float64{"varna-oblast": 5}),
		"city only":   uvDeps(t, uvNow, map[string]float64{"varna": 5}),
		"no snapshot": deps(t, nil),
	} {
		if rec := serve(t, d, get("/api/v1/uv", "203.0.113.9")); rec.Code != http.StatusServiceUnavailable {
			t.Errorf("%s: status = %d, want 503", name, rec.Code)
		}
	}
}
