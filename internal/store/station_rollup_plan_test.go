package store_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"kanarche.eu/internal/store"
)

type scanNode struct {
	NodeType     string     `json:"Node Type"`
	RelationName string     `json:"Relation Name"`
	IndexCond    string     `json:"Index Cond"`
	Filter       string     `json:"Filter"`
	Plans        []scanNode `json:"Plans"`
}

func (n scanNode) walk(visit func(scanNode)) {
	visit(n)
	for _, c := range n.Plans {
		c.walk(visit)
	}
}

// Without its own sensor and time filters the delete reads the hourly rows of
// every sensor, which ran into the statement timeout on production.
func TestDropUnusableReadsOnlyTheGivenSensorsHourlyRows(t *testing.T) {
	ctx, pool, s := newStore(t)
	id := newStation(t, ctx, s)
	at := time.Date(2026, 9, 9, 8, 0, 0, 0, time.UTC)
	writeStation(t, ctx, s, p1(id, at, 31.5, "ok"))
	ok, ids, hours := []string{"ok"}, []int64{id, id + 1}, []time.Time{at}
	for name, row := range map[string]func() pgx.Row{
		"raw": func() pgx.Row {
			return pool.QueryRow(ctx, `EXPLAIN (FORMAT JSON) `+store.RollupDropUnusableSQL,
				ok, ids, at, at.Add(time.Hour), hours)
		},
		"imported": func() pgx.Row {
			return pool.QueryRow(ctx, `EXPLAIN (FORMAT JSON) `+store.ImportedReadingSQL+store.RollupDropUnusableSQL,
				ok, ids, at, at.Add(time.Hour), hours, hours, []int64{id}, []string{"P1"}, []float64{31.5}, ok)
		},
	} {
		t.Run(name, func(t *testing.T) { checkHourlyScans(t, ctx, pool, row()) })
	}
}

func checkHourlyScans(t *testing.T, ctx context.Context, pool *pgxpool.Pool, row pgx.Row) {
	t.Helper()
	var raw []byte
	if err := row.Scan(&raw); err != nil {
		t.Fatalf("explain: %v", err)
	}
	var plans []struct {
		Plan scanNode `json:"Plan"`
	}
	if err := json.Unmarshal(raw, &plans); err != nil || len(plans) != 1 {
		t.Fatalf("decode plan: %v (%d plans)", err, len(plans))
	}

	hourly := map[string]bool{}
	rows, err := pool.Query(ctx, `SELECT chunk_name FROM timescaledb_information.chunks WHERE hypertable_name = 'reading_hourly'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		hourly[name] = true
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}

	scans := 0
	plans[0].Plan.walk(func(n scanNode) {
		if !hourly[n.RelationName] || !strings.HasSuffix(n.NodeType, "Scan") {
			return
		}
		scans++
		for _, want := range []string{"sensor_id = ANY", "bucket >=", "bucket <"} {
			if !strings.Contains(n.IndexCond+n.Filter, want) {
				t.Errorf("%s on %s has no %q filter: index cond %q, filter %q", n.NodeType, n.RelationName, want, n.IndexCond, n.Filter)
			}
		}
	})
	if scans == 0 {
		t.Fatalf("plan scans no reading_hourly chunk: %s", raw)
	}
}
