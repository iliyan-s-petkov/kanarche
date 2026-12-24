package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// rollupSQL takes the quality filter as $2 rather than inlining it: usableQuality
// in aggregate.go is the single definition of which flags may move a published
// number, and a second literal here could drift from it silently. Pairs faulty
// over the window ending with this bucket are left out ($3-$5, see faulty.go).
var rollupSQL = `WITH faulty AS (` + faultyPairsSQL("($1::timestamptz + interval '1 hour')", "$3", "$4", "$5") + `)
	 INSERT INTO reading_hourly
	     (bucket, sensor_id, metric, avg_value, min_value, max_value, sample_count)
	 SELECT $1, r.sensor_id, r.metric, avg(r.value), min(r.value), max(r.value), count(*)
	 FROM reading r
	 WHERE r.time >= $1 AND r.time < $1 + interval '1 hour'
	   AND r.quality = ANY($2::quality_flag[])
	   AND NOT EXISTS (SELECT 1 FROM faulty f WHERE f.sensor_id = r.sensor_id AND f.metric = r.metric)
	 GROUP BY r.sensor_id, r.metric
	 ON CONFLICT (sensor_id, metric, bucket) DO UPDATE
	   SET avg_value = EXCLUDED.avg_value,
	       min_value = EXCLUDED.min_value,
	       max_value = EXCLUDED.max_value,
	       sample_count = EXCLUDED.sample_count`

// rollupDropFaultySQL removes a row an earlier pass wrote before its pair
// went faulty; rollupSQL only upserts.
var rollupDropFaultySQL = `DELETE FROM reading_hourly h
	 USING (` + faultyPairsSQL("($1::timestamptz + interval '1 hour')", "$2", "$3", "$4") + `) f
	 WHERE h.bucket = $1 AND h.sensor_id = f.sensor_id AND h.metric = f.metric`

// watermarkSQL upserts the singleton rollup_watermark row. The WHERE guard on
// the UPDATE makes the advance monotonic: even if this were ever called with
// buckets out of order, the stored watermark can only move forward, never
// backward, so it can never claim to have rolled up more than it actually
// has. A consequence (task-16 review finding 3): the UPDATE can silently
// affect zero rows when the guard rejects it, so a caller must not assume an
// advance happened just because rollupAndAdvance returned no error — it must
// read the watermark back from the database to know what actually stuck.
const watermarkSQL = `INSERT INTO rollup_watermark (id, bucket, updated_at)
	 VALUES (true, $1, now())
	 ON CONFLICT (id) DO UPDATE
	   SET bucket = EXCLUDED.bucket, updated_at = EXCLUDED.updated_at
	   WHERE EXCLUDED.bucket > rollup_watermark.bucket`

// RollupHour recomputes the hourly aggregate for one bucket from raw readings.
//
// Only readings whose quality flag permits aggregation are included, so a
// flagged sensor is structurally incapable of moving a published average
// (spec §5.3). Recomputing rather than incrementing makes the operation
// idempotent and safe to re-run over any bucket.
//
// This does not touch the watermark — callers that need the watermark to
// advance in lockstep with the data (the ingest loop's backlog drain) should
// use RollupBacklog instead, which performs both under a single transaction.
func (s *Store) RollupHour(ctx context.Context, bucket time.Time) (int64, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck // no-op after a successful Commit

	n, err := s.rollupBucket(ctx, tx, TruncateHour(bucket))
	if err != nil {
		return 0, err
	}
	return n, tx.Commit(ctx)
}

