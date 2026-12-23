package snapshot_test

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"kanarche.eu/internal/snapshot"
)

// Official hours arrive late and get corrected, so a later build must show them.
func TestTimelapsePicksUpLateAndCorrectedHours(t *testing.T) {
	ctx, pool := migrated(t)
	seed(t, ctx, pool)
	s, h := testStore(t, pool), testHolder(t)
	now := time.Now().UTC().Truncate(time.Hour).Add(5 * time.Minute)
	put := func(hoursAgo int, value float64) {
		t.Helper()
		if _, err := pool.Exec(ctx,
			`INSERT INTO reading_hourly (bucket, sensor_id, metric, avg_value, min_value, max_value, sample_count)
			 VALUES ($1, 100, 'P2', $2, $2, $2, 1)
			 ON CONFLICT (sensor_id, metric, bucket) DO UPDATE SET avg_value = EXCLUDED.avg_value`,
			now.Truncate(time.Hour).Add(-time.Duration(hoursAgo)*time.Hour), value); err != nil {
			t.Fatal(err)
		}
	}
	values := func(at time.Time) []float64 {
		t.Helper()
		snap, err := snapshot.Build(ctx, s, h, at)
		if err != nil {
			t.Fatalf("Build: %v", err)
		}
		h.Store(snap)
		body, ok := snap.TimelapseBody("P2", "24h", snapshot.HexResolutionKM)
		if !ok {
			t.Fatal("no 24h timelapse body")
		}
		var p struct {
			Frames []struct {
				V []*float64 `json:"v"`
			} `json:"frames"`
		}
		if err := json.Unmarshal(body.JSON, &p); err != nil {
			t.Fatal(err)
		}
		var out []float64
		for _, f := range p.Frames {
			for _, v := range f.V {
				if v != nil {
					out = append(out, *v)
				}
			}
		}
		return out
	}

	put(5, 50)
	put(2, 20)
	if got, want := values(now), []float64{50, 20}; !slices.Equal(got, want) {
		t.Fatalf("first build = %v, want %v", got, want)
	}

	put(5, 55)
	put(4, 40)
	if got, want := values(now.Add(time.Hour)), []float64{55, 40, 20}; !slices.Equal(got, want) {
		t.Errorf("next hour's build = %v, want %v", got, want)
	}
}
