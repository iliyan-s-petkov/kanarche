package eea_test

import (
	"context"
	"maps"
	"net/http"
	"slices"
	"testing"
	"time"

	"kanarche.eu/internal/store"
	"kanarche.eu/internal/upstream/eea"
)

// rereads runs one collector over successive versions of the same file.
type rereads struct {
	t   *testing.T
	ctx context.Context
	s   *store.Store
	run func(body []byte) error
	c   *eea.Collector
	st  *eea.Stats
}

func newRereads(t *testing.T) rereads {
	t.Helper()
	var body []byte
	srv := twoFileServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/a.parquet" {
			_, _ = w.Write(body)
			return
		}
		http.NotFound(w, r)
	})
	ctx, s := newStoreForCollector(t)
	cfg := testConfig(srv.URL, srv.URL+"/metadata.csv")
	cfg.MetadataCache = t.TempDir()
	c := collectorAt(day2020, cfg, s, shippedScorer(t))
	var st eea.Stats
	return rereads{t: t, ctx: ctx, s: s, c: c, st: &st, run: func(b []byte) error {
		body = b
		var err error
		st, err = c.RunOnce(ctx)
		return err
	}}
}

func (r rereads) mustRun(body []byte) {
	r.t.Helper()
	if err := r.run(body); err != nil {
		r.t.Fatalf("RunOnce: %v", err)
	}
}

func (r rereads) exec(sql string) {
	r.t.Helper()
	if _, err := r.s.Pool().Exec(r.ctx, sql); err != nil {
		r.t.Fatal(err)
	}
}

// wantHourly compares reading_hourly by file stamp, which is one hour past UTC.
func (r rereads) wantHourly(want map[int]float64) {
	r.t.Helper()
	rows, err := r.s.Pool().Query(r.ctx, `SELECT bucket, avg_value FROM reading_hourly`)
	if err != nil {
		r.t.Fatal(err)
	}
	defer rows.Close()
	got := map[int]float64{}
	for rows.Next() {
		var at time.Time
		var v float64
		if err := rows.Scan(&at, &v); err != nil {
			r.t.Fatal(err)
		}
		got[int(at.Sub(day2020).Hours())+1] = v
	}
	if err := rows.Err(); err != nil {
		r.t.Fatal(err)
	}
	if !maps.Equal(got, want) {
		r.t.Errorf("reading_hourly by stamp = %v, want %v", got, want)
	}
}

func tenPlusHour(o obs) int64 { return int64(10 + o.hour) }

// Hourly rows are set to 99 between reads, so any hour recomputed shows.
func TestLaterReadRecomputesOnlyTheHoursThatChanged(t *testing.T) {
	r := newRereads(t)
	first := []obs{{pointA, 1, 1}, {pointA, 2, 1}, {pointA, 3, 1}, {pointA, 4, 1}, {pointA, 5, 1}}
	r.mustRun(parquetFileOf(t, tenPlusHour, first...))
	r.wantHourly(map[int]float64{1: 11, 2: 12, 3: 13, 4: 14, 5: 15})
	r.exec(`UPDATE reading_hourly SET avg_value = 99`)

	r.mustRun(parquetFileOf(t, tenPlusHour, first...))
	r.wantHourly(map[int]float64{1: 99, 2: 99, 3: 99, 4: 99, 5: 99})

	corrected := func(o obs) int64 {
		if o.hour == 2 {
			return 50
		}
		return tenPlusHour(o)
	}
	r.mustRun(parquetFileOf(t, corrected,
		obs{pointA, 1, 1}, obs{pointA, 2, 1}, obs{pointA, 3, 1}, obs{pointA, 4, -1}, obs{pointA, 5, 1}, obs{pointA, 7, 1}))
	r.wantHourly(map[int]float64{1: 99, 2: 50, 3: 99, 5: 99, 7: 17})
}

func TestReadAfterAFailedOneRecomputesEveryHour(t *testing.T) {
	// More than one chunk, so the store failure leaves a part of the file written.
	const hours = 3000
	var file []obs
	want := map[int]float64{}
	valueOf := func(o obs) int64 {
		if o.hour == hours {
			return 777
		}
		return int64(o.hour%500 + 1)
	}
	for h := range hours {
		file = append(file, obs{pointA, h, 1})
		want[h] = float64(h%500 + 1)
	}

	for name, fail := range map[string]func(r rereads, body []byte){
		"decode": func(r rereads, _ []byte) { r.mustRun([]byte("not parquet")) },
		"store": func(r rereads, body []byte) {
			r.exec(`ALTER TABLE reading ADD CONSTRAINT no_777 CHECK (value <> 777)`)
			if err := r.run(body); err == nil {
				r.t.Fatal("want a store error")
			}
			r.exec(`ALTER TABLE reading DROP CONSTRAINT no_777`)
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRereads(t)
			r.mustRun(parquetFileOf(t, valueOf, file...))
			r.wantHourly(want)
			r.exec(`DELETE FROM reading_hourly WHERE bucket < '2020-01-02'`)

			later := parquetFileOf(t, valueOf, append(slices.Clone(file), obs{pointA, hours, 1})...)
			fail(r, later)
			r.mustRun(later)

			healed := maps.Clone(want)
			healed[hours] = 777
			r.wantHourly(healed)
		})
	}
}
