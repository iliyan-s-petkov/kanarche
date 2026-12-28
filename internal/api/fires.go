package api

import (
	"log/slog"
	"net/http"
	"time"

	"kanarche.eu/internal/snapshot"
)

// handleFires serves the heat detections of the last 24 hours. Unknown state is
// 503. An empty list means there are none.
func (d Deps) handleFires(w http.ResponseWriter, r *http.Request) {
	now := time.Now()
	if d.Clock != nil {
		now = d.Clock()
	}
	found, satellites, ok := d.Fires.Current(now)
	if !ok {
		writeUnavailable(w)
		return
	}
	// shortcut: encoded per request (a few hundred rows in summer), precompute on fetch if it shows in a profile.
	body, err := snapshot.FiresBody(satellites, found)
	if err != nil {
		slog.Error("api: encode fires", "error", err)
		writeUnavailable(w)
		return
	}
	serveBody(w, r, body, cachePublic, int(d.Config.Fires.MaxAge.Seconds()))
}
