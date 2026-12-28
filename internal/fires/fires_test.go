package fires

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"kanarche.eu/internal/config"
)

const header = "latitude,longitude,bright_ti4,scan,track,acq_date,acq_time,satellite,confidence,version,bright_ti5,frp,daynight\n"

var now = time.Date(2026, 12, 27, 14, 0, 0, 0, time.UTC)

func fixture(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/J1.csv")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestParseKeepsNominalAndHighInsideTheBox(t *testing.T) {
	got, err := parse(fixture(t), "NOAA-20")
	if err != nil {
		t.Fatal(err)
	}
	want := []Fire{
		{Lat: 42.1, Lon: 25.3, Detected: time.Date(2026, 12, 27, 0, 22, 0, 0, time.UTC), Satellite: "NOAA-20", Confidence: "nominal", FRP: 4.5},
		{Lat: 42.72, Lon: 24.17, Detected: time.Date(2026, 12, 27, 11, 6, 0, 0, time.UTC), Satellite: "NOAA-20", Confidence: "high", FRP: 12, Static: true},
	}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("parse = %+v, want %+v", got, want)
	}
}

func TestParseBoundingBoxEdges(t *testing.T) {
	for pos, in := range map[string]bool{
		"40.5,21.5": true, "45,29.5": true,
		"40.499,25": false, "45.001,25": false, "42,21.499": false, "42,29.501": false,
	} {
		got, err := parse([]byte(header+pos+",0,0,0,2026-12-27,22,N20,nominal,v,0,1,N\n"), "NOAA-20")
		if err != nil || (len(got) == 1) != in {
			t.Errorf("%s: got %d fires, err %v, want inside=%v", pos, len(got), err, in)
		}
	}
}

func TestParseRejectsWhatIsNotTheCSV(t *testing.T) {
	for name, body := range map[string]string{
		"empty":          "",
		"html":           "<!DOCTYPE html><html><body>Error</body></html>\n",
		"missing column": strings.Replace(header, "confidence", "conf", 1),
		"no row parses":  header + "42,25,0,0,0,2026-12-27,0022,N20,n,v,0,1,N\n",
	} {
		if got, err := parse([]byte(body), "NOAA-20"); err == nil {
			t.Errorf("%s: parse = %v, want an error", name, got)
		}
	}
	if got, err := parse([]byte(header), "NOAA-20"); err != nil || len(got) != 0 {
		t.Errorf("header only: %v, %v, want no fires and no error", got, err)
	}
}

// 0.01 degrees of latitude is 1.11 km.
func TestStaticSiteRadius(t *testing.T) {
	const lat, lon = 42.72, 24.17
	all := staticSites
	defer func() { staticSites = all }()
	staticSites = [][2]float64{{lat, lon}}
	if !isStatic(lat+1.4/111.195, lon) {
		t.Error("1.4 km from a site is not static")
	}
	if isStatic(lat+1.6/111.195, lon) {
		t.Error("1.6 km from a site is static")
	}
}

// The first list was Bulgaria only. A regenerated list must keep these covered.
func TestKnownSitesStayStatic(t *testing.T) {
	for _, s := range [][2]float64{{42.72, 24.17}, {43.23, 27.59}, {42.59, 23.10}, {43.09, 24.17}, {43.28, 23.46}} {
		if !isStatic(s[0], s[1]) {
			t.Errorf("%v is not static", s)
		}
	}
}

type upstream struct {
	status   int
	body     string
	modified time.Time
	since    string
	delay    time.Duration
}

func setup(t *testing.T, ups map[string]*upstream) (*Collector, *Cache) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u := ups[r.URL.Path[1:]]
		time.Sleep(u.delay)
		u.since = r.Header.Get("If-Modified-Since")
		if !u.modified.IsZero() {
			w.Header().Set("Last-Modified", u.modified.Format(http.TimeFormat))
		}
		w.WriteHeader(u.status)
		_, _ = w.Write([]byte(u.body))
	}))
	t.Cleanup(srv.Close)
	cfg := config.Fires{URLs: map[string]string{}, UserAgent: "test", PollInterval: 30 * time.Minute, RetryInterval: time.Minute,
		StaleAfter: 24 * time.Hour, RequestTimeout: 200 * time.Millisecond, MaxPayloadBytes: 4096}
	for name := range ups {
		cfg.URLs[name] = srv.URL + "/" + name
	}
	cache := NewCache(cfg.StaleAfter)
	return NewCollector(cfg, cache), cache
}

