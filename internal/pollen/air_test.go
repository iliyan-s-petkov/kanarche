package pollen_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"kanarche.eu/internal/pollen"
	"kanarche.eu/internal/store"
)

// airSeries is a two-hour location with the given raw pm10 and dust JSON.
func airSeries(pm10, dust string) string {
	base := series([]string{"2026-10-04T00:00", "2026-10-04T01:00"}, []string{"3", "3"}, []string{"4", "4"})
	return strings.Replace(base, `"birch_pollen":[`, `"pm10":`+pm10+`,"dust":`+dust+`,"birch_pollen":[`, 1)
}

func TestParseAirDropsHoursWithoutPM10AndKeepsNullDust(t *testing.T) {
	cells := []store.PollenCell{{LonC: 2320, LatC: 4260}, {LonC: 2340, LatC: 4260}}
	body := "[" + airSeries("[20.5,null]", "[1,2]") + "," + airSeries("[-1,30]", "[1,null]") + "]"
	got, err := pollen.ParseAir([]byte(body), cells)
	if err != nil {
		t.Fatalf("ParseAir: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("got %+v, want one hour per cell", got)
	}
	if a := got[0]; a.LonC != 2320 || a.ValidAt.Hour() != 0 || a.PM10 != 20.5 || a.Dust == nil || *a.Dust != 1 {
		t.Errorf("first = %+v", a)
	}
	if b := got[1]; b.LonC != 2340 || b.ValidAt.Hour() != 1 || b.PM10 != 30 || b.Dust != nil {
		t.Errorf("second = %+v", b)
	}
}

func TestParseAirChecksTheUnit(t *testing.T) {
	cells := []store.PollenCell{{LonC: 2320, LatC: 4260}}
	for unit, ok := range map[string]bool{`"\u03bcg/m³"`: true, `"mg/m³"`: false, `7`: false} {
		body := "[" + strings.Replace(airSeries("[1,2]", "[1,2]"), `"time":"iso8601"`, `"time":"iso8601","pm10":`+unit, 1) + "]"
		if _, err := pollen.ParseAir([]byte(body), cells); (err == nil) != ok {
			t.Errorf("unit %s: err = %v, want accepted = %v", unit, err, ok)
		}
		if rows, err := pollen.Parse([]byte(body), cells, []string{"ragweed", "birch"}); err != nil || len(rows) != 4 {
			t.Errorf("unit %s: pollen = %d rows, %v; want 4", unit, len(rows), err)
		}
	}
}

// Whatever happens to pm10 and dust, the stored pollen is the same.
func TestRunOncePollenIsUnaffectedByAirFaults(t *testing.T) {
	good := airSeries("[20,30]", "[1,2]")
	for _, tc := range []struct {
		name    string
		second  string
		err     error
		wantAir int
	}{
		{"good", good, nil, 4},
		{"write fails", good, errors.New("boom"), 4},
		{"all null", airSeries("[null,null]", "[null,null]"), nil, 2},
		{"null arrays", airSeries("null", "null"), nil, 0},
		{"missing", series([]string{"2026-10-04T00:00", "2026-10-04T01:00"}, []string{"3", "3"}, []string{"4", "4"}), nil, 0},
		{"short pm10", airSeries("[20]", "[1,2]"), nil, 0},
		{"short dust", airSeries("[20,30]", "[1]"), nil, 0},
		{"text values", airSeries(`["a","b"]`, "[1,2]"), nil, 0},
		{"object", airSeries("{}", "[1,2]"), nil, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// One cell per request: the first batch is good, the second is the case.
			bodies := []string{good, tc.second}
			requests := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte("[" + bodies[requests%2] + "]"))
				requests++
			}))
			defer srv.Close()
			cfg := testConfig()
			cfg.URL, cfg.PointsPerReq = srv.URL, 1
			fs := &fakeStore{cells: []store.PollenCell{{LonC: 2320, LatC: 4260}, {LonC: 2340, LatC: 4260}}, airErr: tc.err}
			c := pollen.NewCollector(cfg, fs)
			now := time.Date(2026, 10, 4, 9, 15, 0, 0, time.UTC)
			c.SetClockForTesting(func() time.Time { return now })

			n, err := c.RunOnce(context.Background())
			if err != nil || n != 8 || len(fs.written) != 8 {
				t.Errorf("RunOnce = %d, %v with %d pollen rows; want 8, nil, 8", n, err, len(fs.written))
			}
			if len(fs.air) != tc.wantAir {
				t.Errorf("air rows = %d, want %d", len(fs.air), tc.wantAir)
			}
			want := store.AirForecastRun{FetchedAt: now, Zone: "Europe/Sofia", ReachM: 25000, Country: "BG"}
			if tc.wantAir > 0 && fs.airRun != want {
				t.Errorf("run = %+v, want %+v", fs.airRun, want)
			}
			if requests != 2 {
				t.Errorf("requests = %d, want 2", requests)
			}
		})
	}
}
