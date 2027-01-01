package snapshot

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"kanarche.eu/internal/config"
	"kanarche.eu/internal/store"
)

// A failed query must not make a station look like one that never reported.
func TestStationHistoryKeepsLastReadingOnQueryFailure(t *testing.T) {
	pool, err := pgxpool.New(context.Background(), "postgres://127.0.0.1:1/none")
	if err != nil {
		t.Fatal(err)
	}
	pool.Close()
	s := store.New(pool, config.Store{}, time.Second)

	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	stopped, fresh := now.AddDate(0, 0, -20), now.Add(-2*time.Hour)
	prev := &Snapshot{StationReadings: map[string]StationReading{
		"BG0052A": {LastReading: stopped, Last: map[string]store.OfficialLast{"SO2": {SensorID: 7}}}, "BG0050A": {LastReading: stopped},
	}}
	snap := &Snapshot{StationReadings: map[string]StationReading{
		"BG0052A": {}, "BG0050A": {Times: map[string]time.Time{"SO2": fresh}},
	}}
	buildStationHistory(context.Background(), s, prev, snap, now)
	if got := snap.StationReadings["BG0052A"].LastReading; !got.Equal(stopped) {
		t.Errorf("stopped station = %v, want the previous %v", got, stopped)
	}
	if got := snap.StationReadings["BG0052A"].Last["SO2"].SensorID; got != 7 {
		t.Errorf("stopped station device = %d, want the previous 7", got)
	}
	if got := snap.StationReadings["BG0050A"].LastReading; !got.Equal(fresh) {
		t.Errorf("fresh station = %v, want its own %v", got, fresh)
	}
	// The first build after a start has no previous snapshot.
	buildStationHistory(context.Background(), s, nil, snap, now)
}
