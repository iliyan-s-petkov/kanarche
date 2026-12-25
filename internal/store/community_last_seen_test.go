package store_test

import (
	"testing"
	"time"
)

func TestCommunityLastSeen(t *testing.T) {
	ctx, pool, s := newStore(t)

	got, err := s.CommunityLastSeen(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !got.IsZero() {
		t.Fatalf("empty registry = %v, want the zero time", got)
	}

	now := time.Now().UTC().Truncate(time.Second)
	want := now.Add(-7 * time.Hour)
	seedSensorReading(t, ctx, pool, 1, 23.32, 42.69, "P2", 10, "ok", want.Add(-time.Hour))
	seedSensorReading(t, ctx, pool, 2, 23.33, 42.69, "P2", 10, "ok", want)
	// A sensor with a clock ahead of ours, and a fresh official station: neither dates the outage.
	seedSensorReading(t, ctx, pool, 3, 23.34, 42.69, "P2", 10, "ok", now)
	seedOfficialSensorReading(t, ctx, pool, 9_000_000_001, 23.35, 42.69, "P2", 10, now)
	for id, at := range map[int64]time.Time{1: want.Add(-time.Hour), 2: want, 3: now.Add(48 * time.Hour)} {
		if _, err := pool.Exec(ctx, `UPDATE sensor SET last_seen = $2 WHERE sensor_id = $1`, id, at); err != nil {
			t.Fatal(err)
		}
	}

	if got, err = s.CommunityLastSeen(ctx); err != nil {
		t.Fatal(err)
	}
	if !got.Equal(want) {
		t.Errorf("CommunityLastSeen = %v, want %v", got, want)
	}
}
