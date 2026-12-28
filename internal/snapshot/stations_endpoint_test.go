package snapshot_test

import (
	"encoding/json"
	"testing"
	"time"

	"kanarche.eu/internal/snapshot"
	"kanarche.eu/internal/store"
)

// A reading older than the official freshness window (13 h) is left out; the station stays listed.
func TestBuildStationsBodyDropsStaleValues(t *testing.T) {
	ctx, pool := migrated(t)
	seed(t, ctx, pool)
	s := testStore(t, pool)
	now := time.Now().UTC()
	ids, err := s.UpsertStations(ctx, []store.StationUpsert{
		{SourceRef: "BG/SPO-BG0050A_00008_100", Code: "BG0050A", Lon: 23.32, Lat: 42.69, LastSeen: now},
		{SourceRef: "BG/SPO-BG0052A_00008_100", Code: "BG0052A", Lon: 23.33, Lat: 42.70, LastSeen: now},
	})
	if err != nil {
		t.Fatal(err)
	}
	fresh := now.Truncate(time.Hour).Add(-11 * time.Hour)
	if _, err := s.WriteStationReadings(ctx, []store.StationReading{
		{SensorID: ids["BG/SPO-BG0050A_00008_100"], Metric: "NO2", Value: 31, Timestamp: fresh, Quality: "ok"},
		{SensorID: ids["BG/SPO-BG0052A_00008_100"], Metric: "NO2", Value: 40, Timestamp: now.Add(-14 * time.Hour), Quality: "ok"},
	}, true); err != nil {
		t.Fatal(err)
	}

	snap, err := snapshot.Build(ctx, s, testHolder(t), now)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Stations []struct {
			Code   string `json:"code"`
			Values map[string]struct {
				Value float64   `json:"value"`
				Time  time.Time `json:"time"`
			} `json:"values"`
		} `json:"stations"`
	}
	if err := json.Unmarshal(snap.OfficialStationsBody.JSON, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Stations) != 2 {
		t.Fatalf("stations = %+v, want 2", got.Stations)
	}
	if v := got.Stations[0].Values["NO2"]; v.Value != 31 || !v.Time.Equal(fresh) {
		t.Errorf("fresh station NO2 = %+v, want 31 at %v", v, fresh)
	}
	if len(got.Stations[1].Values) != 0 {
		t.Errorf("stale station values = %+v, want none", got.Stations[1].Values)
	}
}
