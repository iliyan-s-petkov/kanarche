package snapshot

import (
	"context"
	"log/slog"

	"kanarche.eu/internal/store"
)

type airForecastFetch func(ctx context.Context) ([]store.AirForecast, error)

// buildAirForecast sets AreaMeta.AirForecast from the newest run. When the read fails the
// areas keep what prev had: readers check the age of the run, so an old one drops out by itself.
func buildAirForecast(ctx context.Context, fetch airForecastFetch, prev, snap *Snapshot) {
	rows, err := fetch(ctx)
	bySlug := map[string][]store.AirForecast{}
	if err != nil {
		slog.Warn("snapshot: air forecast unavailable", "error", err)
		if prev != nil {
			for slug, meta := range prev.KnownSlugs {
				bySlug[slug] = meta.AirForecast
			}
		}
	}
	for _, r := range rows {
		bySlug[r.Slug] = append(bySlug[r.Slug], r)
	}
	for slug, days := range bySlug {
		if meta, ok := snap.KnownSlugs[slug]; ok {
			meta.AirForecast = days
			snap.KnownSlugs[slug] = meta
		}
	}
}
