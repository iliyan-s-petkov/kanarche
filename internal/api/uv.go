package api

import (
	"log/slog"
	"math"
	"net/http"
	"time"

	"kanarche.eu/internal/snapshot"
	"kanarche.eu/internal/uv"
)

// handleUVMap serves today's peak UV index per province for the map layer.
// Publicly cacheable: a model value per area, with no sensor data in it.
func (d Deps) handleUVMap(w http.ResponseWriter, r *http.Request) {
	snap := d.Snapshots.Load()
	if snap == nil {
		writeUnavailable(w)
		return
	}
	now := time.Now()
	if d.Clock != nil {
		now = d.Clock()
	}
	var date string
	var areas []snapshot.UVArea
	for _, slug := range snap.ProvinceSlugs() {
		f, ok := d.UV.Forecast(slug, now)
		if !ok {
			continue
		}
		date = f.Today.Hours[0].At.Format(time.DateOnly)
		areas = append(areas, snapshot.UVArea{Slug: slug, Value: int(math.Round(f.Today.Peak)), Level: uv.Level(f.Today.Peak)})
	}
	if len(areas) == 0 {
		writeUnavailable(w)
		return
	}
	// shortcut: encoded per request (at most 28 rows), precompute on UV fetch if it shows in a profile.
	body, err := snapshot.UVMapBody(date, areas)
	if err != nil {
		slog.Error("api: encode uv map", "error", err)
		writeUnavailable(w)
		return
	}
	serveBody(w, r, body, cachePublic, int(d.Config.Cache.DataMaxAge.Seconds()))
}
