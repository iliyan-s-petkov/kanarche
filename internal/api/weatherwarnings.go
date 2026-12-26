package api

import (
	"log/slog"
	"net/http"
	"time"

	"kanarche.eu/internal/snapshot"
)

// handleWeatherWarnings serves the NIMH warnings in force or announced.
// Unknown state is 503. An empty list means there are none.
func (d Deps) handleWeatherWarnings(w http.ResponseWriter, r *http.Request) {
	now := time.Now()
	if d.Clock != nil {
		now = d.Clock()
	}
	warnings, ok := d.Warnings.Current(now)
	if !ok {
		writeUnavailable(w)
		return
	}
	// shortcut: encoded per request (a handful of rows), precompute on fetch if it shows in a profile.
	body, err := snapshot.WeatherWarningsBody(warnings)
	if err != nil {
		slog.Error("api: encode weather warnings", "error", err)
		writeUnavailable(w)
		return
	}
	serveBody(w, r, body, cachePublic, int(d.Config.MeteoAlarm.MaxAge.Seconds()))
}
