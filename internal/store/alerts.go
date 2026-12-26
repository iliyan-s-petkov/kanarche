package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

var (
	ErrUnknownSensor = errors.New("store: unknown sensor")
	ErrAlertsFull    = errors.New("store: alert table is full")
)

// alertCap bounds the table, which anyone can write to.
var alertCap = 20000

type AlertLimit struct {
	High *int `json:"high,omitempty"`
	Low  *int `json:"low,omitempty"`
}

// AlertSub is one browser's record. Endpoint is a secret and must not be logged.
type AlertSub struct {
	Endpoint     string
	P256dh, Auth []byte
	SensorID     int64
	// Station is the official station's name, empty for a community sensor. Read only.
	Station string
	Lang    string
	Limits  map[string]AlertLimit
	// Minutes after midnight, Europe/Sofia; both nil without quiet hours.
	QuietFrom, QuietTo *int
	State              []byte
	UpdatedAt          time.Time
}

// SaveAlert upserts by endpoint and resets the state. replaces, when set, is deleted in the same transaction.
func (s *Store) SaveAlert(ctx context.Context, a AlertSub, replaces string) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if replaces != "" {
			if _, err := tx.Exec(ctx, `DELETE FROM alert_subscription WHERE endpoint = $1`, replaces); err != nil {
				return fmt.Errorf("store: replace alert: %w", err)
			}
		}
		// shortcut: concurrent inserts can pass the cap by a few rows; take a lock if it must be exact.
		tag, err := tx.Exec(ctx,
			`INSERT INTO alert_subscription (endpoint, p256dh, auth, sensor_id, lang, limits, quiet_from, quiet_to, updated_at)
			 SELECT $1, $2::bytea, $3::bytea, $4::bigint, $5::text, $6::jsonb, $7::smallint, $8::smallint, clock_timestamp()
			  WHERE EXISTS (SELECT 1 FROM alert_subscription WHERE endpoint = $1)
			     OR (SELECT count(*) FROM alert_subscription) < $9
			 ON CONFLICT (endpoint) DO UPDATE
			   SET p256dh = EXCLUDED.p256dh, auth = EXCLUDED.auth, sensor_id = EXCLUDED.sensor_id,
			       lang = EXCLUDED.lang, limits = EXCLUDED.limits, quiet_from = EXCLUDED.quiet_from,
			       quiet_to = EXCLUDED.quiet_to, state = '{}', updated_at = EXCLUDED.updated_at`,
			a.Endpoint, a.P256dh, a.Auth, a.SensorID, a.Lang, a.Limits, a.QuietFrom, a.QuietTo, alertCap)
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "23503" {
			return ErrUnknownSensor
		}
		if err != nil {
			return fmt.Errorf("store: save alert: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return ErrAlertsFull
		}
		return nil
	})
}

func (s *Store) DeleteAlert(ctx context.Context, endpoint string) error {
	if _, err := s.pool.Exec(ctx, `DELETE FROM alert_subscription WHERE endpoint = $1`, endpoint); err != nil {
		return fmt.Errorf("store: delete alert: %w", err)
	}
	return nil
}

const alertSelect = `SELECT endpoint, p256dh, auth, sensor_id, lang, limits, quiet_from, quiet_to, state, updated_at,
       COALESCE((SELECT station_name FROM sensor s WHERE s.sensor_id = alert_subscription.sensor_id), '')
  FROM alert_subscription`

func scanAlert(row pgx.CollectableRow) (AlertSub, error) {
	var a AlertSub
	err := row.Scan(&a.Endpoint, &a.P256dh, &a.Auth, &a.SensorID, &a.Lang, &a.Limits, &a.QuietFrom, &a.QuietTo, &a.State, &a.UpdatedAt, &a.Station)
	return a, err
}

// GetAlert returns false when there is no such row.
func (s *Store) GetAlert(ctx context.Context, endpoint string) (AlertSub, bool, error) {
	rows, err := s.pool.Query(ctx, alertSelect+` WHERE endpoint = $1`, endpoint)
	if err != nil {
		return AlertSub{}, false, fmt.Errorf("store: get alert: %w", err)
	}
	a, err := pgx.CollectExactlyOneRow(rows, scanAlert)
	if errors.Is(err, pgx.ErrNoRows) {
		return AlertSub{}, false, nil
	}
	if err != nil {
		return AlertSub{}, false, fmt.Errorf("store: get alert: %w", err)
	}
	return a, true, nil
}

func (s *Store) ListAlerts(ctx context.Context) ([]AlertSub, error) {
	rows, err := s.pool.Query(ctx, alertSelect)
	if err != nil {
		return nil, fmt.Errorf("store: list alerts: %w", err)
	}
	out, err := pgx.CollectRows(rows, scanAlert)
	if err != nil {
		return nil, fmt.Errorf("store: list alerts: %w", err)
	}
	return out, nil
}

// SaveAlertState writes only if the row is unchanged since it was read; it never creates one.
func (s *Store) SaveAlertState(ctx context.Context, endpoint string, updatedAt time.Time, state []byte) error {
	if _, err := s.pool.Exec(ctx,
		`UPDATE alert_subscription SET state = $3 WHERE endpoint = $1 AND updated_at = $2`,
		endpoint, updatedAt, state); err != nil {
		return fmt.Errorf("store: save alert state: %w", err)
	}
	return nil
}

type AlertReading struct {
	Value  float64
	At     time.Time
	Source string
}

// AlertReadings returns the newest PM reading per sensor and metric. A metric that is stale,
// faulty, or whose newest row is not usable is left out.
func (s *Store) AlertReadings(ctx context.Context, sensorIDs []int64) (map[int64]map[string]AlertReading, error) {
	official, community := s.cutoffs()
	q := fmt.Sprintf(`
SELECT l.sensor_id, l.metric, l.value, l.time, s.source
  FROM (SELECT DISTINCT ON (r.sensor_id, r.metric) r.sensor_id, r.metric, r.value, r.time, r.quality
          FROM reading r
         WHERE r.sensor_id = ANY($3) AND r.metric IN ('P1', 'P2') AND `+freshnessPredicate+`
         ORDER BY r.sensor_id, r.metric, r.time DESC) l
  JOIN sensor s ON s.sensor_id = l.sensor_id
 WHERE l.quality = ANY($4::quality_flag[])
   AND NOT EXISTS (SELECT 1 FROM sensor_faulty f WHERE f.sensor_id = l.sensor_id AND f.metric = l.metric)`,
		OfficialSensorIDFloor, 2)

	rows, err := s.pool.Query(ctx, q, official, community, sensorIDs, usableQuality)
	if err != nil {
		return nil, fmt.Errorf("store: alert readings: %w", err)
	}
	out := map[int64]map[string]AlertReading{}
	var (
		id     int64
		metric string
		r      AlertReading
	)
	if _, err := pgx.ForEachRow(rows, []any{&id, &metric, &r.Value, &r.At, &r.Source}, func() error {
		if out[id] == nil {
			out[id] = map[string]AlertReading{}
		}
		out[id][metric] = r
		return nil
	}); err != nil {
		return nil, fmt.Errorf("store: alert readings: %w", err)
	}
	return out, nil
}
