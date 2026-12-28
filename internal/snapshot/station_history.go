package snapshot

import (
	"context"
	"log/slog"
	"time"

	"kanarche.eu/internal/store"
)

// stationHistoryWindow is how far back LastReading looks.
const stationHistoryWindow = 35 * 24 * time.Hour

// buildStationHistory sets Day24Mean and LastReading of the official stations, with two queries per build.
// A failed query is logged: the means stay unset, and LastReading keeps what prev knew.
func buildStationHistory(ctx context.Context, s *store.Store, prev, snap *Snapshot, now time.Time) {
	hours, err := s.OfficialHours(ctx, dayMeanMetrics, now.Add(-24*time.Hour), now)
	if err != nil {
		slog.Warn("snapshot: station 24h means unavailable", "error", err)
	}
	last, err := s.OfficialLastReadings(ctx, now.Add(-stationHistoryWindow), now)
	if err != nil {
		slog.Warn("snapshot: station last readings unavailable, keeping the previous ones", "error", err)
		last = map[string]time.Time{}
		if prev != nil {
			for code, r := range prev.StationReadings {
				last[code] = r.LastReading
			}
		}
	}

	for code, at := range last {
		r := snap.StationReadings[code]
		r.LastReading = at
		snap.StationReadings[code] = r
	}
	for code, r := range snap.StationReadings {
		for _, at := range r.Times {
			if at.After(r.LastReading) {
				r.LastReading = at
			}
		}
		for metric, points := range hours[code] {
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
