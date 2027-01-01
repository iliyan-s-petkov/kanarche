package snapshot

import (
	"context"
	"log/slog"
	"time"

	"kanarche.eu/internal/store"
)

// stationHistoryWindow is how far back LastReading looks.
const stationHistoryWindow = 35 * 24 * time.Hour

// stationHoursWindow covers a full day before a measurement that is up to 13 hours old.
const stationHoursWindow = 37 * time.Hour

// buildStationHistory sets the hourly values, means, devices and last reading of the official stations, with two queries per build.
// A failed query is logged: hours and means stay unset, and the last reading and devices keep what prev knew.
func buildStationHistory(ctx context.Context, s *store.Store, prev, snap *Snapshot, now time.Time) {
	hours, err := s.OfficialHours(ctx, stationMetrics, now.Add(-stationHoursWindow), now)
	if err != nil {
		slog.Warn("snapshot: station hours unavailable", "error", err)
	}
	last, err := s.OfficialLastReadings(ctx, now.Add(-stationHistoryWindow), now)
	if err != nil {
		slog.Warn("snapshot: station last readings unavailable, keeping the previous ones", "error", err)
		if prev != nil {
			for code, old := range prev.StationReadings {
				r := snap.StationReadings[code]
				r.LastReading, r.Last = old.LastReading, old.Last
				snap.StationReadings[code] = r
			}
		}
	}

	for code, byMetric := range last {
		r := snap.StationReadings[code]
		r.Last = byMetric
		for _, l := range byMetric {
			if l.Time.After(r.LastReading) {
				r.LastReading = l.Time
			}
		}
		snap.StationReadings[code] = r
	}
	for code, r := range snap.StationReadings {
		for _, at := range r.Times {
			if at.After(r.LastReading) {
				r.LastReading = at
			}
		}
		r.Hours = hours[code]
		for _, metric := range dayMeanMetrics {
			points := r.Hours[metric]
			if mean, ok := meanLast24Hours(points, now); ok {
				if r.Day24Mean == nil {
					r.Day24Mean = map[string]float64{}
				}
				r.Day24Mean[metric] = mean
			}
		}
		snap.StationReadings[code] = r
	}
}
