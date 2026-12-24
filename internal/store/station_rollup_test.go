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
	if _, err := s.WriteStationReadings(ctx, rs, true); err != nil {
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

	n, err := s.WriteStationReadings(ctx, []store.StationReading{p1(id, at, 31.5, "ok")}, false)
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

// A CHECK that no real value passes makes any rollup of a usable hour fail.
func TestChangedOnlyWriteWithoutChangesRollsNothingUp(t *testing.T) {
	ctx, pool, s := newStore(t)
	id := newStation(t, ctx, s)
	at := time.Date(2026, 9, 9, 8, 0, 0, 0, time.UTC)
	rs := []store.StationReading{p1(id, at, 10, "ok"), p1(id, at.Add(time.Hour), 20, "ok")}
	writeStation(t, ctx, s, rs...)
	if _, err := pool.Exec(ctx, `DELETE FROM reading_hourly`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `ALTER TABLE reading_hourly ADD CONSTRAINT no_writes CHECK (avg_value < 0)`); err != nil {
		t.Fatal(err)
	}

	n, err := s.WriteStationReadings(ctx, rs, false)
	if err != nil || n != 0 {
		t.Errorf("unchanged write = %d rows, %v, want 0 rows and no rollup", n, err)
	}
	if _, err := s.WriteStationReadings(ctx, rs, true); err == nil {
		t.Error("everyHour write issued no rollup, so the check above proves nothing")
	}
}

// Retention drops old raw chunks daily and the next import inserts the rows
// again. It can also run between two writes of one import.
func TestReinsertedRawRowsLeaveTheHourlyRowsAlone(t *testing.T) {
	for name, everyHour := range map[string]bool{"first read": true, "later read": false} {
		t.Run(name, func(t *testing.T) {
			ctx, pool, s := newStore(t)
			id := newStation(t, ctx, s)
			dayOne := time.Date(2026, 9, 9, 8, 0, 0, 0, time.UTC)
			dayTwo := dayOne.Add(24 * time.Hour)
			withoutRaw := dayOne.Add(time.Hour)
			writeStation(t, ctx, s, p1(id, dayOne, 10, "ok"), p1(id, withoutRaw, 12, "ok"), p1(id, dayTwo, 14, "ok"))
			// xmin changes when a row is rewritten, even with the same values.
			hourly := func() string {
				t.Helper()
				var rows string
				if err := pool.QueryRow(ctx,
					`SELECT string_agg(concat_ws(' ', bucket, avg_value, min_value, max_value, sample_count, xmin), E'\n' ORDER BY bucket)
					   FROM reading_hourly WHERE sensor_id = $1`, id).Scan(&rows); err != nil {
					t.Fatal(err)
				}
				return rows
			}
			retention := func() {
				t.Helper()
				if _, err := pool.Exec(ctx, `SELECT drop_chunks('reading', older_than => $1::timestamptz)`, dayTwo.Add(48*time.Hour)); err != nil {
					t.Fatal(err)
				}
				if _, ok := rowAt(t, ctx, pool, rawSQL, id, dayOne); ok {
					t.Fatal("the raw row is still there after drop_chunks")
				}
			}
			before := hourly()

			for _, rs := range [][]store.StationReading{
				{p1(id, dayOne, 10, "ok"), p1(id, dayTwo, 14, "ok")},
				{p1(id, dayTwo, 14, "ok")},
			} {
				retention()
				n, err := s.WriteStationReadings(ctx, rs, everyHour)
				if err != nil {
					t.Fatal(err)
				}
				if n != int64(len(rs)) {
					t.Errorf("written = %d, want %d inserted again", n, len(rs))
				}
				if got := hourly(); got != before {
					t.Errorf("hourly rows changed:\n%s\nwant\n%s", got, before)
				}
			}
		})
	}
}

// newExpiredStation returns a station and a writer for hours past raw retention.
func newExpiredStation(t *testing.T) (context.Context, *pgxpool.Pool, int64, func(want int64, rs ...store.StationReading)) {
	t.Helper()
	ctx, pool, s := newStore(t)
	return ctx, pool, newStation(t, ctx, s), func(want int64, rs ...store.StationReading) {
		t.Helper()
		n, err := s.WriteStationHours(ctx, rs)
		if err != nil {
			t.Fatalf("WriteStationHours: %v", err)
		}
		if n != want {
			t.Errorf("WriteStationHours changed %d rows, want %d", n, want)
		}
	}
}

func TestWriteStationHoursChangesOnlyWhatDiffers(t *testing.T) {
	ctx, pool, id, write := newExpiredStation(t)
	at := time.Date(2026, 9, 9, 8, 0, 0, 0, time.UTC)
	next, notInFile := at.Add(time.Hour), at.Add(2*time.Hour)

	write(3, p1(id, at, 31.5, "ok"), p1(id, next, 20, "no_neighbours"), p1(id, notInFile, 12, "ok"))
	write(0, p1(id, at, 31.5, "ok"), p1(id, next, 20, "no_neighbours"))
	write(1, p1(id, at, 33, "ok"), p1(id, next, 20, "ok"))
	wantHourly(t, ctx, pool, id, at, 33)

	write(1, p1(id, at, 33, "source_invalid"), p1(id, next, 20, "ok"))
	write(0, p1(id, at, 33, "source_invalid"), p1(id, next, 20, "ok"))
	if v, ok := rowAt(t, ctx, pool, hourlySQL, id, at); ok {
		t.Errorf("hourly at %v = %v, want no row for an invalid hour", at, v)
	}
	wantHourly(t, ctx, pool, id, next, 20)
	wantHourly(t, ctx, pool, id, notInFile, 12)

	var raw int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM reading`).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if raw != 0 {
		t.Errorf("reading holds %d rows, want none", raw)
	}
}

// The raw path gives the same results: usable values of one hour are averaged,
// and the last of two rows for one time wins.
func TestWriteStationHoursMatchesTheRawPath(t *testing.T) {
	ctx, pool, id, write := newExpiredStation(t)
	at := time.Date(2026, 9, 9, 8, 0, 0, 0, time.UTC)

	write(1, p1(id, at, 99, "ok"), p1(id, at.Add(20*time.Minute), 20, "ok"),
		p1(id, at.Add(40*time.Minute), 500, "out_of_range"), p1(id, at, 10, "ok"))

	wantHourly(t, ctx, pool, id, at, 15)
}

// The single row of the first hour puts the batch limit in the middle of an hour.
func TestWriteStationHoursKeepsAnHourInOneBatch(t *testing.T) {
	ctx, pool, id, write := newExpiredStation(t)
	at := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	rs := []store.StationReading{p1(id, at, 15, "ok")}
	for h := 1; h <= 1200; h++ {
		hour := at.Add(time.Duration(h) * time.Hour)
		rs = append(rs, p1(id, hour, 10, "ok"), p1(id, hour.Add(30*time.Minute), 20, "ok"))
	}

	write(1201, rs...)

	var wrong int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM reading_hourly WHERE avg_value <> 15`).Scan(&wrong); err != nil {
		t.Fatal(err)
	}
	if wrong != 0 {
		t.Errorf("%d hours averaged from a part of their rows", wrong)
	}
}
