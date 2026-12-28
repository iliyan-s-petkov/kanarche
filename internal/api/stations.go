package api

import "net/http"

// handleStations serves the official stations with their fresh values. One public body from the snapshot.
func (d Deps) handleStations(w http.ResponseWriter, r *http.Request) {
	snap := d.Snapshots.Load()
	if snap == nil || len(snap.OfficialStationsBody.JSON) == 0 {
		writeUnavailable(w)
		return
	}
	serveBody(w, r, snap.OfficialStationsBody, cachePublic, int(d.Config.Cache.DataMaxAge.Seconds()))
}