func ok(body string) *upstream {
	return &upstream{status: 200, body: body, modified: now.Add(-time.Hour)}
}

const row = "42.1,25.3,0,0,0,2026-12-27,0022,N20,nominal,v,0,1,N\n"

func TestZeroFiresIsNotUnavailable(t *testing.T) {
	c, cache := setup(t, map[string]*upstream{"NOAA-20": ok(header), "NOAA-21": ok(header)})
	if _, _, got := cache.Current(now); got {
		t.Error("available before any fetch")
	}
	if wait := c.Cycle(context.Background()); wait != 30*time.Minute {
		t.Errorf("wait = %v", wait)
	}
	fires, sats, got := cache.Current(now)
	if !got || len(fires) != 0 || len(sats) != 2 {
		t.Errorf("Current = %v %v %v, want available and empty", fires, sats, got)
	}
}

func TestBothFetchesFailingIsUnavailable(t *testing.T) {
	c, cache := setup(t, map[string]*upstream{"NOAA-20": {status: 500}, "NOAA-21": {status: 500}})
	if wait := c.Cycle(context.Background()); wait != time.Minute {
		t.Errorf("wait = %v, want retry", wait)
	}
	if _, _, got := cache.Current(now); got {
		t.Error("available with no successful fetch")
	}
}

func TestStaleLastModifiedIsUnavailable(t *testing.T) {
	old := ok(header + row)
	old.modified = now.Add(-24*time.Hour - time.Second)
	c, cache := setup(t, map[string]*upstream{"NOAA-20": old})
	c.Cycle(context.Background())
	if _, _, got := cache.Current(now); got {
		t.Error("available with a file older than 24 h")
	}
}

func TestOneSatelliteFailingKeepsTheOther(t *testing.T) {
	// The failing one is fetched first.
	c, cache := setup(t, map[string]*upstream{"NOAA-20": {status: 500}, "NOAA-21": ok(header + row)})
	if wait := c.Cycle(context.Background()); wait != time.Minute {
		t.Errorf("wait = %v, want retry", wait)
	}
	fires, sats, got := cache.Current(now)
	if !got || len(fires) != 1 || len(sats) != 1 || sats[0] != "NOAA-21" {
		t.Errorf("Current = %v %v %v", fires, sats, got)
	}
}

func TestFailuresAnd304KeepTheData(t *testing.T) {
	u := ok(header + row)
	c, cache := setup(t, map[string]*upstream{"NOAA-20": u})
	c.Cycle(context.Background())
	for _, next := range []upstream{
		{status: 304},
		{status: 500},
		{status: 200, body: "<html>down</html>", modified: now},
		{status: 200, body: header}, // no Last-Modified
		{status: 200, body: header + strings.Repeat(row, 100), modified: now},
		{status: 200, body: header, modified: now, delay: 400 * time.Millisecond},
	} {
		next.since = ""
		*u = next
		wait := c.Cycle(context.Background())
		if fires, _, got := cache.Current(now); !got || len(fires) != 1 {
			t.Errorf("status %d body %.20q: Current = %v %v, want the earlier fire", next.status, next.body, fires, got)
		}
		if next.status == 304 {
			if wait != 30*time.Minute || u.since != now.Add(-time.Hour).Format(http.TimeFormat) {
				t.Errorf("304: wait %v, If-Modified-Since %q", wait, u.since)
			}
		} else if wait != time.Minute {
			t.Errorf("status %d body %.20q: wait = %v, want retry", next.status, next.body, wait)
		}
	}
}

func TestDetectionsOlderThanADayAreNotServed(t *testing.T) {
	c, cache := setup(t, map[string]*upstream{"NOAA-20": ok(header + row)})
	c.Cycle(context.Background())
	// Detected 2026-12-27 00:22.
	if fires, _, _ := cache.Current(time.Date(2026, 12, 28, 0, 23, 0, 0, time.UTC)); len(fires) != 0 {
		t.Errorf("a detection 24 h 1 min old is served: %v", fires)
	}
}
