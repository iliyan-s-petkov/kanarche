package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"kanarche.eu/internal/quality"
	"kanarche.eu/internal/store"
)

func alertStore(t *testing.T) (context.Context, *pgxpool.Pool, *store.Store) {
	t.Helper()
	ctx, pool, s := newStore(t)
	ts := time.Now().UTC().Truncate(time.Second)
	if err := s.UpsertSensors(ctx, []quality.Scored{sample(1, "P1", 1, quality.FlagOK, ts), sample(2, "P1", 1, quality.FlagOK, ts)}, nil); err != nil {
		t.Fatalf("UpsertSensors: %v", err)
	}
	return ctx, pool, s
}

func alertSub(endpoint string, sensor int64) store.AlertSub {
	high := 50
	return store.AlertSub{
		Endpoint: endpoint, P256dh: []byte{4, 1}, Auth: []byte{2}, SensorID: sensor, Lang: "bg",
		Limits: map[string]store.AlertLimit{"P2": {High: &high}},
	}
}

func TestAlertSaveGetListDelete(t *testing.T) {
	ctx, _, s := alertStore(t)
	sub := alertSub("e1", 1)
	from, to := 22*60, 7*60
	sub.QuietFrom, sub.QuietTo = &from, &to
	if err := s.SaveAlert(ctx, sub, ""); err != nil {
		t.Fatalf("SaveAlert: %v", err)
	}
	got, ok, err := s.GetAlert(ctx, "e1")
	if err != nil || !ok {
		t.Fatalf("GetAlert = %v, %v", ok, err)
	}
	if got.SensorID != 1 || *got.Limits["P2"].High != 50 || got.Limits["P2"].Low != nil || *got.QuietFrom != from || *got.QuietTo != to || string(got.State) != "{}" {
		t.Errorf("got %+v state %s", got, got.State)
	}
	if list, err := s.ListAlerts(ctx); err != nil || len(list) != 1 {
		t.Errorf("ListAlerts = %v, %v", list, err)
	}
	for range 2 {
		if err := s.DeleteAlert(ctx, "e1"); err != nil {
			t.Fatalf("DeleteAlert: %v", err)
		}
	}
	if _, ok, err := s.GetAlert(ctx, "e1"); ok || err != nil {
		t.Errorf("after delete: %v, %v", ok, err)
	}
}

func TestAlertSaveResetsStateAndReplaces(t *testing.T) {
	ctx, _, s := alertStore(t)
	if err := s.SaveAlert(ctx, alertSub("old", 1), ""); err != nil {
		t.Fatal(err)
	}
	read, _, _ := s.GetAlert(ctx, "old")
	if err := s.SaveAlertState(ctx, "old", read.UpdatedAt, []byte(`{"a":1}`)); err != nil {
		t.Fatal(err)
	}
	if got, _, _ := s.GetAlert(ctx, "old"); string(got.State) != `{"a": 1}` {
		t.Errorf("state = %s", got.State)
	}
	if err := s.SaveAlert(ctx, alertSub("old", 2), ""); err != nil {
		t.Fatal(err)
	}
	got, _, _ := s.GetAlert(ctx, "old")
	if string(got.State) != "{}" || got.SensorID != 2 {
		t.Errorf("upsert kept state %s, sensor %d", got.State, got.SensorID)
	}
	// A write based on the earlier read must not land.
	if err := s.SaveAlertState(ctx, "old", read.UpdatedAt, []byte(`{"stale":1}`)); err != nil {
		t.Fatal(err)
	}
	if got, _, _ := s.GetAlert(ctx, "old"); string(got.State) != "{}" {
		t.Errorf("stale state written: %s", got.State)
	}
	if err := s.SaveAlert(ctx, alertSub("new", 1), "old"); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := s.GetAlert(ctx, "old"); ok {
		t.Error("replaced row still there")
	}
	// Nor may it recreate a deleted row.
	if err := s.SaveAlertState(ctx, "old", got.UpdatedAt, []byte(`{}`)); err != nil {
		t.Fatal(err)
	}
	if list, _ := s.ListAlerts(ctx); len(list) != 1 {
		t.Errorf("rows = %d, want 1", len(list))
	}
}

