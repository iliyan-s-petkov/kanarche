package store_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"kanarche.eu/internal/config"
	"kanarche.eu/internal/store"
)

// seedSides seeds 24 areas that differ in citizen count (0 to 5, some sharing a
// coordinate), official stations (none, fresh, stale) and faulty sensors. Every
// third sensor of area N also belongs to area N+1, except where N+1 has no citizens of its own.
func seedSides(t *testing.T, ctx context.Context, pool *pgxpool.Pool, now time.Time) {
	t.Helper()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("seed: %v\n%s", err, sql)
		}
	}
	exec(`INSERT INTO area (slug, kind, name_bg, name_en, geom)
	      SELECT 'a' || n, 'oblast', 'a', 'a',
	             ST_Buffer(ST_SetSRID(ST_MakePoint(23, 42), 4326)::geography, 1000)::geography
	        FROM generate_series(0, 23) n`)
	// Devices 3 and 4 stand at device 1's address, so three devices can be two stations.
	exec(`INSERT INTO sensor (sensor_id, sensor_type, location)
	      SELECT 1000 + n * 10 + d, 'SDS011',
	             ST_SetSRID(ST_MakePoint(23 + n * 0.01, 42 + (CASE WHEN d IN (3, 4) THEN 1 ELSE d END) * 0.001), 4326)::geography
	        FROM generate_series(0, 23) n, generate_series(1, 5) d WHERE d <= n % 6`)
	exec(`INSERT INTO sensor (sensor_id, sensor_type, location, source, source_ref)
	      SELECT $1::bigint + n, 'EEA', ST_SetSRID(ST_MakePoint(23 + n * 0.01, 42), 4326)::geography, 'eea', 'BG/' || n
	        FROM generate_series(0, 23) n WHERE n / 6 % 3 > 0`, store.OfficialSensorIDFloor)
	exec(`INSERT INTO area_sensor (area_slug, sensor_id)
	      SELECT 'a' || n, sensor_id
	        FROM (SELECT sensor_id, CASE WHEN sensor_id >= $1::bigint THEN sensor_id - $1::bigint
	                                     ELSE (sensor_id - 1000) / 10 END AS n FROM sensor) s
	      UNION
	      SELECT 'a' || (sensor_id - 1000) / 10 + 1, sensor_id FROM sensor
	       WHERE sensor_id < 2000 AND sensor_id % 3 = 0 AND (sensor_id - 1000) / 10 % 6 < 5`, store.OfficialSensorIDFloor)
	// Areas 12 to 17 have an official station that went stale 20 hours ago. Area 9's
	// still reports, but nothing usable in the last 14 hours.
	exec(`INSERT INTO reading (time, sensor_id, metric, value, quality)
	      SELECT $2::timestamptz - m * interval '7 minutes', sensor_id, 'P2',
	             (sensor_id * 31 + m * 17) % 97 + 0.25,
	             (CASE WHEN (sensor_id + m) % 11 = 0 OR (sensor_id = $1::bigint + 9 AND m < 120) THEN 'stuck'
	                   WHEN m % 5 = 0 THEN 'no_neighbours' ELSE 'ok' END)::quality_flag
	        FROM sensor, generate_series(1, 400) m
	       WHERE NOT (sensor_id BETWEEN $1::bigint + 12 AND $1::bigint + 17 AND m < 171)`, store.OfficialSensorIDFloor, now)
	exec(`INSERT INTO reading_hourly (bucket, sensor_id, metric, avg_value, min_value, max_value, sample_count)
	      SELECT time_bucket('1 hour', time), sensor_id, metric, avg(value), min(value), max(value), count(*)
	        FROM reading WHERE quality IN ('ok', 'no_neighbours') GROUP BY 1, 2, 3`)
	exec(`INSERT INTO sensor_faulty (sensor_id, metric)
	      SELECT sensor_id, 'P2' FROM sensor WHERE sensor_id % 23 = 0 OR sensor_id = $1::bigint + 7`, store.OfficialSensorIDFloor)
	exec(`ANALYZE`)
}

