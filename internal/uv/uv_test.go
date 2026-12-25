package uv_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"kanarche.eu/internal/config"
	"kanarche.eu/internal/snapshot"
	"kanarche.eu/internal/uv"
)

var sofia = func() *time.Location {
	l, err := time.LoadLocation("Europe/Sofia")
	if err != nil {
		panic(err)
	}
	return l
}()

func at(y int, m time.Month, d, h int) time.Time { return time.Date(y, m, d, h, 0, 0, 0, sofia) }

// hours is every hour from the local midnight of first for n local days.
func hours(first time.Time, days int, value func(time.Time) float64) []uv.Hour {
	var out []uv.Hour
	for t := first; t.Before(first.AddDate(0, 0, days)); t = t.Add(time.Hour) {
		out = append(out, uv.Hour{At: t, Value: value(t)})
	}
	return out
}

func flat(v float64) func(time.Time) float64 { return func(time.Time) float64 { return v } }

func cacheWith(h []uv.Hour, fetched time.Time) *uv.Cache {
	c := uv.NewCache(24 * time.Hour)
	c.Store(map[string][]uv.Hour{"varna": h}, fetched)
	return c
}

func TestLevelComesFromTheRoundedValue(t *testing.T) {
	for v, want := range map[float64]int{0: 0, 2.49: 0, 2.5: 1, 5.49: 1, 5.5: 2, 7.49: 2, 7.5: 3, 10.49: 3, 10.5: 4, 14: 4} {
		if got := uv.Level(v); got != want {
			t.Errorf("Level(%v) = %d, want %d", v, got, want)
		}
	}
}

func TestPeakIsTheFirstHourOfTheUnroundedMaximum(t *testing.T) {
	now := at(2026, 7, 14, 9)
	h := hours(at(2026, 7, 14, 0), 2, func(x time.Time) float64 {
		switch x.Hour() {
		case 12:
			return 7.6
		case 13, 14:
			return 8.4
		case 9:
			return 3.2
		}
		return 1
	})
	f, ok := cacheWith(h, now).Forecast("varna", now.Add(30*time.Minute))
	if !ok {
		t.Fatal("no forecast")
	}
	if f.Today.Peak != 8.4 || f.Today.PeakHour != 13 {
		t.Errorf("peak = %v at %d, want 8.4 at 13", f.Today.Peak, f.Today.PeakHour)
	}
	if f.Now != 3.2 {
		t.Errorf("now = %v, want 3.2", f.Now)
	}
	if f.Tomorrow == nil || len(f.Tomorrow.Hours) != 24 {
		t.Errorf("tomorrow = %+v, want a full day", f.Tomorrow)
	}
}

func TestMidnightRolloverWithAnOldFetch(t *testing.T) {
	h := hours(at(2026, 7, 14, 0), 3, func(x time.Time) float64 { return float64(x.Day() - 10) })
	c := cacheWith(h, at(2026, 7, 14, 4))
	f, ok := c.Forecast("varna", at(2026, 7, 15, 0))
	if !ok {
		t.Fatal("no forecast 20 hours after the fetch")
	}
	if f.Today.Peak != 5 || f.Tomorrow == nil || f.Tomorrow.Peak != 6 {
		t.Errorf("today %v tomorrow %+v, want 5 and 6", f.Today.Peak, f.Tomorrow)
	}
}

func TestDaysAreCutInSofiaOnDSTDays(t *testing.T) {
	for _, day := range []time.Time{at(2026, 3, 29, 0), at(2026, 10, 25, 0)} {
		want := int(day.AddDate(0, 0, 1).Sub(day) / time.Hour)
		if want == 24 {
			t.Fatalf("%v is not a DST day", day)
		}
		f, ok := cacheWith(hours(day, 2, flat(1)), day).Forecast("varna", day.Add(12*time.Hour))
		if !ok || len(f.Today.Hours) != want {
			t.Errorf("%v: ok=%v hours=%d, want %d", day, ok, len(f.Today.Hours), want)
		}
		if _, ok := cacheWith(hours(day, 1, flat(1))[1:], day).Forecast("varna", day.Add(12*time.Hour)); ok {
			t.Errorf("%v: a day missing its first hour was served", day)
		}
	}
}

func TestPartialStaleAndUnknownHaveNoForecast(t *testing.T) {
	now := at(2026, 7, 14, 10)
	full := hours(at(2026, 7, 14, 0), 2, flat(2))
	if f, ok := cacheWith(full[:47], now).Forecast("varna", now); !ok || f.Tomorrow != nil {
		t.Errorf("partial tomorrow: ok=%v tomorrow=%v, want today only", ok, f.Tomorrow)
	}
	if _, ok := cacheWith(full[:23], now).Forecast("varna", now); ok {
		t.Error("partial today was served")
	}
	c := cacheWith(full, now)
	if _, ok := c.Forecast("ruse", now); ok {
		t.Error("an area without data has a forecast")
	}
	if _, ok := c.Forecast("varna", now.Add(24*time.Hour)); !ok {
		t.Error("data exactly stale_after old was dropped")
	}
	if _, ok := c.Forecast("varna", now.Add(24*time.Hour+time.Second)); ok {
		t.Error("stale data was served")
	}
	var none *uv.Cache
	if _, ok := none.Forecast("varna", now); ok {
		t.Error("nil cache has a forecast")
	}
}

func testConfig(url string) config.UV {
	return config.UV{URL: url, UserAgent: "kanarche.eu collector (+https://kanarche.eu)",
		RequestTimeout: time.Second, PointsPerReq: 2, MaxPayloadBytes: 1 << 20,
		StaleAfter: 24 * time.Hour, PollInterval: 3 * time.Hour, RetryInterval: 10 * time.Minute}
}

