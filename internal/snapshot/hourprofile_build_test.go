package snapshot_test

import (
	"testing"
	"time"

	"kanarche.eu/internal/config"
	"kanarche.eu/internal/snapshot"
	"kanarche.eu/internal/store"
)

// Sofia has three stations, Plovdiv has one, which is under the coverage threshold.
// Four more Sofia sensors are faulty on PM10. The rollup drops their hours, else they would set the median.
func TestBuildSetsHourProfile(t *testing.T) {
	ctx, pool := migrated(t)
	seed(t, ctx, pool)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("seed: %v\n%s", err, sql)
		}
	}
	exec(`INSERT INTO sensor (sensor_id, sensor_type, location)
	      SELECT id, 'SDS011', ST_SetSRID(ST_MakePoint(lon, lat), 4326)::geography
	        FROM (SELECT 103 + n AS id, 23.3259 + n * 0.001 AS lon, 42.6977 AS lat FROM generate_series(0, 3) n
	              UNION ALL SELECT 200, 24.75, 42.15) v`)
	exec(`INSERT INTO area_sensor (area_slug, sensor_id)
	      SELECT CASE WHEN sensor_id = 200 THEN 'plovdiv' ELSE 'sofia' END, sensor_id FROM sensor WHERE sensor_id >= 103`)
	exec(`INSERT INTO reading_hourly (bucket, sensor_id, metric, avg_value, min_value, max_value, sample_count)
	      SELECT b, id, 'P1', v, v, v, 1
	        FROM (SELECT b, id, CASE WHEN extract(hour FROM b AT TIME ZONE 'Europe/Sofia') IN (13, 14, 15) THEN 12 ELSE 24 END AS v
	                FROM generate_series(date_trunc('hour', now()) - interval '16 days', now(), interval '1 hour') b,
	                     unnest(ARRAY[100, 101, 102, 200]) id) s`)

	cfg := testConfig(t)
	cfg.Store.Faulty = config.Faulty{Window: 24 * time.Hour, Share: 0.5, MinReadings: 1}
	s := store.New(pool, cfg.Store, cfg.Database.StatementTimeouts.Series)
	exec(`INSERT INTO reading (time, sensor_id, metric, value, quality)
	      SELECT b + m * interval '10 minutes', id, 'P1', 900, CASE WHEN m = 0 THEN 'ok' ELSE 'stuck' END::quality_flag
	        FROM generate_series(date_trunc('hour', now()) - interval '15 days', now() - interval '1 hour', interval '1 hour') b,
	             generate_series(0, 2) m, generate_series(103, 106) id`)
	for i := 1; i <= 15*24; i++ {
		if _, err := s.RollupHour(ctx, time.Now().Add(-time.Duration(i)*time.Hour)); err != nil {
			t.Fatal(err)
		}
	}

	h := testHolder(t)
	var got *snapshot.HourProfile
	// The first build starts the query and a later one carries the result.
	for deadline := time.Now().Add(20 * time.Second); got == nil && time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		snap, err := snapshot.Build(ctx, s, h, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		got = snap.KnownSlugs["sofia"].HourProfile
		if p := snap.KnownSlugs["plovdiv"].HourProfile; p != nil {
			t.Fatalf("plovdiv has one station and a profile: %+v", p)
		}
	}
	if got == nil || got.Days != 14 || !got.HasWindow || got.WindowStart != 13 || got.WindowEnd != 16 || got.Hours[0] > 25 {
		t.Fatalf("profile = %+v, want 14 days near 24 and window 13 to 16", got)
	}
}
