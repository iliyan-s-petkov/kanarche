package server

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kanarche.eu/internal/config"
	"kanarche.eu/internal/fires"
	"kanarche.eu/internal/i18n"
	"kanarche.eu/internal/meteoalarm"
	"kanarche.eu/internal/snapshot"
	"kanarche.eu/internal/uv"
)

// Options.UV has to reach the renderer and the API, or both stay silently empty.
func TestUVOptionReachesThePages(t *testing.T) {
	cat, err := i18n.Load()
	if err != nil {
		t.Fatalf("i18n.Load: %v", err)
	}
	t.Setenv(config.DatabaseURLEnv, "postgres://user:pass@localhost:5432/airbg")
	cfg, err := config.LoadFile(filepath.Join("..", "..", "airbg.yaml"))
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}
	zone, err := time.LoadLocation("Europe/Sofia")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().In(zone)
	midnight := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, zone)
	var hours []uv.Hour
	for h := midnight; h.Before(midnight.AddDate(0, 0, 1)); h = h.Add(time.Hour) {
		hours = append(hours, uv.Hour{At: h, Value: 2})
	}
	cache := uv.NewCache(time.Hour)
	cache.Store(map[string][]uv.Hour{"sofia": hours, "varna-oblast": hours}, now)
	holder := snapshot.NewHolder(cfg.Series, config.Wind{})
	holder.Store(&snapshot.Snapshot{GeneratedAt: now, KnownSlugs: map[string]snapshot.AreaMeta{
		"sofia":        {Slug: "sofia", Kind: "city", NameBG: "София", NameEN: "Sofia"},
		"varna-oblast": {Slug: "varna-oblast", Kind: "oblast", NameBG: "Варна", NameEN: "Varna"},
	}})
	srv, err := New(Options{Config: cfg, Catalogue: cat, Snapshots: holder, UV: cache})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/uv", nil)
	req.Host = "localhost"
	srv.public.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `href="/area/sofia">София</a></td>`) {
		t.Errorf("GET /uv = %d without the Sofia row", rec.Code)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/uv", nil)
	req.Host = "localhost"
	srv.public.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"slug":"varna-oblast"`) {
		t.Errorf("GET /api/v1/uv = %d without the Varna province", rec.Code)
	}
}

// Options.Warnings has to reach the API, or it answers 503 for ever.
func TestWarningsOptionReachesTheAPI(t *testing.T) {
	cat, err := i18n.Load()
	if err != nil {
		t.Fatalf("i18n.Load: %v", err)
	}
	t.Setenv(config.DatabaseURLEnv, "postgres://user:pass@localhost:5432/airbg")
	cfg, err := config.LoadFile(filepath.Join("..", "..", "airbg.yaml"))
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}
	cache := meteoalarm.NewCache(time.Hour)
	cache.Store(nil, time.Now())
	srv, err := New(Options{Config: cfg, Catalogue: cat, Snapshots: snapshot.NewHolder(cfg.Series, config.Wind{}), Warnings: cache})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/weather-warnings", nil)
	req.Host = "localhost"
	srv.public.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "public, max-age=60" {
		t.Errorf("GET /api/v1/weather-warnings = %d, Cache-Control %q", rec.Code, rec.Header().Get("Cache-Control"))
	}
}

// Options.Fires has to reach the API, or it answers 503 for ever.
func TestFiresOptionReachesTheAPI(t *testing.T) {
	cat, err := i18n.Load()
	if err != nil {
		t.Fatalf("i18n.Load: %v", err)
	}
	t.Setenv(config.DatabaseURLEnv, "postgres://user:pass@localhost:5432/airbg")
	cfg, err := config.LoadFile(filepath.Join("..", "..", "airbg.yaml"))
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}
	cache := fires.NewCache(time.Hour)
	cache.Store("NOAA-20", nil, time.Now())
	srv, err := New(Options{Config: cfg, Catalogue: cat, Snapshots: snapshot.NewHolder(cfg.Series, config.Wind{}), Fires: cache})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/fires", nil)
	req.Host = "localhost"
	srv.public.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "public, max-age=300" {
		t.Errorf("GET /api/v1/fires = %d, Cache-Control %q", rec.Code, rec.Header().Get("Cache-Control"))
	}
}
