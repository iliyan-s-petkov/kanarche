package db_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"kanarche.eu/internal/db/migrations"
	"kanarche.eu/internal/testsupport"
)

// Production ran 00003 when it still said 30 days. A fresh database starts at
// 32, so the old value is set here before 00022 runs.
func TestMigration00022RaisesRawRetentionTo32Days(t *testing.T) {
	ctx := context.Background()
	pool := testsupport.NewPostgres(t)
	goose.SetBaseFS(migrations.FS)
	if err := goose.SetDialect("postgres"); err != nil {
		t.Fatal(err)
	}
	sqlDB := stdlib.OpenDBFromPool(pool)
	defer sqlDB.Close()

	if err := goose.UpToContext(ctx, sqlDB, ".", 21); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `SELECT remove_retention_policy('reading')`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `SELECT add_retention_policy('reading', drop_after => interval '30 days')`); err != nil {
		t.Fatal(err)
	}

	if err := goose.UpToContext(ctx, sqlDB, ".", 22); err != nil {
		t.Fatalf("Up: %v", err)
	}
	for table, want := range map[string]string{"reading": "32 days", "reading_hourly": "2 years"} {
		var got string
		if err := pool.QueryRow(ctx,
			`SELECT config ->> 'drop_after' FROM timescaledb_information.jobs
			 WHERE proc_name = 'policy_retention' AND hypertable_name = $1`, table).Scan(&got); err != nil {
			t.Fatalf("%s: %v", table, err)
		}
		if got != want {
			t.Errorf("%s drop_after = %q, want %q", table, got, want)
		}
	}
}
