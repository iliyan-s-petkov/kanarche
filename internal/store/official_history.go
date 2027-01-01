package store

import (
	"context"
	"fmt"
	"time"
)

// OfficialHours returns the hourly values in (since, now] per station code and metric, oldest first.
// Devices that share a station and a pollutant are averaged per hour. Devices faulty now are left out.
func (s *Store) OfficialHours(ctx context.Context, metrics []string, since, now time.Time) (map[string]map[string][]Point, error) {
	rows, err := s.pool.Query(ctx, `
SELECT s.station_code, r.metric, r.bucket, avg(r.avg_value)
  FROM sensor s
  JOIN reading_hourly r USING (sensor_id)
 WHERE s.source = 'eea' AND s.station_code <> ''
   AND r.metric = ANY($1) AND r.bucket > $2 AND r.bucket <= $3
   AND `+notFaulty+`
 GROUP BY s.station_code, r.metric, r.bucket
 ORDER BY r.bucket`, metrics, since, now)
	if err != nil {
		return nil, fmt.Errorf("store: official hours: %w", err)
	}
	defer rows.Close()
	out := map[string]map[string][]Point{}
	for rows.Next() {
		var code, metric string
		var p Point
		if err := rows.Scan(&code, &metric, &p.Time, &p.Value); err != nil {
			return nil, fmt.Errorf("store: scan official hour: %w", err)
		}
		if out[code] == nil {
			out[code] = map[string][]Point{}
		}
		out[code][metric] = append(out[code][metric], p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: official hours: %w", err)
	}
	return out, nil
}

// OfficialLast is the newest usable hour of one pollutant of a station and the device that measured it.
type OfficialLast struct {
	SensorID int64
	Time     time.Time
}

// OfficialLastReadings returns the newest usable hour in (since, now] per station code and pollutant.
// It ignores current faults and the active flag: both say nothing about earlier readings.
// Keep since recent: over all of reading_hourly this takes about 20 times as long as over 35 days.
func (s *Store) OfficialLastReadings(ctx context.Context, since, now time.Time) (map[string]map[string]OfficialLast, error) {
	rows, err := s.pool.Query(ctx, `
SELECT s.station_code, r.metric, r.sensor_id, max(r.bucket) AS last
  FROM sensor s
  JOIN reading_hourly r USING (sensor_id)
 WHERE s.source = 'eea' AND s.station_code <> ''
   AND r.bucket > $1 AND r.bucket <= $2
 GROUP BY s.station_code, r.metric, r.sensor_id
 ORDER BY last DESC, r.sensor_id`, since, now)
	if err != nil {
		return nil, fmt.Errorf("store: official last readings: %w", err)
	}
	defer rows.Close()
	out := map[string]map[string]OfficialLast{}
	for rows.Next() {
		var code, metric string
		var l OfficialLast
		if err := rows.Scan(&code, &metric, &l.SensorID, &l.Time); err != nil {
			return nil, fmt.Errorf("store: scan official last reading: %w", err)
		}
		if out[code] == nil {
			out[code] = map[string]OfficialLast{}
		}
		// Newest first: the first device of a pollutant is the one to keep.
		if _, ok := out[code][metric]; !ok {
			out[code][metric] = l
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: official last readings: %w", err)
	}
	return out, nil
}
