package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"kanarche.eu/internal/store"
)

func newStation(t *testing.T, ctx context.Context, s *store.Store) int64 {
	t.Helper()
	const ref = "BG/SPO-BG0070A_00005_100"
	ids, err := s.UpsertStations(ctx, []store.StationUpsert{{
		SourceRef: ref, Code: "BG0070A", Name: "x", Lon: 24.75, Lat: 42.14, LastSeen: time.Now().UTC(),
	}})
	if err != nil {
		t.Fatal(err)
	}
	return ids[ref]
}

func writeStation(t *testing.T, ctx context.Context, s *store.Store, rs ...store.StationReading) {
	t.Helper()
	if _, err := s.WriteStationReadings(ctx, rs); err != nil {
		t.Fatalf("WriteStationReadings: %v", err)
	}
}

func p1(id int64, at time.Time, value float64, flag string) store.StationReading {
	return store.StationReading{SensorID: id, Metric: "P1", Value: value, Timestamp: at, Quality: flag}
}

// rowAt returns the value a query finds for one sensor and time, if any.
func rowAt(t *testing.T, ctx context.Context, pool *pgxpool.Pool, sql string, id int64, at time.Time) (float64, bool) {
	t.Helper()
	var v float64
	err := pool.QueryRow(ctx, sql, id, at).Scan(&v)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false
	}
	if err != nil {
		t.Fatal(err)
	}
	return v, true
}

const (
	hourlySQL = `SELECT avg_value FROM reading_hourly WHERE sensor_id = $1 AND metric = 'P1' AND bucket = $2`
	rawSQL    = `SELECT value FROM reading WHERE sensor_id = $1 AND metric = 'P1' AND time = $2`
)

func wantHourly(t *testing.T, ctx context.Context, pool *pgxpool.Pool, id int64, at time.Time, want float64) {
	t.Helper()
	if v, ok := rowAt(t, ctx, pool, hourlySQL, id, at); !ok || v != want {
		t.Errorf("hourly at %v = %v (found %v), want %v", at, v, ok, want)
	}
}

func TestLateStationReadingReachesTheHourlyTable(t *testing.T) {
	ctx, pool, s := newStore(t)
	id := newStation(t, ctx, s)
	now := time.Now().UTC().Truncate(time.Hour)
	if _, _, err := s.RollupBacklog(ctx, now, 10); err != nil {
		t.Fatal(err)
	}
	late := now.Add(-8 * time.Hour)

	writeStation(t, ctx, s, p1(id, late, 31.5, "ok"))
	if _, _, err := s.RollupBacklog(ctx, now, 10); err != nil {
		t.Fatal(err)
	}

	wantHourly(t, ctx, pool, id, late, 31.5)
}

func TestCorrectedStationReadingUpdatesTheHourlyTable(t *testing.T) {
	ctx, pool, s := newStore(t)
	id := newStation(t, ctx, s)
	at := time.Date(2026, 9, 9, 8, 0, 0, 0, time.UTC)

	writeStation(t, ctx, s, p1(id, at, 31.5, "ok"))
	writeStation(t, ctx, s, p1(id, at, 33, "ok"))

	wantHourly(t, ctx, pool, id, at, 33)
}

func TestStationReadingTurnedInvalidLeavesTheHourlyTable(t *testing.T) {
	ctx, pool, s := newStore(t)
	id := newStation(t, ctx, s)
	at := time.Date(2026, 9, 9, 8, 0, 0, 0, time.UTC)
	next := at.Add(time.Hour)

	writeStation(t, ctx, s, p1(id, at, 31.5, "ok"), p1(id, next, 20, "ok"))
	writeStation(t, ctx, s, p1(id, at, 31.5, "source_invalid"), p1(id, next, 20, "ok"))

	if v, ok := rowAt(t, ctx, pool, hourlySQL, id, at); ok {
		t.Errorf("hourly at %v = %v, want no row for an invalid hour", at, v)
	}
	wantHourly(t, ctx, pool, id, next, 20)
}