const series = `{"hourly":{"time":[1783976400,1783980000,1783983600],"uv_index":[1.5,null,%s]}}`

func server(t *testing.T, reply func(n int) (int, string)) *httptest.Server {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		code, body := reply(len(strings.Split(r.URL.Query().Get("latitude"), ",")))
		w.WriteHeader(code)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(s.Close)
	return s
}

// good answers like the API: an object for one point, an array for more.
func good(n int) (int, string) {
	one := fmt.Sprintf(series, "2.5")
	if n == 1 {
		return 200, one
	}
	return 200, "[" + strings.Repeat(one+",", n-1) + one + "]"
}

var three = []uv.Point{{Slug: "a", Lat: 42.1, Lon: 23.1}, {Slug: "b", Lat: 43, Lon: 24}, {Slug: "c", Lat: 44, Lon: 25}}

func TestFetchBatchesAndDropsNulls(t *testing.T) {
	var queries []string
	var agent string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		queries = append(queries, r.URL.RawQuery)
		agent = r.Header.Get("User-Agent")
		_, body := good(len(strings.Split(r.URL.Query().Get("latitude"), ",")))
		_, _ = w.Write([]byte(body))
	}))
	defer s.Close()
	got, err := uv.New(testConfig(s.URL)).Fetch(context.Background(), three)
	if err != nil {
		t.Fatal(err)
	}
	if len(queries) != 2 || len(got) != 3 {
		t.Fatalf("requests=%d areas=%d, want 2 and 3", len(queries), len(got))
	}
	if agent != testConfig("").UserAgent {
		t.Errorf("User-Agent = %q", agent)
	}
	for _, want := range []string{"latitude=42.1000%2C43.0000", "longitude=23.1000%2C24.0000", "hourly=uv_index",
		"timezone=Europe%2FSofia", "timeformat=unixtime", "forecast_days=3", "past_days=1"} {
		if !strings.Contains(queries[0], want) {
			t.Errorf("query %q lacks %q", queries[0], want)
		}
	}
	h := got["c"]
	if len(h) != 2 || h[0].Value != 1.5 || h[1].Value != 2.5 || h[1].At.Unix() != 1783983600 {
		t.Errorf("hours = %+v, want the null dropped", h)
	}
}

func TestFetchRefusesBadReplies(t *testing.T) {
	one := fmt.Sprintf(series, "2")
	for name, c := range map[string]struct {
		code int
		body string
		max  int64
	}{
		"status":        {500, "[" + one + "," + one + "]", 1 << 20},
		"wrong count":   {200, "[" + one + "]", 1 << 20},
		"oversized":     {200, "[" + one + "," + one + "]", 50},
		"uneven":        {200, `[{"hourly":{"time":[1],"uv_index":[1,2]}},` + one + `]`, 1 << 20},
		"missing value": {200, `[{"hourly":{"time":[1]}},` + one + `]`, 1 << 20},
	} {
		cfg := testConfig(server(t, func(int) (int, string) { return c.code, c.body }).URL)
		cfg.MaxPayloadBytes = c.max
		if _, err := uv.New(cfg).Fetch(context.Background(), three[:2]); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func holder() *snapshot.Holder {
	h := snapshot.NewHolder(config.Series{}, config.Wind{})
	h.Store(&snapshot.Snapshot{KnownSlugs: map[string]snapshot.AreaMeta{
		"varna": {Slug: "varna", Kind: "city", CentroidLat: 43.2, CentroidLon: 27.9},
		"bg":    {Slug: "bg", Kind: "country", CentroidLat: 42, CentroidLon: 25},
	}})
	return h
}

func TestCollectorFetchesEveryAreaButTheCountryAndKeepsOldData(t *testing.T) {
	now := at(2026, 7, 14, 10)
	fail := false
	var points int
	s := server(t, func(n int) (int, string) {
		points = n
		if fail {
			return 502, ""
		}
		var times, vals []string
		for _, h := range hours(at(2026, 7, 14, 0), 1, flat(4)) {
			times = append(times, fmt.Sprint(h.At.Unix()))
			vals = append(vals, "4")
		}
		return 200, `{"hourly":{"time":[` + strings.Join(times, ",") + `],"uv_index":[` + strings.Join(vals, ",") + `]}}`
	})
	cache := uv.NewCache(24 * time.Hour)
	c := uv.NewCollector(testConfig(s.URL), cache, holder())
	c.SetClockForTesting(func() time.Time { return now })
	if wait := c.Cycle(context.Background()); wait != 3*time.Hour {
		t.Errorf("wait after success = %v, want poll_interval", wait)
	}
	if points != 1 {
		t.Errorf("points = %d, want 1 (no country)", points)
	}
	fail = true
	if wait := c.Cycle(context.Background()); wait != 10*time.Minute {
		t.Errorf("wait after failure = %v, want retry_interval", wait)
	}
	if f, ok := cache.Forecast("varna", now); !ok || f.Now != 4 {
		t.Errorf("after a failed fetch: ok=%v, want the old data", ok)
	}
}

func TestCollectorWithoutASnapshotRetries(t *testing.T) {
	c := uv.NewCollector(testConfig("http://127.0.0.1:1"), uv.NewCache(time.Hour), snapshot.NewHolder(config.Series{}, config.Wind{}))
	if wait := c.Cycle(context.Background()); wait != 10*time.Minute {
		t.Errorf("wait = %v, want retry_interval", wait)
	}
}

func TestLoopStopsWithTheContext(t *testing.T) {
	c := uv.NewCollector(testConfig(server(t, good).URL), uv.NewCache(time.Hour), holder())
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); c.Loop(ctx) }()
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Loop did not return")
	}
}
