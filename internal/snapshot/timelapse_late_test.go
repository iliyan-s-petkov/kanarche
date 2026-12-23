package snapshot_test

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"kanarche.eu/internal/snapshot"
)

type timelapseBuilds struct {
	t     *testing.T
	put   func(at time.Time, value float64)
	build func(at time.Time) []float64
}

// newTimelapseBuilds writes P2 rollup hours for one sensor and returns the 24h
// timelapse values of successive builds, oldest first.
func newTimelapseBuilds(t *testing.T) timelapseBuilds {
	t.Helper()
	ctx, pool := migrated(t)
	seed(t, ctx, pool)
	s, h := testStore(t, pool), testHolder(t)
	put := func(at time.Time, value float64) {
		t.Helper()
		if _, err := pool.Exec(ctx,
			`INSERT INTO reading_hourly (bucket, sensor_id, metric, avg_value, min_value, max_value, sample_count)
			 VALUES ($1, 100, 'P2', $2, $2, $2, 1)
			 ON CONFLICT (sensor_id, metric, bucket) DO UPDATE SET avg_value = EXCLUDED.avg_value`,
			at, value); err != nil {
			t.Fatal(err)
		}
	}
	build := func(at time.Time) []float64 {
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
	return timelapseBuilds{t: t, put: put, build: build}
}

func (b timelapseBuilds) want(at time.Time, want ...float64) {
	b.t.Helper()
	if got := b.build(at); !slices.Equal(got, want) {
		b.t.Errorf("build at %v = %v, want %v", at, got, want)
	}
}

// Official hours arrive late and get corrected, so the next hour's build must
// show them. Within the hour the old part of the span is not read again, even
// for a metric that lags by hours.
func TestTimelapseReadsTheWholeSpanOncePerHour(t *testing.T) {
	b := newTimelapseBuilds(t)
	hour := time.Now().UTC().Truncate(time.Hour)

	b.put(hour.Add(-12*time.Hour), 50)
	b.put(hour.Add(-9*time.Hour), 20)
	b.want(hour.Add(5*time.Minute), 50, 20)

	b.put(hour.Add(-12*time.Hour), 55)
	b.put(hour.Add(-10*time.Hour), 40)
	b.want(hour.Add(10*time.Minute), 50, 20)
	b.want(hour.Add(65*time.Minute), 55, 40, 20)
}

// The hour that just closed can be rolled up after the hour's first build.
func TestTimelapsePicksUpTheClosedHourWithinTheHour(t *testing.T) {
	b := newTimelapseBuilds(t)
	hour := time.Now().UTC().Truncate(time.Hour)

	b.put(hour.Add(-2*time.Hour), 20)
	b.want(hour.Add(time.Minute), 20)

	b.put(hour.Add(-time.Hour), 30)
	b.want(hour.Add(6*time.Minute), 20, 30)
	b.want(hour.Add(11*time.Minute), 20, 30)
}

// A metric with no rows yet must not read the whole span on every build.
func TestTimelapseWithoutRowsReadsOnlyTheClosedHour(t *testing.T) {
	b := newTimelapseBuilds(t)
	hour := time.Now().UTC().Truncate(time.Hour)
	b.want(hour.Add(time.Minute))

	b.put(hour.Add(-9*time.Hour), 20)
	b.put(hour.Add(-time.Hour), 30)
	b.want(hour.Add(6*time.Minute), 30)
	b.want(hour.Add(61*time.Minute), 20, 30)
}