func TestAlertSaveRefusals(t *testing.T) {
	ctx, _, s := alertStore(t)
	if err := s.SaveAlert(ctx, alertSub("x", 999), ""); !errors.Is(err, store.ErrUnknownSensor) {
		t.Errorf("unknown sensor: %v", err)
	}
	store.SetAlertCap(t, 1)
	if err := s.SaveAlert(ctx, alertSub("a", 1), ""); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveAlert(ctx, alertSub("b", 1), ""); !errors.Is(err, store.ErrAlertsFull) {
		t.Errorf("over the cap: %v", err)
	}
	if err := s.SaveAlert(ctx, alertSub("a", 2), ""); err != nil {
		t.Errorf("update at the cap: %v", err)
	}
	if err := s.SaveAlert(ctx, alertSub("b", 1), "a"); err != nil {
		t.Errorf("replace at the cap: %v", err)
	}
	// A refused replace keeps the old row.
	if err := s.SaveAlert(ctx, alertSub("c", 999), "b"); err == nil {
		t.Error("unknown sensor accepted")
	}
	if _, ok, _ := s.GetAlert(ctx, "b"); !ok {
		t.Error("old row lost on a refused replace")
	}
}

func TestAlertReadings(t *testing.T) {
	ctx, pool, s := alertStore(t)
	now := time.Now().UTC().Truncate(time.Second)
	official := store.OfficialSensorIDFloor + 1
	if _, err := pool.Exec(ctx, `INSERT INTO sensor (sensor_id, sensor_type, location, source)
		VALUES ($1, 'station', ST_MakePoint(23.3, 42.7)::geography, 'eea')`, official); err != nil {
		t.Fatal(err)
	}
	var scored []quality.Scored
	for _, id := range []int64{3, 4, 5} {
		scored = append(scored, sample(id, "P1", 1, quality.FlagOK, now))
	}
	if err := s.UpsertSensors(ctx, scored, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.WriteReadings(ctx, []quality.Scored{
		sample(1, "P1", 10, quality.FlagOK, now.Add(-time.Minute)),
		sample(1, "P1", 20, quality.FlagOK, now),
		sample(1, "P2", 5, quality.FlagNoNeighbours, now),
		sample(1, "temperature", 5, quality.FlagOK, now),
		// The newest row is rejected, so the older usable one must not stand in.
		sample(2, "P1", 10, quality.FlagOK, now.Add(-time.Minute)),
		sample(2, "P1", 999, quality.FlagOutOfRange, now),
		sample(3, "P1", 10, quality.FlagOK, now.Add(-3*time.Hour)),
		sample(official, "P1", 30, quality.FlagOK, now.Add(-3*time.Hour)),
		sample(4, "P1", 10, quality.FlagOK, now),
		sample(4, "P2", 11, quality.FlagOK, now),
		sample(5, "P1", 10, quality.FlagOK, now),
	}); err != nil {
		t.Fatalf("WriteReadings: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO sensor_faulty (sensor_id, metric) VALUES (4, 'P1')`); err != nil {
		t.Fatal(err)
	}

	got, err := s.AlertReadings(ctx, []int64{1, 2, 3, 4, official})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Errorf("sensors = %v, want 1, 4 and the station", got)
	}
	if r := got[1]["P1"]; r.Value != 20 || !r.At.Equal(now) || r.Source != "sensor.community" {
		t.Errorf("sensor 1 P1 = %+v", r)
	}
	if len(got[1]) != 2 {
		t.Errorf("sensor 1 metrics = %v", got[1])
	}
	if _, ok := got[4]["P1"]; ok || got[4]["P2"].Value != 11 {
		t.Errorf("faulty metric not left out: %v", got[4])
	}
	if r := got[official]["P1"]; r.Value != 30 || r.Source != "eea" {
		t.Errorf("station = %+v", r)
	}
}

func TestAlertNamesTheOfficialStation(t *testing.T) {
	ctx, pool, s := alertStore(t)
	if _, err := pool.Exec(ctx, `UPDATE sensor SET station_name = 'Младост' WHERE sensor_id = 2`); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[int64]string{1: "", 2: "Младост"} {
		if err := s.SaveAlert(ctx, alertSub("e", id), ""); err != nil {
			t.Fatal(err)
		}
		if got, _, err := s.GetAlert(ctx, "e"); err != nil || got.Station != want {
			t.Errorf("sensor %d: station %q, %v, want %q", id, got.Station, err, want)
		}
	}
}