func TestCitizenFirstMatchesTheWindowForm(t *testing.T) {
	ctx, pool := migrated(t)
	now := time.Now().UTC().Truncate(time.Minute)
	seedSides(t, ctx, pool, now)
	since, cutoff := now.Add(-40*time.Hour), now.Add(-12*time.Hour)

	collect := func(q string, args ...any) [][]any {
		t.Helper()
		rows, err := pool.Query(ctx, q, args...)
		if err != nil {
			t.Fatalf("query: %v", err)
		}
		out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) ([]any, error) {
			vals, err := r.Values()
			for i, v := range vals {
				// The last bits of a mean depend on the order the rows arrive in.
				if f, ok := v.(float64); ok {
					vals[i] = fmt.Sprintf("%.10g", f)
				}
			}
			return vals, err
		})
		if err != nil {
			t.Fatalf("rows: %v", err)
		}
		return out
	}
	same := func(name, q, part string, threshold, metric, cut int, args ...any) int {
		t.Helper()
		got := collect(q, args...)
		want := collect(store.AsWindowQueryForTesting(t, q, part, threshold, metric, cut), args...)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %d rows differ from the window form's %d", name, len(got), len(want))
		}
		return len(got)
	}

	for _, threshold := range []int{1, 3} {
		total := 0
		for name, q := range map[string]string{"raw": store.AllAreaRawSeriesSQLForTesting, "raw count": store.AllAreaRawSeriesCountSQLForTesting} {
			total += same(name, q, "slug", 6, 1, 7, "P2", since, store.UsableQualityForTesting, 3600.0, 200_000, threshold, cutoff)
		}
		for name, q := range map[string]string{"hourly": store.AllAreaHourlySeriesSQLForTesting, "hourly count": store.AllAreaHourlySeriesCountSQLForTesting} {
			total += same(name, q, "slug", 5, 1, 6, "P2", since, 21600.0, 200_000, threshold, cutoff)
		}
		if total == 0 {
			t.Fatal("no rows compared")
		}
		until := now.Add(-3 * time.Hour)
		for n := range 24 {
			slug := fmt.Sprintf("a%d", n)
			for name, q := range map[string]string{"raw": store.AreaRawSeriesSQLForTesting, "raw band": store.AreaRawBandSQLForTesting} {
				same(slug+" "+name, q, "true", 7, 2, 8, slug, "P2", since, store.UsableQualityForTesting, 3600.0, until, threshold, cutoff)
			}
			for name, q := range map[string]string{"hourly": store.AreaHourlySeriesSQLForTesting, "hourly band": store.AreaHourlyBandSQLForTesting} {
				same(slug+" "+name, q, "true", 6, 2, 7, slug, "P2", since, 21600.0, until, threshold, cutoff)
			}
		}
	}
}

// The side is decided per sensor. Window functions over every sensor and bucket,
// or a hash of every fresh reading, doubled the cost of the series queries.
func TestCitizenFirstPlanStaysPerSensor(t *testing.T) {
	ctx, pool := migrated(t)
	now := time.Now().UTC().Truncate(time.Minute)
	seedSides(t, ctx, pool, now)

	rows, err := pool.Query(ctx, "EXPLAIN (VERBOSE) "+store.AllAreaRawSeriesSQLForTesting,
		"P2", now.Add(-24*time.Hour), store.UsableQualityForTesting, 300.0, 200_000, 3, now.Add(-12*time.Hour))
	if err != nil {
		t.Fatalf("explain: %v", err)
	}
	lines, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatalf("explain rows: %v", err)
	}
	plan := strings.Join(lines, "\n")
	for _, bad := range []string{"WindowAgg", "hashed SubPlan"} {
		if strings.Contains(plan, bad) {
			t.Errorf("plan contains %q:\n%s", bad, plan)
		}
	}
}

// The series timeout guards the public endpoint. The snapshot's reads must
// outlive it, because one cancelled read drops the whole snapshot.
func TestAllAreaSeriesIsNotBoundByTheSeriesTimeout(t *testing.T) {
	ctx, pool := migrated(t)
	s := store.New(pool, config.Store{CoverageThreshold: 3, OfficialFreshnessWindow: 12 * time.Hour}, 200*time.Millisecond)
	since := time.Now().Add(-24 * time.Hour)

	// The lock makes every series query wait, a stand-in for slow reads.
	lock, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer lock.Rollback(ctx)
	if _, err := lock.Exec(ctx, `LOCK TABLE sensor_faulty IN ACCESS EXCLUSIVE MODE`); err != nil {
		t.Fatalf("lock: %v", err)
	}

	errs := make(chan error, 2)
	go func() { _, err := s.AllAreaSeries(ctx, "P2", since, false, time.Hour); errs <- err }()
	go func() { _, err := s.AllAreaSeriesCounts(ctx, "P2", since, false, time.Hour); errs <- err }()

	_, err = s.AreaSeries(ctx, "a", "P2", since, nil, false, time.Hour)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "57014" {
		t.Errorf("AreaSeries err = %v, want a statement timeout: /series keeps its tight bound", err)
	}
	time.Sleep(400 * time.Millisecond)
	if err := lock.Rollback(ctx); err != nil {
		t.Fatalf("unlock: %v", err)
	}
	for range 2 {
		if err := <-errs; err != nil {
			t.Errorf("snapshot read: %v", err)
		}
	}
}
