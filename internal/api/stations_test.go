package api_test

import (
	"net/http"
	"testing"

	"kanarche.eu/internal/snapshot"
)

func TestStationsServesThePreparedBody(t *testing.T) {
	d := deps(t, fixture(t))
	rec := serve(t, d, get("/api/v1/stations", "203.0.113.95"))
	if rec.Code != http.StatusOK || rec.Body.String() != `{"stations":[]}` {
		t.Fatalf("status = %d body = %q", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("ETag") == "" || rec.Header().Get("Cache-Control") == "" {
		t.Errorf("headers = %v, want ETag and Cache-Control", rec.Header())
	}
	req := get("/api/v1/stations", "203.0.113.95")
	req.Header.Set("If-None-Match", rec.Header().Get("ETag"))
	if rec := serve(t, d, req); rec.Code != http.StatusNotModified {
		t.Errorf("revalidation = %d, want 304", rec.Code)
	}
}

func TestStationsUnavailableWithoutABody(t *testing.T) {
	for name, snap := range map[string]*snapshot.Snapshot{"no snapshot": nil, "no body": {}} {
		rec := serve(t, deps(t, snap), get("/api/v1/stations", "203.0.113.96"))
		if rec.Code != http.StatusServiceUnavailable {
			t.Errorf("%s: status = %d, want 503", name, rec.Code)
		}
	}
}
