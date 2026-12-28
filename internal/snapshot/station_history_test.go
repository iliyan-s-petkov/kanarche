package snapshot_test

import (
	"testing"
	"time"

	"kanarche.eu/internal/snapshot"
	"kanarche.eu/internal/store"
)

// The collector stamps every station with its own clock: the snapshot reports the measurement times instead,
// and keeps the last reading of a station that stopped.
func TestBuildStationMeansAndLastReadings(t *testing.T) {
	ctx, pool := migrated(t)
	seed(t, ctx, pool)
	s := testStore(t, pool)
	now := time.Now().UTC()
	ids, err := s.UpsertStations(ctx, []store.StationUpsert{
		{SourceRef: "a", Code: "BG0050A", Lon: 23.32, Lat: 42.69, LastSeen: now},
		{SourceRef: "b", Code: "BG0052A", Lon: 23.33, Lat: 42.70, LastSeen: now},
		{SourceRef: "c", Code: "BG0040A", Lon: 23.31, Lat: 42.73, LastSeen: now},
		{SourceRef: "d", Code: "BG0040A", Lon: 23.31, Lat: 42.73, LastSeen: now},
	})
	if err != nil {
		t.Fatal(err)
	}
	top := now.Truncate(time.Hour)
	var rs []store.StationReading
	hours := func(ref, metric string, n int, value float64) {
		for i := range n {
			rs = append(rs, store.StationReading{SensorID: ids[ref], Metric: metric, Value: value,
				Timestamp: top.Add(-time.Duration(3+i) * time.Hour), Quality: "ok"})
		}
	}
	hours("a", "P1", 18, 20)
	hours("c", "P1", 17, 30)
	hours("d", "NO2", 20, 40)
	stopped := top.AddDate(0, 0, -31)
	rs = append(rs, store.StationReading{SensorID: ids["b"], Metric: "SO2", Value: 4, Timestamp: stopped, Quality: "ok"})
	if _, err := s.WriteStationReadings(ctx, rs, true); err != nil {
		t.Fatal(err)
	}

	h := testHolder(t)
	snap, err := snapshot.Build(ctx, s, h, now)
	if err != nil {
		t.Fatal(err)
	}
	measured := top.Add(-3 * time.Hour)
	full := snap.StationReadings["BG0050A"]
	if !full.LastSeen.Equal(measured) || !full.LastReading.Equal(measured) {
		t.Errorf("times = %v, %v, want the measurement time %v", full.LastSeen, full.LastReading, measured)
	}
	if len(full.Day24Mean) != 1 || full.Day24Mean["P1"] != 20 {
		t.Errorf("18 hours: means = %v, want P1 20", full.Day24Mean)
	}
	if got := snap.StationReadings["BG0040A"]; len(got.Day24Mean) != 0 || got.Values["NO2"] != 40 {
		t.Errorf("17 hours of P1 and 20 of NO2: %+v, want no mean", got)
	}
	if got := snap.StationReadings["BG0040A"]; len(got.Hours["NO2"]) != 20 || got.Last["P1"].SensorID != ids["c"] || got.Last["NO2"].SensorID != ids["d"] {
		t.Errorf("BG0040A hours = %d, devices = %v, want 20 NO2 hours and devices %d, %d", len(got.Hours["NO2"]), got.Last, ids["c"], ids["d"])
	}
	gone := snap.StationReadings["BG0052A"]
	if !gone.LastReading.Equal(stopped) || !gone.LastSeen.IsZero() || len(gone.Values) != 0 {
		t.Errorf("stopped station = %+v, want only LastReading %v", gone, stopped)
	}
	if gone.Last["SO2"].SensorID != ids["b"] {
		t.Errorf("stopped station devices = %v, want SO2 %d", gone.Last, ids["b"])
	}
}
