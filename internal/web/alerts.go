package web

import (
	"encoding/json"
	"net/http"
)

// alertTexts are the alert.dialog.* keys the bell and its dialog read.
var alertTexts = []string{
	"bell", "title", "title_station", "intro", "high", "low", "quiet", "from", "to", "quiet_hint",
	"on", "save", "test", "off", "note", "storage", "privacy",
	"ios", "blocked", "unsupported", "limit_error", "quiet_error", "save_error", "test_error",
	"test_sent", "push_blocked", "push_blocked_brave",
	"elsewhere", "favourite_ask", "favourite_replace", "favourite_add", "favourite_no",
}

// SetAlertKey turns the bell, the manifest link and the privacy section on.
func (rr *Renderer) SetAlertKey(key string) { rr.alertKey = key }

// AlertsAttr is what the alert dialog needs, as one JSON attribute; empty while alerts are off.
func (p PageData) AlertsAttr() (string, error) {
	if p.alertKey == "" {
		return "", nil
	}
	t := make(map[string]string, len(alertTexts))
	for _, k := range alertTexts {
		t[k] = p.T("alert.dialog." + k)
	}
	b, err := json.Marshal(map[string]any{"key": p.alertKey, "privacy": p.Path("/privacy") + "#alerts", "t": t})
	return string(b), err
}

// handleManifest serves the web manifest; an iPhone allows push only from the Home Screen.
func (rr *Renderer) handleManifest(lang, prefix string) http.HandlerFunc {
	name := rr.cat.T(lang, "seo.title_brand")
	icon := func(file, size string) map[string]string {
		return map[string]string{"src": rr.static.URL(file), "sizes": size, "type": "image/png"}
	}
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/manifest+json")
		w.Header().Set("Cache-Control", textCacheControl)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": "/", "name": name, "short_name": name, "lang": lang,
			"start_url": prefix + "/", "scope": "/", "display": "standalone",
			"icons": []map[string]string{icon("icon-192.png", "192x192"), icon("icon-512.png", "512x512")},
		})
	}
}

// handleServiceWorker serves the worker from the root, which is what gives it the whole site as scope.
func handleServiceWorker(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeFileFS(w, r, staticFS, "static/sw.js")
}
