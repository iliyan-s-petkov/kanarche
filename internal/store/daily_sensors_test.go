package store_test

import (
	"slices"
	"testing"
	"time"

	"kanarche.eu/internal/store"
)

// The daily series lists the sensors behind each recent day, from the same side as the value.
func TestAllAreaDailySeriesListsTheSensorsOfRecentDays(t *testing.T) {
	ctx, pool := migrated(t)
	s := store.New(pool, fewStationsConfig(), testSeriesTimeout)

	seedArea(t, ctx, pool, "listed", "oblast", 23.0, 42.0)
	official := int64(store.OfficialSensorIDFloor + 1)
	seedSensor(t, ctx, pool, 41, 23.0, 42.0)
	seedSensor(t, ctx, pool, 42, 23.0, 42.0)
	seedOfficialSensorReading(t, ctx, pool, official, 23.0, 42.0, "P2", 90, time.Now())
	assignAreas(t, ctx, pool)
	today := time.Now().UTC().Truncate(24 * time.Hour)
	day := func(n int) time.Time { return today.Add(-time.Duration(n) * 24 * time.Hour) }
	seedHourly(t, ctx, pool, 41, "P2", day(20).Add(time.Hour), 10, 1)
	seedHourly(t, ctx, pool, 41, "P2", day(14).Add(time.Hour), 10, 1)
	seedHourly(t, ctx, pool, 41, "P2", day(3).Add(time.Hour), 10, 1)
	seedHourly(t, ctx, pool, 41, "P2", day(3).Add(2*time.Hour), 10, 1)
	seedHourly(t, ctx, pool, 42, "P2", day(3).Add(time.Hour), 20, 1)
	seedHourly(t, ctx, pool, official, "P2", day(3).Add(time.Hour), 90, 1)

	series, sensors, err := s.AllAreaDailySeries(ctx, "P2", day(30), day(14), 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	pts := series["listed"]
	if len(pts) != 3 || pts[2].Value != 15 {
		t.Fatalf("series = %v, want 3 days and a last value of 15", pts)
	}
	got := sensors["listed"]
	if len(got) != 2 || !got[0].Time.Equal(day(14)) || !got[1].Time.Equal(day(3)) {
		t.Fatalf("sensor days = %v, want days 14 and 3", got)
	}
	slices.Sort(got[1].IDs)
	if !slices.Equal(got[0].IDs, []int64{41}) || !slices.Equal(got[1].IDs, []int64{41, 42}) {
		t.Errorf("ids = %v and %v, want [41] and [41 42]", got[0].IDs, got[1].IDs)
	}
}