// An hourly row whose raw reading has aged out must survive a write around it.
func TestStationWriteKeepsHourlyRowsWithoutRawReadings(t *testing.T) {
	ctx, pool, s := newStore(t)
	id := newStation(t, ctx, s)
	at := time.Date(2026, 9, 9, 8, 0, 0, 0, time.UTC)
	middle := at.Add(time.Hour)
	writeStation(t, ctx, s, p1(id, middle, 12, "ok"))
	if _, err := pool.Exec(ctx, `DELETE FROM reading WHERE sensor_id = $1`, id); err != nil {
		t.Fatal(err)
	}

	writeStation(t, ctx, s, p1(id, at, 10, "ok"), p1(id, at.Add(2*time.Hour), 14, "source_invalid"))

	wantHourly(t, ctx, pool, id, middle, 12)
}

// The raw row is already stored, so the write changes nothing in reading.
func TestUnchangedStationReadingFillsAMissingHourlyRow(t *testing.T) {
	ctx, pool, s := newStore(t)
	id := newStation(t, ctx, s)
	at := time.Date(2026, 9, 9, 8, 0, 0, 0, time.UTC)
	if _, err := pool.Exec(ctx,
		`INSERT INTO reading (time, sensor_id, metric, value, quality) VALUES ($1, $2, 'P1', 31.5, 'ok')`,
		at, id); err != nil {
		t.Fatal(err)
	}

	writeStation(t, ctx, s, p1(id, at, 31.5, "ok"))

	wantHourly(t, ctx, pool, id, at, 31.5)
}

func TestStationReadingAndItsHourlyRowCommitTogether(t *testing.T) {
	ctx, pool, s := newStore(t)
	id := newStation(t, ctx, s)
	at := time.Date(2026, 9, 9, 8, 0, 0, 0, time.UTC)
	if _, err := pool.Exec(ctx, `ALTER TABLE reading_hourly ADD CONSTRAINT no_writes CHECK (avg_value < 0)`); err != nil {
		t.Fatal(err)
	}

	n, err := s.WriteStationReadings(ctx, []store.StationReading{p1(id, at, 31.5, "ok")})
	if err == nil {
		t.Fatal("WriteStationReadings succeeded, want the rollup error")
	}
	if n != 0 {
		t.Errorf("written = %d, want 0 after a rollback", n)
	}
	if _, ok := rowAt(t, ctx, pool, rawSQL, id, at); ok {
		t.Error("raw row stored without its hourly row")
	}
}

func TestDeleteMisplacedReadingsKeepsOtherValues(t *testing.T) {
	ctx, pool, s := newStore(t)
	id := newStation(t, ctx, s)
	at := time.Date(2026, 9, 9, 8, 0, 0, 0, time.UTC)
	copied, genuine := at.Add(time.Hour), at.Add(5*time.Hour)
	writeStation(t, ctx, s, p1(id, at, 10, "ok"), p1(id, copied, 10, "ok"), p1(id, genuine, 77, "ok"))

	n, err := s.DeleteMisplacedReadings(ctx, []store.StationReading{
		p1(id, copied, 10, "ok"), p1(id, genuine, 10, "ok"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Errorf("deleted = %d rows, want the raw and the hourly one", n)
	}
	for _, sql := range []string{rawSQL, hourlySQL} {
		if _, ok := rowAt(t, ctx, pool, sql, id, copied); ok {
			t.Errorf("misplaced row still stored: %s", sql)
		}
		if v, ok := rowAt(t, ctx, pool, sql, id, genuine); !ok || v != 77 {
			t.Errorf("row with another value = %v (found %v), want 77: %s", v, ok, sql)
		}
		if _, ok := rowAt(t, ctx, pool, sql, id, at); !ok {
			t.Errorf("row that was not named is gone: %s", sql)
		}
	}
}
