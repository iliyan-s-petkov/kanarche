package db_test

import (
	"strings"
	"testing"

	"kanarche.eu/internal/db/migrations"
)

// The 00025 Down and Up sections run against a migrated database, in that order.
func TestMigration00025DownAndUp(t *testing.T) {
	raw, err := migrations.FS.ReadFile("00025_air_forecast.sql")
	if err != nil {
		t.Fatalf("read migration: %v", err)
	}
	up, down, ok := strings.Cut(string(raw), "-- +goose Down")
	if !ok {
		t.Fatal("00025 has no Down section")
	}
	ctx, pool := migrated(t)
	for _, sql := range []string{down, up} {
		if _, err := pool.Exec(ctx, sql); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	insert := `INSERT INTO air_forecast (area_slug, target_date, fetched_at, pm10_mean, hours)
	           VALUES ('town', '2026-10-04', '2026-10-04T09:15Z', 10, $1)`
	if _, err := pool.Exec(ctx, insert, 26); err == nil {
		t.Error("a day of 26 hours was accepted")
	}
	if _, err := pool.Exec(ctx, insert, 25); err != nil {
		t.Fatalf("insert: %v", err)
	}
	if _, err := pool.Exec(ctx, insert, 24); err == nil {
		t.Error("the same area, day and run was accepted twice")
	}
}
