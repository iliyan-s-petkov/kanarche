package eea_test

import (
	"maps"
	"net/http"
	"testing"
	"time"

	"kanarche.eu/internal/store"
	"kanarche.eu/internal/upstream/eea"
)

// One import must move rows an older version stored one hour late, gap edges
// and newest row included, and fill the hourly rows it never wrote.
func TestRunOnceRepairsRowsStoredOneHourLate(t *testing.T) {
	stamps := []int{1, 2, 3, 6, 7}
	valueOf := func(o obs) int64 { return int64(10 + o.hour) }
	var observations []obs
	for _, h := range stamps {
		observations = append(observations, obs{pointA, h, 1})
	}
	file := parquetFileOf(t, valueOf, observations...)
	srv := twoFileServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/a.parquet" {
			_, _ = w.Write(file)
			return
		}
		http.NotFound(w, r)
	})
	ctx, s := newStoreForCollector(t)
	cfg := testConfig(srv.URL, srv.URL+"/metadata.csv")
	cfg.MetadataCache = t.TempDir()

	ids, err := s.UpsertStations(ctx, []store.StationUpsert{{
		SourceRef: pointA, Code: "BG0070A", Name: "x", Lon: 24.75, Lat: 42.14, LastSeen: time.Now().UTC(),
	}})
	if err != nil {
		t.Fatal(err)
	}
	day := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, h := range stamps {
		at, v := day.Add(time.Duration(h)*time.Hour), float64(10+h)
		if _, err := s.Pool().Exec(ctx,
			`INSERT INTO reading (time, sensor_id, metric, value, quality) VALUES ($1, $2, 'P2', $3, 'ok')`,
			at, ids[pointA], v); err != nil {
			t.Fatal(err)
		}
		if h == 2 {
			continue // an hour the watermark skipped
		}
		if _, err := s.Pool().Exec(ctx,
			`INSERT INTO reading_hourly (bucket, sensor_id, metric, avg_value, min_value, max_value, sample_count)
			 VALUES ($1, $2, 'P2', $3, $3, $3, 1)`, at, ids[pointA], v); err != nil {
			t.Fatal(err)
		}
	}

	st, err := eea.NewCollector(cfg, s, shippedScorer(t)).RunOnce(ctx)
	if err != nil {
		t.Fatalf("RunOnce: %v", err)
	}

	want := map[int]float64{0: 11, 1: 12, 2: 13, 5: 16, 6: 17}
	for name, sql := range map[string]string{
		"reading":        `SELECT time, value FROM reading`,
		"reading_hourly": `SELECT bucket, avg_value FROM reading_hourly`,
	} {
		rows, err := s.Pool().Query(ctx, sql)
		if err != nil {
			t.Fatal(err)
		}
		got := map[int]float64{}
		for rows.Next() {
			var at time.Time
			var v float64
			if err := rows.Scan(&at, &v); err != nil {
				t.Fatal(err)
			}
			got[int(at.Sub(day).Hours())] = v
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		if !maps.Equal(got, want) {
			t.Errorf("%s by UTC hour = %v, want %v", name, got, want)
		}
	}
	if st.Misplaced != 4 {
		t.Errorf("Misplaced = %d, want 4 (two hours, raw and hourly)", st.Misplaced)
	}
}