// rollupBucket counts the bucket's readings by quality, then rolls it up with
// the faulty pairs those counts imply left out. Counts first, so the bucket's
// own flagged readings count toward its faulty set.
func (s *Store) rollupBucket(ctx context.Context, tx pgx.Tx, bucket time.Time) (int64, error) {
	if _, err := tx.Exec(ctx, qualityCountsSQL, bucket, usableQuality); err != nil {
		return 0, err
	}
	w, share, minReadings := s.faultyArgs()
	if _, err := tx.Exec(ctx, rollupDropFaultySQL, bucket, w, share, minReadings); err != nil {
		return 0, err
	}
	tag, err := tx.Exec(ctx, rollupSQL, bucket, usableQuality, w, share, minReadings)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// rollupAllSQL is rollupSQL over every hour present in raw readings at once,
// so it shares the quality filter rather than restating it. Set-based because
// the alternative is one round trip per hour, and the backfill this exists for
// spans thousands of them.
const rollupAllSQL = rollupSetSelectSQL + rollupSetUpsertSQL

const rollupSetSelectSQL = `INSERT INTO reading_hourly
	     (bucket, sensor_id, metric, avg_value, min_value, max_value, sample_count)
	 SELECT time_bucket('1 hour', time), sensor_id, metric,
	        avg(value), min(value), max(value), count(*)
	 FROM reading
	 WHERE quality = ANY($1::quality_flag[])`

const rollupSetUpsertSQL = `
	 GROUP BY 1, 2, 3
	 ON CONFLICT (sensor_id, metric, bucket) DO UPDATE
	   SET avg_value = EXCLUDED.avg_value,
	       min_value = EXCLUDED.min_value,
	       max_value = EXCLUDED.max_value,
	       sample_count = EXCLUDED.sample_count`

// rollupStationsSQL is rollupAllSQL for the given sensors and hours, leaving
// unchanged rows alone.
const rollupStationsSQL = rollupSetSelectSQL + `
	   AND sensor_id = ANY($2) AND time >= $3 AND time < $4
	   AND time_bucket('1 hour', time) = ANY($5)` + rollupSetUpsertSQL + `
	 WHERE (reading_hourly.avg_value, reading_hourly.min_value, reading_hourly.max_value, reading_hourly.sample_count)
	    IS DISTINCT FROM (EXCLUDED.avg_value, EXCLUDED.min_value, EXCLUDED.max_value, EXCLUDED.sample_count)`

// rollupDropUnusableSQL removes hours whose raw readings are all unusable. An
// hour with no raw readings at all is kept: raw retention is the shorter one.
// The delete repeats the sensor filter: without it Postgres reads the hourly
// rows of every sensor.
const rollupDropUnusableSQL = `DELETE FROM reading_hourly h
	 USING (SELECT time_bucket('1 hour', time) AS bucket, sensor_id, metric
	          FROM reading
	         WHERE sensor_id = ANY($2) AND time >= $3 AND time < $4
	           AND time_bucket('1 hour', time) = ANY($5)
	         GROUP BY 1, 2, 3
	        HAVING bool_and(quality <> ALL($1::quality_flag[]))) u
	 WHERE h.bucket = u.bucket AND h.sensor_id = u.sensor_id AND h.metric = u.metric
	   AND h.sensor_id = ANY($2) AND h.bucket >= $3 AND h.bucket < $4`

// importedReadingSQL shadows the reading table with the given rows, so the two
// statements above also serve hours that have no raw rows. The last of several
// rows for one time wins, as it does in reading.
const importedReadingSQL = `WITH reading AS (
	 SELECT DISTINCT ON (sensor_id, metric, time) time, sensor_id, metric, value, quality
	   FROM unnest($6::timestamptz[], $7::bigint[], $8::text[], $9::float8[], $10::quality_flag[])
	        WITH ORDINALITY AS t(time, sensor_id, metric, value, quality, n)
	  ORDER BY sensor_id, metric, time, n DESC)
	 `

// rollupStations recomputes the hours the readings fall in, from the reading
// table or, if imported, from the readings themselves. It returns the number of
// hourly rows changed. The faulty rule is not applied: EEA judges each of its
// own hours.
func rollupStations(ctx context.Context, tx pgx.Tx, rs []StationReading, imported bool) (int64, error) {
	if len(rs) == 0 {
		return 0, nil
	}
	seen := map[int64]bool{}
	hours := make([]time.Time, 0, len(rs))
	var ids []int64
	from, to := rs[0].Timestamp, rs[0].Timestamp
	for _, r := range rs {
		hours = append(hours, TruncateHour(r.Timestamp))
		if !seen[r.SensorID] {
			seen[r.SensorID] = true
			ids = append(ids, r.SensorID)
		}
		if r.Timestamp.Before(from) {
			from = r.Timestamp
		}
		if r.Timestamp.After(to) {
			to = r.Timestamp
		}
	}
	from, to = TruncateHour(from), TruncateHour(to).Add(time.Hour)

	var changed int64
	for _, sql := range []string{rollupDropUnusableSQL, rollupStationsSQL} {
		var tag pgconn.CommandTag
		var err error
		if imported {
			times, sensors, metrics, values, flags := readingColumns(rs)
			tag, err = tx.Exec(ctx, importedReadingSQL+sql, usableQuality, ids, from, to, hours,
				times, sensors, metrics, values, flags)
		} else {
			tag, err = tx.Exec(ctx, sql, usableQuality, ids, from, to, hours)
		}
		if err != nil {
			return 0, err
		}
		changed += tag.RowsAffected()
	}
	return changed, nil
}

func readingColumns(rs []StationReading) (times []time.Time, sensors []int64, metrics []string, values []float64, flags []string) {
	for _, r := range rs {
		times = append(times, r.Timestamp)
		sensors = append(sensors, r.SensorID)
		metrics = append(metrics, r.Metric)
		values = append(values, r.Value)
		flags = append(flags, r.Quality)
	}
	return times, sensors, metrics, values, flags
}

// RollupAll recomputes the hourly aggregate for every bucket that raw readings
// cover, regardless of the watermark.
//
// RollupBacklog only walks forward from the watermark, so raw readings written
// before the watermark was first set — a database seeded with history, or one
// whose watermark starts at deploy time — are never bucketed by it and are
// lost when raw retention drops them. This is the one-shot that covers them.
//
// It deliberately leaves the watermark alone: the watermark records how far
// the ingest loop has drained, and moving it is not this operation's business.
// Recomputing rather than incrementing makes it idempotent, so it is safe to
// re-run over a database that is already partly or wholly covered.
func (s *Store) RollupAll(ctx context.Context) (int64, error) {
	tag, err := s.pool.Exec(ctx, rollupAllSQL, usableQuality)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// Watermark returns the last bucket successfully rolled up and when that
// happened. found is false on a fresh database where the watermark has never
// been set — the caller must not interpret the zero time as "rolled up
// through the Unix epoch".
func (s *Store) Watermark(ctx context.Context) (bucket time.Time, updatedAt time.Time, found bool, err error) {
	err = s.pool.QueryRow(ctx, `SELECT bucket, updated_at FROM rollup_watermark WHERE id`).
		Scan(&bucket, &updatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, time.Time{}, false, err
	}
	return bucket, updatedAt, true, nil
}

// rollupAndAdvance recomputes one bucket's aggregate and advances the
// watermark to it inside a single transaction. Doing both together means it
// is structurally impossible for the watermark to report a bucket as rolled
// up when the aggregate write did not commit (or the reverse): either both
// happen or neither does.
func (s *Store) rollupAndAdvance(ctx context.Context, bucket time.Time) (int64, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck // no-op after a successful Commit

	n, err := s.rollupBucket(ctx, tx, bucket)
	if err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, watermarkSQL, bucket); err != nil {
		return 0, err
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return n, nil
}

// rollupBacklogHook, when non-nil, is invoked after each bucket in
// RollupBacklog's main drain loop commits successfully, before the next
// iteration begins. It exists solely so tests can deterministically inject a
// context cancellation (or other failure) partway through a multi-bucket
// drain, to prove the watermark reflects exactly what committed — no gap, no
// overshoot — even when a later bucket in the same call fails (task-16
// review finding 6). Production code never sets it; see
// SetRollupBacklogHookForTesting.
//
// Package-level and unsynchronised: acceptable because store tests that use
// it run non-parallel (no t.Parallel() in this package), so there is never
// more than one test installing or consulting it at a time.
var rollupBacklogHook func(processed int, bucket time.Time)

// SetRollupBacklogHookForTesting installs h as RollupBacklog's per-bucket
// hook and returns a function that restores the previous hook. Exported
// only so tests in other packages (internal/store's tests, or a future
// internal/ingest test) can use it; production code must never call it.
func SetRollupBacklogHookForTesting(h func(processed int, bucket time.Time)) (restore func()) {
	prev := rollupBacklogHook
	rollupBacklogHook = h
	return func() { rollupBacklogHook = prev }
}

// rollupBacklogFailure, when non-nil, is consulted after each bucket in
// RollupBacklog's main drain loop commits successfully; if it returns a
// non-nil error for the given processed count, the loop stops as though
// that bucket's own transaction had failed. It exists so a test can
// deterministically simulate a single bucket's transaction failing (pool
// exhaustion, a transient DB error) while leaving the context otherwise
// healthy — unlike cancelling the context (rollupBacklogHook's usual use),
// which would also break the best-effort watermark read-back this failure
// path performs, making it impossible to prove that read-back actually
// recovers a valid watermark (task-16 review round 2, finding 1 residual).
// Production code never sets it; see SetRollupBacklogFailureForTesting.
var rollupBacklogFailure func(processed int) error

// SetRollupBacklogFailureForTesting installs f as RollupBacklog's per-bucket
// failure injector and returns a function that restores the previous one.
// Production code must never call it.
func SetRollupBacklogFailureForTesting(f func(processed int) error) (restore func()) {
	prev := rollupBacklogFailure
	rollupBacklogFailure = f
	return func() { rollupBacklogFailure = prev }
}

// RollupBacklog rolls up every bucket from just after the watermark through
// the bucket containing now, oldest first, advancing the watermark after
// each bucket's aggregate rows are durably committed (see rollupAndAdvance).
// Work is capped at maxBuckets per call so a long backlog cannot stall a
// single call indefinitely or hold an unbounded number of buckets in
// flight; the caller is expected to call again on the next tick to drain
// whatever is left.
//
// The returned watermark is always read back from the database rather than
// tracked locally while looping (task-16 review finding 3): watermarkSQL's
// monotonic guard can make an individual advance a silent no-op, so a
// locally accumulated value could over-report progress and mask exactly the
// backlog the caller's alert exists to catch.
//
// Bootstrap: on a fresh database (no watermark row yet) this does not walk
// back to the beginning of time — it starts at, and rolls up, only the
// current hour. That keeps first-run cost bounded and still gets the
// current hour's data aggregated immediately, matching the pre-watermark
// behaviour.
//
// Steady state: even when the watermark is already caught up to the current
// hour, the current hour itself is always (re-)rolled up, because new
// readings can keep landing in it after the watermark advanced past it.
// Recomputing is idempotent so this is safe and cheap. In addition, the hour
// immediately before "current" is unconditionally reconciled on every call
// once the watermark has genuinely reached it (task-16 review finding 5):
// once the wall clock moves an hour forward, the loop above stops touching
// the hour that just ended, but readings for it can still arrive briefly
// afterwards (clock skew, delivery lag) — without this, the watermark would
// cement that hour as "done" while data kept trickling in. The reconcile
// step never moves the watermark backward and is skipped entirely while a
// real backlog is still outstanding, so it can never paper over undrained
// history.
func (s *Store) RollupBacklog(ctx context.Context, now time.Time, maxBuckets int) (processed int, watermark time.Time, err error) {
	current := TruncateHour(now)

	wm, _, found, err := s.Watermark(ctx)
	if err != nil {
		return 0, time.Time{}, err
	}

	start := current
	if found {
		start = wm.Add(time.Hour)
		if start.After(current) {
			// Already caught up beyond (or exactly at) the current hour.
			// Nothing historical to drain, but the current hour is always
			// re-rolled below to pick up any readings written since the
			// watermark last advanced.
			start = current
		}
	}

	for bucket := start; processed < maxBuckets && !bucket.After(current); bucket = bucket.Add(time.Hour) {
		if _, err := s.rollupAndAdvance(ctx, bucket); err != nil {
			return s.watermarkOrZero(ctx, processed, err)
		}
		processed++
		if rollupBacklogHook != nil {
			rollupBacklogHook(processed, bucket)
		}
		if rollupBacklogFailure != nil {
			if err := rollupBacklogFailure(processed); err != nil {
				return s.watermarkOrZero(ctx, processed, err)
			}
		}
	}

	watermark, _, wmFound, err := s.Watermark(ctx)
	if err != nil {
		return processed, time.Time{}, err
	}
	if !wmFound {
		// Nothing has ever been committed (only reachable if maxBuckets was
		// 0 on a fresh database — not a configuration the ingest loop ever
		// uses, but keep the return value well-defined rather than a
		// misleading zero time).
		return processed, time.Time{}, nil
	}

	previousHour := current.Add(-time.Hour)
	if !watermark.Before(previousHour) {
		if _, err := s.rollupAndAdvance(ctx, previousHour); err != nil {
			// watermark here is already the value freshly read above, not
			// discarded on this error — the caller's backlog alert needs
			// it just as much as on a mid-loop failure (task-16 review
			// round 2, finding 1 residual).
			return processed, watermark, err
		}
	}

	return processed, watermark, nil
}

// watermarkOrZero performs a best-effort read of the current watermark for
// use alongside a drain failure. A bucket's transaction failing partway
// through the loop must not also throw away whatever earlier buckets in the
// same call already committed: the caller's backlog alert depends on
// knowing the real, currently-outstanding gap precisely when something is
// going wrong, not only on a clean run (task-16 review round 2, finding 1
// residual). If even this read fails — the context itself is unusable, not
// just the one transaction — there is nothing left to report, so the zero
// time is returned as "no usable watermark".
func (s *Store) watermarkOrZero(ctx context.Context, processed int, err error) (int, time.Time, error) {
	if wm, _, found, wmErr := s.Watermark(ctx); wmErr == nil && found {
		return processed, wm, err
	}
	return processed, time.Time{}, err
}
