package store_test

import (
	"testing"
	"time"

	"kanarche.eu/internal/store"
)

func twoStations(t *testing.T, ctx contextT, s *store.Store) (p1ID, secondP1ID, no2ID int64) {
	t.Helper()
	now := time.Now().UTC()
	ids, err := s.UpsertStations(ctx, []store.StationUpsert{
		{SourceRef: "a", Code: "BG0050A", Lon: 23.32, Lat: 42.69, LastSeen: now},
		{SourceRef: "b", Code: "BG0050A", Lon: 23.32, Lat: 42.69, LastSeen: now},
		{SourceRef: "c", Code: "BG0052A", Lon: 23.33, Lat: 42.70, LastSeen: now},
	})
	if err != nil {
		t.Fatal(err)
	}
	return ids["a"], ids["b"], ids["c"]
}

// Two devices of one pollutant give one point per hour, and a rejected, faulty or community reading gives none.
func TestOfficialHours(t *testing.T) {
	ctx, pool, s := newStore(t)
	a, b, c := twoStations(t, ctx, s)
	now := time.Now().UTC().Truncate(time.Hour)
	h1, h2 := now.Add(-2*time.Hour), now.Add(-time.Hour)
	seedSensor(t, ctx, pool, 1, 23.3, 42.7)
	if _, err := pool.Exec(ctx, `INSERT INTO reading_hourly VALUES ($1, 1, 'P1', 99, 99, 99, 1)`, h1); err != nil {
		t.Fatal(err)
	}
	writeStation(t, ctx, s,
		p1(a, now.Add(-24*time.Hour), 500, "ok"), // on the excluded edge of the window
		p1(a, h1, 10, "ok"), p1(b, h1, 20, "ok"), p1(a, h2, 30, "ok"), p1(b, h2, 900, "source_invalid"),
		p1(c, h1, 40, "ok"),
	)
	if _, err := pool.Exec(ctx, `INSERT INTO sensor_faulty (sensor_id, metric) VALUES ($1, 'P1')`, c); err != nil {
		t.Fatal(err)
	}

	got, err := s.OfficialHours(ctx, []string{"P1", "P2"}, now.Add(-24*time.Hour), now)
	if err != nil {
		t.Fatal(err)
	}
	pts := got["BG0050A"]["P1"]
	if len(got) != 1 || len(got["BG0050A"]) != 1 || len(pts) != 2 {
		t.Fatalf("got %+v, want two P1 points of BG0050A only", got)
	}
	if !pts[0].Time.Equal(h1) || pts[0].Value != 15 || !pts[1].Time.Equal(h2) || pts[1].Value != 30 {
		t.Errorf("points = %+v, want 15 at %v and 30 at %v", pts, h1, h2)
	}
}

// Any pollutant counts, a rejected reading does not, and a reading past raw retention is still found.
func TestOfficialLastReadings(t *testing.T) {
	ctx, pool, s := newStore(t)
	a, b, c := twoStations(t, ctx, s)
	now := time.Now().UTC().Truncate(time.Hour)
	no2 := func(id int64, at time.Time, flag string) store.StationReading {
		return store.StationReading{SensorID: id, Metric: "NO2", Value: 5, Timestamp: at, Quality: flag}
	}
	old := now.AddDate(0, 0, -33)
	writeStation(t, ctx, s,
		p1(a, now.Add(-50*time.Hour), 10, "ok"),
		no2(b, now.Add(-40*time.Hour), "ok"),
		no2(b, now.Add(-30*time.Hour), "source_invalid"),
		no2(b, now.Add(3*time.Hour), "ok"), // ahead of our clock
	)
	if _, err := s.WriteStationHours(ctx, []store.StationReading{no2(c, old, "ok")}); err != nil {
		t.Fatal(err)
	}
	// A fault today does not erase the station's earlier readings.
	if _, err := pool.Exec(ctx, `INSERT INTO sensor_faulty (sensor_id, metric) VALUES ($1, 'NO2')`, c); err != nil {
		t.Fatal(err)
	}

	got, err := s.OfficialLastReadings(ctx, now.AddDate(0, 0, -35), now)
	if err != nil {
		t.Fatal(err)
	}
	pm, gas, stopped := got["BG0050A"]["P1"], got["BG0050A"]["NO2"], got["BG0052A"]["NO2"]
	if len(got) != 2 || len(got["BG0050A"]) != 2 || !gas.Time.Equal(now.Add(-40*time.Hour)) || !stopped.Time.Equal(old) {
		t.Errorf("got %v, want BG0050A NO2 40 h ago and BG0052A at %v", got, old)
	}
	if pm.SensorID != a || gas.SensorID != b || stopped.SensorID != c {
		t.Errorf("devices = %d, %d, %d, want %d, %d, %d", pm.SensorID, gas.SensorID, stopped.SensorID, a, b, c)
	}
	if got, err = s.OfficialLastReadings(ctx, now.AddDate(0, 0, -32), now); err != nil || len(got) != 1 {
		t.Errorf("32 days back = %v (%v), want BG0050A only", got, err)
	}
}
