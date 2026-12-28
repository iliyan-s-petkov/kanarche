package config

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func good(t *testing.T) Config {
	t.Helper()
	t.Setenv(DatabaseURLEnv, "postgres://user:pass@localhost:5432/airbg")
	cfg, err := LoadFile(filepath.Join("..", "..", "airbg.yaml"))
	if err != nil {
		t.Fatalf("LoadFile(airbg.yaml) error = %v, want nil", err)
	}
	return cfg
}

// The committed file plus a database URL must be valid. If this fails the
// shipped configuration cannot start.
func TestCommittedConfigValidates(t *testing.T) {
	_ = good(t)
}

func TestValidateRejects(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*Config)
		want   string
	}{
		{"metrics addr equal to public addr", func(c *Config) { c.Listen.MetricsAddr = c.Listen.Addr }, "must be separate"},
		// A wildcard public listener already holds the metrics port, and
		// localhost is 127.0.0.1 by another name: both bind one socket while
		// comparing unequal as strings.
		{"public wildcard covers the metrics port", func(c *Config) {
			c.Listen.Addr = "0.0.0.0:9090"
			c.Listen.MetricsAddr = "127.0.0.1:9090"
		}, "must be separate"},
		{"tiles addr names the public port as localhost", func(c *Config) {
			c.Listen.Addr = "127.0.0.1:8081"
			c.Tiles.Addr = "localhost:8081"
			c.Tiles.Dir = "/tmp"
			c.Tiles.PublicURL = "http://localhost:8081"
			c.Tiles.Archive = "bulgaria-20260815.pmtiles"
		}, "must be separate"},
		// The metrics listener must never be reachable off-host: it is not
		// behind the public chain's rate limiter or CSP, so anything that can
		// bind it to a non-loopback address can read every counter directly.
		{"metrics addr all interfaces IPv4", func(c *Config) { c.Listen.MetricsAddr = "0.0.0.0:9090" }, "must be loopback"},
		{"metrics addr all interfaces IPv6", func(c *Config) { c.Listen.MetricsAddr = "[::]:9090" }, "must be loopback"},
		{"metrics addr private network", func(c *Config) { c.Listen.MetricsAddr = "10.0.0.5:9090" }, "must be loopback"},
		{"zero temperature frozen tolerance", func(c *Config) { c.Quality.TemperatureFrozenTolerance = 0 }, "quality.temperature_frozen_tolerance"},
		{"zero history seed window", func(c *Config) { c.Quality.HistorySeedWindow = 0 }, "quality.history_seed_window"},
		{"zero faulty window", func(c *Config) { c.Store.Faulty.Window = 0 }, "quality.faulty_window"},
		{"zero faulty share", func(c *Config) { c.Store.Faulty.Share = 0 }, "quality.faulty_share"},
		{"faulty share above one", func(c *Config) { c.Store.Faulty.Share = 1.01 }, "quality.faulty_share"},
		{"zero lone cap", func(c *Config) { c.Quality.LoneCaps = map[string]float64{"P2": 0} }, "quality.lone_caps.P2"},
		{"negative lone cap", func(c *Config) { c.Quality.LoneCaps = map[string]float64{"P2": -5} }, "quality.lone_caps.P2"},
		{"lone cap on an unknown metric", func(c *Config) { c.Quality.LoneCaps = map[string]float64{"PM25": 500} }, "quality.lone_caps has unknown metric"},
		{"zero faulty min readings", func(c *Config) { c.Store.Faulty.MinReadings = 0 }, "quality.faulty_min_readings"},
		{"geocoder url with ftp scheme", func(c *Config) { c.Geocoder.URL = "ftp://nominatim.example" }, "geocoder.url"},
		{"geocoder url relative", func(c *Config) { c.Geocoder.URL = "nominatim.example" }, "geocoder.url"},
		{"geocoder url with query", func(c *Config) { c.Geocoder.URL = "https://nominatim.example/?q=x" }, "geocoder.url"},
		{"geocoder zero timeout", func(c *Config) { c.Geocoder.RequestTimeout = 0 }, "geocoder.request_timeout"},
		{"geocoder zero cache entries", func(c *Config) { c.Geocoder.CacheMaxEntries = 0 }, "geocoder.cache_max_entries"},
		{"geocoder zero upstream rate", func(c *Config) { c.Geocoder.UpstreamPerSecond = 0 }, "geocoder.upstream_per_second"},
		{"geocode bucket burst below rate", func(c *Config) { c.RateLimit.Geocode.Burst = 0.01 }, "ratelimit.geocode.burst"},
		{"rzi relative inbox", func(c *Config) { c.Sea.RZI.InboxDir = "inbox" }, "sea.rzi.inbox_dir"},
		{"rzi inbox equals outbox", func(c *Config) { c.Sea.RZI.OutboxDir = c.Sea.RZI.InboxDir }, "must differ"},
		{"rzi zero in-season interval", func(c *Config) { c.Sea.RZI.InSeasonInterval = 0 }, "sea.rzi.in_season_interval"},
		{"rzi zero off-season interval", func(c *Config) { c.Sea.RZI.OffSeasonInterval = 0 }, "sea.rzi.off_season_interval"},
		{"rzi zero timeout", func(c *Config) { c.Sea.RZI.RequestTimeout = 0 }, "sea.rzi.request_timeout"},
		{"rzi zero max file bytes", func(c *Config) { c.Sea.RZI.MaxFileBytes = 0 }, "sea.rzi.max_file_bytes"},
		{"rzi page url over http", func(c *Config) { c.Sea.RZI.Burgas.PageURL = "http://rzi-burgas.bg/x/" }, "sea.rzi.burgas.page_url"},
		{"rzi page url with credentials", func(c *Config) { c.Sea.RZI.Varna.PageURL = "https://u:p@rzi-varna.com/" }, "sea.rzi.varna.page_url"},
		{"rzi max file bytes over cap", func(c *Config) { c.Sea.RZI.MaxFileBytes = 64<<20 + 1 }, "sea.rzi.max_file_bytes"},
		{"rzi timeout over cap", func(c *Config) { c.Sea.RZI.RequestTimeout = 5*time.Minute + 1 }, "sea.rzi.request_timeout"},
		{"rzi in-season interval under a minute", func(c *Config) { c.Sea.RZI.InSeasonInterval = time.Minute - 1 }, "sea.rzi.in_season_interval"},
		{"rzi in-season interval over a week", func(c *Config) { c.Sea.RZI.InSeasonInterval = 7*24*time.Hour + 1 }, "sea.rzi.in_season_interval"},
		{"rzi off-season interval under a minute", func(c *Config) { c.Sea.RZI.OffSeasonInterval = time.Minute - 1 }, "sea.rzi.off_season_interval"},
		{"rzi off-season interval over a week", func(c *Config) { c.Sea.RZI.OffSeasonInterval = 7*24*time.Hour + 1 }, "sea.rzi.off_season_interval"},
		{"zero max_conns", func(c *Config) { c.Listen.MaxConns = 0 }, "listen.max_conns"},
		{"unsafe-inline in csp", func(c *Config) { c.Listen.CSP += "; script-src 'unsafe-inline'" }, "unsafe-inline"},
		{"unsafe-eval in csp", func(c *Config) { c.Listen.CSP += "; script-src 'unsafe-eval'" }, "unsafe-eval"},
		{"bad cidr", func(c *Config) { c.Listen.TrustedProxyCIDRs = []string{"10.0.0.1"} }, "not a CIDR"},
		{"missing database url", func(c *Config) { c.Database.URL = "" }, DatabaseURLEnv},
		{"series timeout above default", func(c *Config) { c.Database.StatementTimeouts.Series = time.Minute }, "tighter budget"},
		{"burst below rate", func(c *Config) { c.RateLimit.Series.Burst = 0.5 }, "below .per_second"},
		{"pages burst below rate", func(c *Config) { c.RateLimit.Pages.Burst = 0.5 }, "ratelimit.pages.burst"},
		{"pages zero rate", func(c *Config) { c.RateLimit.Pages.PerSecond = 0 }, "ratelimit.pages.per_second"},
		{"pages evict beyond ttl", func(c *Config) { c.RateLimit.Pages.EvictInterval = 2 * time.Hour }, "ratelimit.pages.evict_interval"},
		{"evict beyond ttl", func(c *Config) { c.RateLimit.API.EvictInterval = 2 * time.Hour }, "outlive their bucket"},
		{"zero enumerate areas", func(c *Config) { c.RateLimit.Enumerate.AreasPerWindow = 0 }, "areas_per_window"},
		{"poll below floor", func(c *Config) { c.Upstream.PollInterval = 10 * time.Second }, "min_poll_interval"},
		{"cache above half poll", func(c *Config) { c.Cache.DataMaxAge = 4 * time.Minute }, "half of upstream.poll_interval"},
		{"zero coverage threshold", func(c *Config) { c.Store.CoverageThreshold = 0 }, "single sensor"},
		{"unknown default metric", func(c *Config) { c.Series.DefaultMetric = "PM9" }, "not a canonical metric"},
		{"default window matches no period", func(c *Config) { c.Series.DefaultWindow = 3 * time.Hour }, "matches no entry"},
		{"missing metric range", func(c *Config) { delete(c.Quality.Ranges, "pressure") }, "no entry for \"pressure\""},
		// The gas half of the same rule. While canonicalMetrics listed only
		// seven the loop never asked for these, and an unranged metric makes
		// quality.Scorer.InRange reject every reading of it.
		{"missing gas range", func(c *Config) { delete(c.Quality.Ranges, "NO2") }, "no entry for \"NO2\""},
		{"missing O3 range", func(c *Config) { delete(c.Quality.Ranges, "O3") }, "no entry for \"O3\""},
		{"inverted range", func(c *Config) { c.Quality.Ranges["pressure"] = Range{Min: 1100, Max: 650} }, "must exceed min"},
		{"rejection fraction above one", func(c *Config) { c.Backfill.HighRejectionFraction = 1.5 }, "high_rejection_fraction"},
		{"bad colour", func(c *Config) { c.Frontend.NoDataColour = "grey" }, "hex colour"},
		{"zoom tiers inverted", func(c *Config) { c.Frontend.ZoomCity = 12 }, "must be below"},
		// Ported from the deleted internal/config/config_test.go (Task 8, Step
		// 1): these assert rules Validate() still owns, even though the old
		// loader tested them at env-parse time instead of validation time.
		{"malformed base_url", func(c *Config) { c.Listen.BaseURL = "not-a-url" }, "must use http or https"},
		{"relative base_url", func(c *Config) { c.Listen.BaseURL = "/path/to/site" }, "must use http or https"},
		{"zero database api_conns", func(c *Config) { c.Database.APIConns = 0 }, "database.api_conns"},
		{"zero database collector_conns", func(c *Config) { c.Database.CollectorConns = 0 }, "database.collector_conns"},
		{"zero database max_inflight", func(c *Config) { c.Database.MaxInflight = 0 }, "database.max_inflight"},
		// The equivalent of the deleted basemap.style_url host checks, carried
		// forward onto tiles.public_url: httpx.CSP-style header concatenation
		// means a host containing any of these characters could inject a new
		// CSP directive (up to reintroducing 'unsafe-inline') the moment it
		// reaches a response. hostPattern's charset is the only thing standing
		// between an operator-supplied host and that outcome.
		{"tiles host semicolon", func(c *Config) {
			c.Tiles = Tiles{Archive: archiveName, Addr: "127.0.0.1:8082", Dir: "/tiles", PublicURL: "https://tiles.example;object-src"}
		}, "not a valid hostname"},
		{"tiles host double quote", func(c *Config) {
			c.Tiles = Tiles{Archive: archiveName, Addr: "127.0.0.1:8082", Dir: "/tiles", PublicURL: "https://tiles.example\"evil"}
		}, "not a valid hostname"},
		{"tiles host single quote", func(c *Config) {
			c.Tiles = Tiles{Archive: archiveName, Addr: "127.0.0.1:8082", Dir: "/tiles", PublicURL: "https://tiles.example'evil"}
		}, "not a valid hostname"},
		{"tiles host comma", func(c *Config) {
			c.Tiles = Tiles{Archive: archiveName, Addr: "127.0.0.1:8082", Dir: "/tiles", PublicURL: "https://tiles.example,evil"}
		}, "not a valid hostname"},
		// httpx.CSP concatenates the host into the policy twice (img-src and
		// connect-src), so an unbounded host doubles into an oversized header on
		// every response.
		{"tiles host longer than DNS limit", func(c *Config) {
			c.Tiles = Tiles{Archive: archiveName, Addr: "127.0.0.1:8082", Dir: "/tiles", PublicURL: "https://" + strings.Repeat("a", 254) + ".example"}
		}, "must be at most"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := good(t)
			tt.mutate(&cfg)
			err := cfg.Validate()
			if err == nil {
				t.Fatalf("Validate() error = nil, want a rejection mentioning %q", tt.want)
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("Validate() error = %q, want it to mention %q", err, tt.want)
			}
		})
	}
}

// Every violation must be reported in one pass. One-per-restart is a validator
// bug when the file has forty keys.
func TestValidateReportsAllProblemsAtOnce(t *testing.T) {
	cfg := good(t)
	cfg.Listen.MaxConns = 0
	cfg.Store.CoverageThreshold = 0
	cfg.Frontend.NoDataColour = "grey"
	err := cfg.Validate()
	if err == nil {
		t.Fatal("Validate() error = nil, want three problems")
	}
	for _, want := range []string{"listen.max_conns", "store.coverage_threshold", "hex colour"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error does not mention %q:\n%s", want, err)
		}
	}
}

// TestValidateAcceptsLoopbackMetricsAddr: the three forms an operator
// legitimately binds the metrics listener to. No DNS lookup happens for
// "localhost" — it is accepted by name, not resolved.
func TestValidateAcceptsLoopbackMetricsAddr(t *testing.T) {
	for _, addr := range []string{"127.0.0.1:9090", "localhost:9090", "[::1]:9090"} {
		t.Run(addr, func(t *testing.T) {
			cfg := good(t)
			cfg.Listen.MetricsAddr = addr
			if err := cfg.Validate(); err != nil {
				t.Errorf("Validate() error = %v, want %q accepted as loopback", err, addr)
			}
		})
	}
}

// Ported from the deleted config_test.go's TestAcceptsBasemapHostWithPort: a
// self-hosted tile server on a non-standard port is a legitimate deployment,
// and hostPattern must accept "host:port" rather than only a bare host.
func TestValidateAcceptsTilesHostWithPort(t *testing.T) {
	cfg := good(t)
	cfg.Tiles = Tiles{Archive: archiveName, Addr: "127.0.0.1:8082", Dir: "/var/lib/airbg/tiles", PublicURL: "https://tiles.example:8443"}
	cfg.Listen.CSP = "default-src 'self'; connect-src 'self' https://tiles.example:8443"
	if err := cfg.Validate(); err != nil {
		t.Errorf("Validate() error = %v, want a host:port tiles.public_url accepted", err)
	}
}

// Ported from the deleted config_test.go's TestLoadAcceptsExactlyTheMinimum:
// the poll-interval floor is inclusive, so a deployment configured at exactly
// upstream.min_poll_interval must validate.
func TestValidateAcceptsPollIntervalAtTheFloor(t *testing.T) {
	cfg := good(t)
	cfg.Upstream.PollInterval = cfg.Upstream.MinPollInterval
	// cache.data_max_age must also stay within half of the (now much shorter)
	// poll_interval — that is a separate rule (validateUpstreamAndCache) this
	// test is not exercising, so satisfy it rather than let it mask the
	// assertion this test exists for.
	cfg.Cache.DataMaxAge = cfg.Upstream.PollInterval / 2
	if err := cfg.Validate(); err != nil {
		t.Errorf("Validate() error = %v, want poll_interval == min_poll_interval accepted", err)
	}
}

// faulty_share is (0,1]: every reading flagged is the strictest rule allowed.
func TestValidateAcceptsFaultyShareOfOne(t *testing.T) {
	cfg := good(t)
	cfg.Store.Faulty.Share = 1
	if err := cfg.Validate(); err != nil {
		t.Errorf("Validate() error = %v, want faulty_share = 1 accepted", err)
	}
}

// TestValidateRejectsEmptyUnscaledColour. unscaled_colour is the paint value
// for "this metric has no air-quality scale" (temperature, humidity,
// pressure, the two noise metrics) and must be present like every other
// frontend colour — an empty value here is a config bug, not a legal "use
// nothing" state.
func TestValidateRejectsEmptyUnscaledColour(t *testing.T) {
	c := validConfig(t)
	c.Frontend.UnscaledColour = ""
	err := c.Validate()
	if err == nil || !strings.Contains(err.Error(), "frontend.unscaled_colour") {
		t.Fatalf("Validate() = %v, want an error naming frontend.unscaled_colour", err)
	}
}

// Every canonical metric must be settable as series.default_metric. NO2 stands
// for the six EEA gases, which validate.go rejected as "not a canonical
// metric" while canonicalMetrics held only the seven community ones.
func TestValidateAcceptsAGasAsTheDefaultMetric(t *testing.T) {
	for _, metric := range []string{"NO2", "SO2", "O3", "NOX", "CO", "C6H6"} {
		t.Run(metric, func(t *testing.T) {
			cfg := good(t)
			cfg.Series.DefaultMetric = metric
			if err := cfg.Validate(); err != nil {
				t.Errorf("Validate() error = %v, want series.default_metric = %q accepted", err, metric)
			}
		})
	}
}

// archiveName is a representative tiles.archive: a plain, dated PMTiles
// filename, the shape docs/tiles.md tells the operator to generate.
const archiveName = "bulgaria-20260815.pmtiles"

// validConfig loads the committed configuration, so these tests mutate the
// values the service actually ships with rather than a second copy that drifts.
func validConfig(t *testing.T) Config {
	t.Helper()
	t.Setenv(DatabaseURLEnv, "postgres://user:pass@localhost:5432/airbg")
	cfg, err := LoadFile(filepath.Join("..", "..", "airbg.yaml"))
	if err != nil {
		t.Fatalf("LoadFile error = %v, want nil", err)
	}
	return cfg
}

// TestTilesAllOrNothing. Three of four keys set is the shape that produces a
// running server with a map that silently fetches from nowhere.
func TestTilesAllOrNothing(t *testing.T) {
	for name, mutate := range map[string]func(*Config){
		"addr only":       func(c *Config) { c.Tiles = Tiles{Addr: "127.0.0.1:8082"} },
		"dir only":        func(c *Config) { c.Tiles = Tiles{Dir: "/var/lib/airbg/tiles"} },
		"public_url only": func(c *Config) { c.Tiles = Tiles{PublicURL: "https://tiles.airbg.org"} },
		"archive only":    func(c *Config) { c.Tiles = Tiles{Archive: archiveName} },
		"missing dir": func(c *Config) {
			c.Tiles = Tiles{Addr: "127.0.0.1:8082", PublicURL: "https://tiles.airbg.org", Archive: archiveName}
		},
		// The key this fix added, in the shape that would otherwise slip through:
		// everything configured except the archive name, which the handler then
		// has no way to serve.
		"missing archive": func(c *Config) {
			c.Tiles = Tiles{Addr: "127.0.0.1:8082", Dir: "/var/lib/airbg/tiles", PublicURL: "https://tiles.airbg.org"}
		},
	} {
		t.Run(name, func(t *testing.T) {
			cfg := validConfig(t)
			mutate(&cfg)
			// Satisfy the connect-src coupling, so the only rule left that can
			// reject these is the all-or-nothing one. Without this the "missing
			// archive" case passes on the CSP error instead and proves nothing
			// about the key it is named for.
			cfg.Listen.CSP = "default-src 'self'; connect-src 'self' https://tiles.airbg.org"
			if err := cfg.Validate(); err == nil {
				t.Fatal("Validate returned nil, want an error: tiles.* is all-or-nothing")
			}
		})
	}
}

// TestTilesEmptyIsLegal. No tiles configured means no basemap: the map island
// renders markers over frontend.empty_basemap_colour. Local development must
// not need a 300 MB file.
func TestTilesEmptyIsLegal(t *testing.T) {
	cfg := validConfig(t)
	cfg.Tiles = Tiles{}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate with no tiles configured = %v, want nil", err)
	}
	if cfg.Tiles.Enabled() {
		t.Error("Enabled() = true with every key empty")
	}
	if got := cfg.Tiles.StyleURL(); got != "" {
		t.Errorf("StyleURL() = %q, want empty", got)
	}
}

// TestTilesHostMustBeInConnectSrc. MapLibre fetches the style, the glyphs and
// the .pmtiles ranges over fetch/XHR. A CSP that omits the host fails closed and
// the map is blank, with nothing in any server log to say why.
func TestTilesHostMustBeInConnectSrc(t *testing.T) {
	cfg := validConfig(t)
	cfg.Tiles = Tiles{
		Addr:      "127.0.0.1:8082",
		Dir:       "/var/lib/airbg/tiles",
		PublicURL: "https://tiles.airbg.org",
		Archive:   archiveName,
	}
	cfg.Listen.CSP = "default-src 'self'; connect-src 'self'"
	if err := cfg.Validate(); err == nil {
		t.Fatal("Validate returned nil, want an error: connect-src omits tiles.airbg.org")
	}

	// A connect-src token that merely contains the host as a substring must not
	// satisfy the check: "not-tiles.kanarche.eu" contains "tiles.kanarche.eu", but
	// it names a different origin and the browser will still block the fetch.
	cfg.Listen.CSP = "default-src 'self'; connect-src 'self' https://not-tiles.airbg.org"
	if err := cfg.Validate(); err == nil {
		t.Fatal("Validate returned nil, want an error: connect-src only allows a different origin that happens to contain the host as a substring")
	}

	cfg.Listen.CSP = "default-src 'self'; connect-src 'self' https://tiles.airbg.org"
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate with the host in connect-src = %v, want nil", err)
	}
	if got, want := cfg.Tiles.StyleURL(), "https://tiles.airbg.org/style.json"; got != want {
		t.Errorf("StyleURL() = %q, want %q", got, want)
	}

	// The bare-host form (no scheme) is also a valid CSP source expression;
	// an operator may reasonably write either form.
	cfg.Listen.CSP = "default-src 'self'; connect-src 'self' tiles.airbg.org"
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate with the bare host in connect-src = %v, want nil", err)
	}
}

// During the dual-host window connect-src lists both tile origins. Each
// public_url must still match a token exactly, so a lookalike host does not
// stand in for either.
func TestConnectSrcMayListBothTileOrigins(t *testing.T) {
	both := "default-src 'self'; connect-src 'self' https://tiles.airbg.org https://tiles.kanarche.eu"
	for _, publicURL := range []string{"https://tiles.airbg.org", "https://tiles.kanarche.eu"} {
		cfg := validConfig(t)
		cfg.Tiles = Tiles{Addr: "127.0.0.1:8082", Dir: "/var/lib/airbg/tiles", PublicURL: publicURL, Archive: archiveName}
		cfg.Listen.CSP = both
		if err := cfg.Validate(); err != nil {
			t.Errorf("Validate with public_url %s and both origins in connect-src = %v, want nil", publicURL, err)
		}
	}

	cfg := validConfig(t)
	cfg.Tiles = Tiles{Addr: "127.0.0.1:8082", Dir: "/var/lib/airbg/tiles", PublicURL: "https://tiles.kanarche.eu", Archive: archiveName}
	cfg.Listen.CSP = "default-src 'self'; connect-src 'self' https://tiles.airbg.org https://not-tiles.kanarche.eu"
	if err := cfg.Validate(); err == nil {
		t.Error("Validate returned nil, want an error: not-tiles.kanarche.eu is not tiles.kanarche.eu")
	}
}

// TestTilesAddrIsSeparate. Sharing a listener address with the application or
// the metrics listener is the "three listeners simplified back to two" mistake
// in configuration form.
func TestTilesAddrIsSeparate(t *testing.T) {
	for _, addr := range []string{"127.0.0.1:8080", "127.0.0.1:9090"} {
		cfg := validConfig(t)
		cfg.Listen.Addr = "127.0.0.1:8080"
		cfg.Listen.MetricsAddr = "127.0.0.1:9090"
		cfg.Tiles = Tiles{
			Addr:      addr,
			Dir:       "/var/lib/airbg/tiles",
			PublicURL: "https://tiles.airbg.org",
			Archive:   archiveName,
		}
		cfg.Listen.CSP = "default-src 'self'; connect-src 'self' https://tiles.airbg.org"
		if err := cfg.Validate(); err == nil {
			t.Errorf("Validate with tiles.addr = %q returned nil, want an error", addr)
		}
	}
}

// TestTilesArchiveShape. tiles.archive names a file inside tiles.dir and
// nothing else. internal/tiles reads through os.DirFS, so a traversing name
// could not escape the directory anyway — this gate exists so the operator gets
// a startup error naming the key, instead of a handler that finds the file and
// then 404s every request for it because the allowlist takes one path segment.
func TestTilesArchiveShape(t *testing.T) {
	for name, tc := range map[string]struct{ archive, want string }{
		"dated filename": {"bulgaria-20260815.pmtiles", ""},
		"plain filename": {"bulgaria.pmtiles", ""},
		"subdirectory":   {"archives/bulgaria.pmtiles", "plain filename"},
		"leading slash":  {"/var/lib/airbg/bulgaria.pmtiles", "plain filename"},
		"traversal":      {"../bulgaria.pmtiles", "plain filename"},
		"backslash":      {`archives\bulgaria.pmtiles`, "plain filename"},
		"dot":            {".", "plain filename"},
		"dotdot":         {"..", "plain filename"},
	} {
		t.Run(name, func(t *testing.T) {
			cfg := validConfig(t)
			cfg.Tiles = Tiles{
				Addr:      "127.0.0.1:8082",
				Dir:       "/var/lib/airbg/tiles",
				PublicURL: "https://tiles.airbg.org",
				Archive:   tc.archive,
			}
			cfg.Listen.CSP = "default-src 'self'; connect-src 'self' https://tiles.airbg.org"
			err := cfg.Validate()
			if tc.want == "" {
				if err != nil {
					t.Errorf("Validate with tiles.archive = %q returned %v, want nil", tc.archive, err)
				}
				return
			}
			if err == nil {
				t.Fatalf("Validate with tiles.archive = %q returned nil, want an error mentioning %q", tc.archive, tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("Validate with tiles.archive = %q returned %v, want a message mentioning %q", tc.archive, err, tc.want)
			}
		})
	}
}

// TestTilesAllowedOriginsShape. Every entry here is compared to a browser's
// Origin header byte for byte, so any of these shapes produces an allowlist
// entry that matches nothing — and the symptom is identical to the problem the
// operator added it to fix: the other host still cannot read the tiles, and no
// message anywhere says why. Startup is the only place that is visible.
func TestTilesAllowedOriginsShape(t *testing.T) {
	for name, tc := range map[string]struct{ origin, want string }{
		"plain https": {"https://kit.example", ""},
		"http":        {"http://localhost:5173", ""},
		"with a port": {"https://kit.example:8443", ""},
		"no scheme":   {"kit.example", "is not one of http, https"},
		"ftp":         {"ftp://kit.example", "is not one of http, https"},
		// Refused for the same reason as ftp: a scheme is only allowed once an
		// operator has declared it. TestOriginSchemesAdmitADeclaredScheme
		// covers the other half.
		"undeclared custom scheme": {"od://app", "is not one of http, https"},
		"userinfo":                 {"https://user:pass@kit.example", "must not contain userinfo"},
		"empty host":               {"https:///", "names no host"},
		"empty entry":              {"", "empty entry"},
		"wildcard":                 {"*", "wildcards are not matched"},
		"scheme wildcard":          {"https://*.example", "wildcards are not matched"},
		// The two that look right and are not. url.Parse gives a trailing
		// slash a Path of "/", and an Origin header carries neither.
		"trailing slash": {"https://kit.example/", "no path or trailing slash"},
		"path":           {"https://kit.example/preview", "no path or trailing slash"},
		"query":          {"https://kit.example?a=b", "query or fragment"},
		"fragment":       {"https://kit.example#f", "query or fragment"},
	} {
		t.Run(name, func(t *testing.T) {
			// No tiles.* scalars: the origins are optional and validated
			// independently, so this also proves a list on its own does not
			// trip the all-or-nothing rule.
			cfg := validConfig(t)
			cfg.Tiles = Tiles{AllowedOrigins: []string{tc.origin}}
			err := cfg.Validate()
			if tc.want == "" {
				if err != nil {
					t.Errorf("Validate with tiles.allowed_origins = [%q] returned %v, want nil", tc.origin, err)
				}
				return
			}
			if err == nil {
				t.Fatalf("Validate with tiles.allowed_origins = [%q] returned nil, want an error mentioning %q", tc.origin, tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("Validate with tiles.allowed_origins = [%q] returned %v, want a message mentioning %q", tc.origin, err, tc.want)
			}
			// The bad value must be named. An operator with a five-entry list
			// and "one of these is wrong" is no better off than before.
			if tc.origin != "" && !strings.Contains(err.Error(), tc.origin) {
				t.Errorf("Validate error %v does not name the offending value %q", err, tc.origin)
			}
		})
	}
}

// TestOriginSchemesAdmitADeclaredScheme. Declaring a scheme is what lets an
// origin using it be NAMED; it must not admit the scheme wholesale. A desktop
// design tool previews from od://app, a real single origin that is neither
// loopback nor https, and the point of the key is that od://anything-else stays
// refused unless it too is listed.
func TestOriginSchemesAdmitADeclaredScheme(t *testing.T) {
	for name, tc := range map[string]struct {
		origins, schemes []string
		wantErr          bool
	}{
		"declared scheme, named origin":     {[]string{"od://app"}, []string{"od"}, false},
		"declared scheme, no origin named":  {nil, []string{"od"}, false},
		"undeclared scheme":                 {[]string{"od://app"}, nil, true},
		"a different scheme declared":       {[]string{"od://app"}, []string{"figma"}, true},
		"http still works when od declared": {[]string{"https://kit.example"}, []string{"od"}, false},
		// Declaring the scheme does not relax the rest of the shape rules: the
		// entry is still matched byte for byte against an Origin header.
		"declared scheme, trailing slash": {[]string{"od://app/"}, []string{"od"}, true},
		"declared scheme, with a path":    {[]string{"od://app/preview"}, []string{"od"}, true},
		"declared scheme, wildcard host":  {[]string{"od://*"}, []string{"od"}, true},
		// The schemes list itself. "od://" is the shape an operator reaches for
		// first, and it must not silently fail to match the origin's scheme.
		"scheme written as a prefix": {[]string{"od://app"}, []string{"od://"}, true},
		"scheme with a colon":        {[]string{"od://app"}, []string{"od:"}, true},
		"upper-case scheme":          {[]string{"od://app"}, []string{"OD"}, true},
		"empty scheme entry":         {nil, []string{""}, true},
	} {
		t.Run(name, func(t *testing.T) {
			// Asserted on both surfaces in one loop: the two lists are separate
			// config keys sharing one validator, and a copy that drifted would
			// be a rule enforced on the basemap and not on the data API.
			for _, surface := range []string{"tiles", "listen"} {
				cfg := validConfig(t)
				switch surface {
				case "tiles":
					cfg.Tiles = Tiles{AllowedOrigins: tc.origins, AllowedOriginSchemes: tc.schemes}
				case "listen":
					cfg.Listen.AllowedOrigins = tc.origins
					cfg.Listen.AllowedOriginSchemes = tc.schemes
				}
				err := cfg.Validate()
				if tc.wantErr && err == nil {
					t.Errorf("%s.allowed_origins = %q with schemes %q returned nil, want an error",
						surface, tc.origins, tc.schemes)
				}
				if !tc.wantErr && err != nil {
					t.Errorf("%s.allowed_origins = %q with schemes %q returned %v, want nil",
						surface, tc.origins, tc.schemes, err)
				}
			}
		})
	}
}

// TestOriginSchemeSyntaxIsNamedAsSuch. A malformed scheme is refused twice
// over — once here and once by validateOrigins, which will not match "od://" to
// the scheme "od" either — so the entry is rejected regardless. What is only
// true if this check exists is that the operator is told WHICH key is wrong.
// Without it the message is about the origin, and an operator reading "od://app
// has an unknown scheme" after declaring od:// has been sent to correct the
// line that was already right.
func TestOriginSchemeSyntaxIsNamedAsSuch(t *testing.T) {
	for _, scheme := range []string{"od://", "od:", "OD", "1od", "od app"} {
		t.Run(scheme, func(t *testing.T) {
			cfg := validConfig(t)
			cfg.Listen.AllowedOriginSchemes = []string{scheme}
			err := cfg.Validate()
			if err == nil {
				t.Fatalf("listen.allowed_origin_schemes = [%q] returned nil, want an error", scheme)
			}
			if !strings.Contains(err.Error(), "listen.allowed_origin_schemes") {
				t.Errorf("error %v does not name listen.allowed_origin_schemes as the wrong key", err)
			}
			if !strings.Contains(err.Error(), "name a scheme alone") {
				t.Errorf("error %v does not say how to write a scheme", err)
			}
		})
	}
}

// TestListenAllowedOriginsAreSeparateFromTiles. The two keys exist so that
// trusting an origin with the public basemap does not silently also trust it
// with the data API. If either list were ever wired to both surfaces, one of
// these halves fails.
func TestListenAllowedOriginsAreSeparateFromTiles(t *testing.T) {
	cfg := validConfig(t)
	cfg.Tiles = Tiles{AllowedOrigins: []string{"od://app"}, AllowedOriginSchemes: []string{"od"}}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("declaring od for tiles alone returned %v, want nil", err)
	}
	if got := cfg.Listen.AllowedOrigins; len(got) != 0 {
		t.Errorf("listen.allowed_origins = %q after configuring tiles only, want empty", got)
	}

	// And the reverse: declaring od on listen must not make it legal in the
	// tiles list, which is the same key name one level up.
	cfg = validConfig(t)
	cfg.Listen.AllowedOriginSchemes = []string{"od"}
	cfg.Tiles = Tiles{AllowedOrigins: []string{"od://app"}}
	if err := cfg.Validate(); err == nil {
		t.Error("listen.allowed_origin_schemes made od://app legal in tiles.allowed_origins, want an error")
	}
}

// TestTilesPublicURLShape. The host reaches a Content-Security-Policy header
// assembled by concatenation, so anything but a plain absolute http(s) URL is
// rejected — the same rule the deleted basemap.style_url carried.
func TestTilesPublicURLShape(t *testing.T) {
	// want is a distinctive fragment of the message each case must produce.
	// Asserting the message, not merely "some error": several of these URLs also
	// fail the connect-src coupling below, so a bare non-nil check would pass
	// even with the shape gate deleted.
	for name, tc := range map[string]struct{ url, want string }{
		"no scheme":  {"tiles.airbg.org", "must use http or https"},
		"ftp":        {"ftp://tiles.airbg.org", "must use http or https"},
		"userinfo":   {"https://user:pass@tiles.airbg.org", "must not contain userinfo"},
		"space":      {"https://tiles airbg.org", "tiles.public_url"},
		"empty host": {"https:///style.json", "is not a valid hostname"},
		// A path is the case the gate exists for and the one nothing caught:
		// StyleURL yields ".../basemap/style.json", the handler 404s two
		// segments, and the connect-src check still passes because it matches
		// on the host alone. Blank map, no server-side error.
		"path":            {"https://tiles.airbg.org/basemap", "no path"},
		"trailing path":   {"https://tiles.airbg.org/basemap/", "no path"},
		"query":           {"https://tiles.airbg.org?key=secret", "query string"},
		"fragment":        {"https://tiles.airbg.org#frag", "fragment"},
		"path and query":  {"https://tiles.airbg.org/a?b=c", "no path"},
		"root path is ok": {"https://tiles.airbg.org/", ""},
	} {
		t.Run(name, func(t *testing.T) {
			cfg := validConfig(t)
			cfg.Tiles = Tiles{Archive: archiveName, Addr: "127.0.0.1:8082", Dir: "/var/lib/airbg/tiles", PublicURL: tc.url}
			// The origin, not the raw value: the host coupling must be satisfied
			// so that only the shape gate can reject these.
			cfg.Listen.CSP = "default-src 'self'; connect-src 'self' https://tiles.airbg.org"
			err := cfg.Validate()
			if tc.want == "" {
				if err != nil {
					t.Errorf("Validate with tiles.public_url = %q returned %v, want nil", tc.url, err)
				}
				return
			}
			if err == nil {
				t.Fatalf("Validate with tiles.public_url = %q returned nil, want an error mentioning %q", tc.url, tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("Validate with tiles.public_url = %q returned %v, want a message mentioning %q", tc.url, err, tc.want)
			}
		})
	}
}

func TestEEAValidationRejectsBadSettings(t *testing.T) {
	for name, mutate := range map[string]func(*Config){
		"http url":             func(c *Config) { c.EEA.URL = "http://example.invalid" },
		"relative url":         func(c *Config) { c.EEA.URL = "/ParquetFile" },
		"no countries":         func(c *Config) { c.EEA.Countries = nil },
		"zero poll interval":   func(c *Config) { c.EEA.PollInterval = 0 },
		"poll under minimum":   func(c *Config) { c.EEA.PollInterval = time.Minute; c.EEA.MinPollInterval = time.Hour },
		"zero payload bound":   func(c *Config) { c.EEA.MaxPayloadBytes = 0 },
		"metadata url is http": func(c *Config) { c.EEA.MetadataURL = "http://example.invalid/x.csv" },
		// "relative url" above trips the scheme rule as well, so it would still
		// fail with the host rule deleted. This one is https and hostless, so
		// only the host rule can reject it.
		"empty host": func(c *Config) { c.EEA.URL = "https:///ParquetFile" },
		// Nothing else reads metadata_cache at validation time, and an empty
		// one only surfaces at runtime as a cache that never loads.
		"empty metadata_cache": func(c *Config) { c.EEA.MetadataCache = "" },
		// Empty rejects every URL the API offers, so the official layer stays
		// empty and the only symptom is a counter in one log line.
		"empty file_hosts":         func(c *Config) { c.EEA.FileHosts = nil },
		"file_hosts with a scheme": func(c *Config) { c.EEA.FileHosts = []string{"https://blob.invalid"} },
		"file_hosts with a port":   func(c *Config) { c.EEA.FileHosts = []string{"blob.invalid:443"} },
		"file_hosts with a path":   func(c *Config) { c.EEA.FileHosts = []string{"blob.invalid/airquality"} },
	} {
		t.Run(name, func(t *testing.T) {
			c := validConfig(t)
			mutate(&c)
			if err := c.Validate(); err == nil {
				t.Errorf("Validate accepted %s", name)
			}
		})
	}
}

// The block is validated even when disabled, so an operator turning it on does
// not discover the settings are wrong at that moment.
func TestEEAIsValidatedWhenDisabled(t *testing.T) {
	c := validConfig(t)
	c.EEA.Enabled = false
	c.EEA.URL = "not a url at all"
	if err := c.Validate(); err == nil {
		t.Error("Validate skipped the eea block because it was disabled")
	}
}

func TestSeaValidationRejectsBadSettings(t *testing.T) {
	for name, mutate := range map[string]func(*Config){
		"http url":              func(c *Config) { c.Sea.URL = "http://discodata.invalid/sql" },
		"empty host":            func(c *Config) { c.Sea.URL = "https:///sql" },
		"lower-case country":    func(c *Config) { c.Sea.Country = "bg" },
		"quoted country":        func(c *Config) { c.Sea.Country = "B'" },
		"zero request timeout":  func(c *Config) { c.Sea.RequestTimeout = 0 },
		"zero refresh interval": func(c *Config) { c.Sea.RefreshInterval = 0 },
		"zero payload bound":    func(c *Config) { c.Sea.MaxPayloadBytes = 0 },
		"zero max rows":         func(c *Config) { c.Sea.MaxRows = 0 },
	} {
		t.Run(name, func(t *testing.T) {
			c := validConfig(t)
			mutate(&c)
			if err := c.Validate(); err == nil {
				t.Errorf("Validate accepted %s", name)
			}
		})
	}
}

func TestSeaDatahubCommittedPins(t *testing.T) {
	d := validConfig(t).Sea.Datahub
	if got, want := d.SHA256, "39a54c81bcbd30f8770327d2dc271cf68f3c90955d0fca98c3c6890bcfd683b3"; got != want {
		t.Errorf("sea.datahub.sha256 = %q, want %q", got, want)
	}
	if got, want := d.Size, int64(43096327); got != want {
		t.Errorf("sea.datahub.size = %d, want %d", got, want)
	}
	if err := validConfig(t).Validate(); err != nil {
		t.Errorf("Validate(committed) error = %v, want nil", err)
	}
}

func TestSeaDatahubValidationRejectsBadSettings(t *testing.T) {
	for name, mutate := range map[string]func(*SeaDatahub){
		"http url":            func(d *SeaDatahub) { d.URL = "http://sdi.eea.europa.eu/a.xlsx" },
		"relative url":        func(d *SeaDatahub) { d.URL = "/a.xlsx" },
		"host not allowed":    func(d *SeaDatahub) { d.URL = "https://evil.invalid/a.xlsx" },
		"xlsm suffix":         func(d *SeaDatahub) { d.URL = "https://sdi.eea.europa.eu/a.xlsm" },
		"no suffix":           func(d *SeaDatahub) { d.URL = "https://sdi.eea.europa.eu/a" },
		"short sha256":        func(d *SeaDatahub) { d.SHA256 = "abc123" },
		"upper-case sha256":   func(d *SeaDatahub) { d.SHA256 = strings.ToUpper(d.SHA256) },
		"non-hex sha256":      func(d *SeaDatahub) { d.SHA256 = strings.Repeat("g", 64) },
		"empty sha256":        func(d *SeaDatahub) { d.SHA256 = "" },
		"zero size":           func(d *SeaDatahub) { d.Size = 0 },
		"negative size":       func(d *SeaDatahub) { d.Size = -1 },
		"size over the cap":   func(d *SeaDatahub) { d.Size = d.MaxDownloadBytes + 1 },
		"empty allowed_hosts": func(d *SeaDatahub) { d.AllowedHosts = nil },
		"host with a scheme":  func(d *SeaDatahub) { d.AllowedHosts = []string{"https://sdi.eea.europa.eu"} },
		"host with a port":    func(d *SeaDatahub) { d.AllowedHosts = []string{"sdi.eea.europa.eu:443"} },
		"zero timeout":        func(d *SeaDatahub) { d.RequestTimeout = 0 },
		"zero max bytes":      func(d *SeaDatahub) { d.MaxDownloadBytes = 0 },
		"zero max_disagree":   func(d *SeaDatahub) { d.MaxDisagree = 0 },
		"max_disagree over 1": func(d *SeaDatahub) { d.MaxDisagree = 1.5 },
		"zero min coverage":   func(d *SeaDatahub) { d.MinSiteCoverage = 0 },
		"coverage over 1":     func(d *SeaDatahub) { d.MinSiteCoverage = 1.01 },
	} {
		t.Run(name, func(t *testing.T) {
			c := validConfig(t)
			mutate(&c.Sea.Datahub)
			if err := c.Validate(); err == nil {
				t.Errorf("Validate accepted %s", name)
			}
		})
	}
}

// Validated even when the Discodata import is off.
func TestSeaDatahubIsValidatedWhenSeaDisabled(t *testing.T) {
	c := validConfig(t)
	c.Sea.Enabled = false
	c.Sea.Datahub.SHA256 = "bad"
	if err := c.Validate(); err == nil {
		t.Error("Validate skipped sea.datahub because sea was disabled")
	}
}

func TestSeaIsValidatedWhenDisabled(t *testing.T) {
	c := validConfig(t)
	c.Sea.Enabled = false
	c.Sea.URL = "not a url at all"
	if err := c.Validate(); err == nil {
		t.Error("Validate skipped the sea block because it was disabled")
	}
}

func TestSeaUserAgentIsDerived(t *testing.T) {
	c := validConfig(t)
	if c.Sea.UserAgent == "" || c.Sea.UserAgent != c.EEA.UserAgent {
		t.Errorf("Sea.UserAgent = %q, want the collector user agent %q", c.Sea.UserAgent, c.EEA.UserAgent)
	}
}

// Colour slots are fixed: four compared lines, four colours.
func TestChartCompareColoursMustBeFourColours(t *testing.T) {
	for _, v := range []string{
		"#111111,#222222,#333333",
		"#111111,#222222,#333333,#444444,#555555",
		"#111111,#222222,#333333,teal",
	} {
		t.Run(v, func(t *testing.T) {
			c := validConfig(t)
			c.Frontend.ChartCompareColours = v
			if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "chart_compare_colours") {
				t.Errorf("Validate(chart_compare_colours %q) = %v, want a chart_compare_colours problem", v, err)
			}
		})
	}
}

func TestSeaClassColoursMustBeFiveColours(t *testing.T) {
	for name, v := range map[string]string{
		"four entries": "#0b4f9c,#3a8fd9,#8cc5e8,#8e3a9c",
		"six entries":  "#0b4f9c,#3a8fd9,#8cc5e8,#8e3a9c,#9ca3af,#000000",
		"bad colour":   "#0b4f9c,#3a8fd9,#8cc5e8,#8e3a9c,grey",
	} {
		t.Run(name, func(t *testing.T) {
			c := validConfig(t)
			c.Frontend.SeaClassColours = v
			if err := c.Validate(); err == nil {
				t.Errorf("Validate accepted sea_class_colours %q", v)
			}
		})
	}
}

func TestPollenValidationRejectsBadSettings(t *testing.T) {
	for name, mutate := range map[string]func(*Config){
		"http url":                 func(c *Config) { c.Pollen.URL = "http://example.invalid/v1/air-quality" },
		"url with a query":         func(c *Config) { c.Pollen.URL = "https://example.invalid/v1/air-quality?domains=x" },
		"empty host":               func(c *Config) { c.Pollen.URL = "https:///v1/air-quality" },
		"empty domain":             func(c *Config) { c.Pollen.Domain = "" },
		"empty country":            func(c *Config) { c.Pollen.Country = "" },
		"lattice off grid":         func(c *Config) { c.Pollen.LatticeDeg = 0.25 },
		"zero lattice":             func(c *Config) { c.Pollen.LatticeDeg = 0 },
		"negative margin":          func(c *Config) { c.Pollen.LatticeMarginKm = -1 },
		"zero reach":               func(c *Config) { c.Pollen.CellReachKm = 0 },
		"no run times":             func(c *Config) { c.Pollen.RunAtUTC = nil },
		"bad run time":             func(c *Config) { c.Pollen.RunAtUTC = []string{"9:15pm"} },
		"run time past 23:59":      func(c *Config) { c.Pollen.RunAtUTC = []string{"24:00"} },
		"zero stale_after":         func(c *Config) { c.Pollen.StaleAfter = 0 },
		"negative past_days":       func(c *Config) { c.Pollen.PastDays = -1 },
		"zero forecast_days":       func(c *Config) { c.Pollen.ForecastDays = 0 },
		"days_shown over forecast": func(c *Config) { c.Pollen.DaysShown = c.Pollen.ForecastDays + 1 },
		"zero days_shown":          func(c *Config) { c.Pollen.DaysShown = 0 },
		"min_hours over a day":     func(c *Config) { c.Pollen.MinHours = 25 },
		"zero min_hours":           func(c *Config) { c.Pollen.MinHours = 0 },
		"zero request timeout":     func(c *Config) { c.Pollen.RequestTimeout = 0 },
		"zero points per req":      func(c *Config) { c.Pollen.PointsPerReq = 0 },
		"zero payload bound":       func(c *Config) { c.Pollen.MaxPayloadBytes = 0 },
		"no species":               func(c *Config) { c.Pollen.Species = nil },
		"unknown species":          func(c *Config) { c.Pollen.Species[0].Name = "oak" },
		"duplicate species":        func(c *Config) { c.Pollen.Species[1].Name = c.Pollen.Species[0].Name },
		"one level":                func(c *Config) { c.Pollen.Species[0].Levels = []float64{3} },
		"three levels":             func(c *Config) { c.Pollen.Species[0].Levels = []float64{3, 50, 100} },
		"four levels":              func(c *Config) { c.Pollen.Species[0].Levels = []float64{0.2, 10, 30, 100} },
		"no levels":                func(c *Config) { c.Pollen.Species[0].Levels = nil },
		"levels equal":             func(c *Config) { c.Pollen.Species[0].Levels = []float64{10, 10} },
		"levels descending":        func(c *Config) { c.Pollen.Species[0].Levels = []float64{50, 3} },
		"zero season start":        func(c *Config) { c.Pollen.Species[0].Levels = []float64{0, 50} },
		"negative season start":    func(c *Config) { c.Pollen.Species[0].Levels = []float64{-1, 50} },
	} {
		t.Run(name, func(t *testing.T) {
			c := validConfig(t)
			mutate(&c)
			if err := c.Validate(); err == nil {
				t.Errorf("Validate accepted %s", name)
			} else if !strings.Contains(err.Error(), "pollen.") {
				t.Errorf("Validate error %v does not name the pollen block", err)
			}
		})
	}
}

func TestPollenIsValidatedWhenDisabled(t *testing.T) {
	c := validConfig(t)
	c.Pollen.Enabled = false
	c.Pollen.URL = "not a url at all"
	if err := c.Validate(); err == nil {
		t.Error("Validate skipped the pollen block because it was disabled")
	}
}

func TestPollenRunTimesAreSorted(t *testing.T) {
	p := Pollen{RunAtUTC: []string{"21:15", "09:05"}}
	got := p.RunTimes()
	want := []time.Duration{9*time.Hour + 5*time.Minute, 21*time.Hour + 15*time.Minute}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("RunTimes = %v, want %v", got, want)
	}
}

// ECMWF IFS updates four times a day; polling hourly spent Open-Meteo quota on unchanged runs.
func TestWindPollsEveryThreeHours(t *testing.T) {
	if got := validConfig(t).Wind.PollInterval; got != 3*time.Hour {
		t.Errorf("wind.poll_interval = %v, want 3h", got)
	}
}

// Each run covers forecast_hours from its fetch; a longer gap would leave hours with no row.
func TestWindForecastMustOutlastThePollInterval(t *testing.T) {
	cfg := validConfig(t)
	cfg.Wind.PollInterval = time.Duration(cfg.Wind.ForecastHours) * time.Hour
	err := cfg.Validate()
	if err == nil || !strings.Contains(err.Error(), "wind.poll_interval") {
		t.Errorf("Validate() = %v, want a wind.poll_interval coverage error", err)
	}
	cfg.Wind.PollInterval = time.Duration(cfg.Wind.ForecastHours-1) * time.Hour
	if err := cfg.Validate(); err != nil {
		t.Errorf("Validate() = %v, want an interval inside the forecast accepted", err)
	}
}

// The fetcher ships on, with the plan's cadence and caps.
func TestSeaRZIShippedDefaults(t *testing.T) {
	r := good(t).Sea.RZI
	if !r.Enabled {
		t.Error("sea.rzi.enabled = false, want true")
	}
	if r.InSeasonInterval != 6*time.Hour || r.OffSeasonInterval != 24*time.Hour {
		t.Errorf("intervals = %v, %v", r.InSeasonInterval, r.OffSeasonInterval)
	}
	if r.MaxFileBytes != 5<<20 || r.RequestTimeout != 30*time.Second {
		t.Errorf("caps = %d, %v", r.MaxFileBytes, r.RequestTimeout)
	}
}

func TestUVValidationRejectsBadSettings(t *testing.T) {
	for name, mutate := range map[string]func(*Config){
		"http url":            func(c *Config) { c.UV.URL = "http://example.invalid/v1/forecast" },
		"url with a query":    func(c *Config) { c.UV.URL = "https://example.invalid/v1/forecast?x=1" },
		"empty host":          func(c *Config) { c.UV.URL = "https:///v1/forecast" },
		"zero poll_interval":  func(c *Config) { c.UV.PollInterval = 0 },
		"zero retry_interval": func(c *Config) { c.UV.RetryInterval = 0 },
		"zero stale_after":    func(c *Config) { c.UV.StaleAfter = 0 },
		"zero timeout":        func(c *Config) { c.UV.RequestTimeout = 0 },
		"zero points":         func(c *Config) { c.UV.PointsPerReq = 0 },
		"zero payload":        func(c *Config) { c.UV.MaxPayloadBytes = 0 },
	} {
		cfg := good(t)
		mutate(&cfg)
		if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), "uv.") {
			t.Errorf("%s: Validate() = %v, want a uv. error", name, err)
		}
	}
}

func TestMeteoAlarmValidationRejectsBadSettings(t *testing.T) {
	for name, mutate := range map[string]func(*Config){
		"http url":              func(c *Config) { c.MeteoAlarm.URL = "http://example.invalid/feed" },
		"empty host":            func(c *Config) { c.MeteoAlarm.URL = "https:///feed" },
		"zero poll_interval":    func(c *Config) { c.MeteoAlarm.PollInterval = 0 },
		"zero retry_interval":   func(c *Config) { c.MeteoAlarm.RetryInterval = 0 },
		"zero stale_after":      func(c *Config) { c.MeteoAlarm.StaleAfter = 0 },
		"zero max_age":          func(c *Config) { c.MeteoAlarm.MaxAge = 0 },
		"zero timeout":          func(c *Config) { c.MeteoAlarm.RequestTimeout = 0 },
		"zero payload":          func(c *Config) { c.MeteoAlarm.MaxPayloadBytes = 0 },
		"poll not before stale": func(c *Config) { c.MeteoAlarm.PollInterval = c.MeteoAlarm.StaleAfter },
		"over ten minutes old":  func(c *Config) { c.MeteoAlarm.StaleAfter = 10 * time.Minute },
	} {
		cfg := good(t)
		mutate(&cfg)
		if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), "meteoalarm.") {
			t.Errorf("%s: Validate() = %v, want a meteoalarm. error", name, err)
		}
	}
}

func TestCommittedMeteoAlarmSettings(t *testing.T) {
	c := good(t).MeteoAlarm
	if !c.Enabled || c.URL != "https://feeds.meteoalarm.org/api/v1/warnings/feeds-bulgaria" || c.PollInterval != 2*time.Minute ||
		c.RetryInterval != time.Minute || c.StaleAfter != 7*time.Minute || c.MaxAge != time.Minute ||
		c.UserAgent != CollectorUserAgent(good(t).Listen.BaseURL) {
		t.Errorf("meteoalarm = %+v", c)
	}
}

func TestCommittedUVSettings(t *testing.T) {
	c := good(t).UV
	if !c.Enabled || c.URL != "https://api.open-meteo.com/v1/forecast" || c.PollInterval != 3*time.Hour ||
		c.RetryInterval != 10*time.Minute || c.StaleAfter != 24*time.Hour || c.RequestTimeout != 30*time.Second ||
		c.PointsPerReq != 100 || c.UserAgent != CollectorUserAgent(good(t).Listen.BaseURL) {
		t.Errorf("uv = %+v", c)
	}
}

func TestFiresValidationRejectsBadSettings(t *testing.T) {
	for name, mutate := range map[string]func(*Config){
		"http url":              func(c *Config) { c.Fires.URLs = map[string]string{"NOAA-20": "http://example.invalid/f.csv"} },
		"empty host":            func(c *Config) { c.Fires.URLs = map[string]string{"NOAA-20": "https:///f.csv"} },
		"no urls":               func(c *Config) { c.Fires.URLs = map[string]string{} },
		"zero poll_interval":    func(c *Config) { c.Fires.PollInterval = 0 },
		"zero retry_interval":   func(c *Config) { c.Fires.RetryInterval = 0 },
		"zero stale_after":      func(c *Config) { c.Fires.StaleAfter = 0 },
		"zero max_age":          func(c *Config) { c.Fires.MaxAge = 0 },
		"zero timeout":          func(c *Config) { c.Fires.RequestTimeout = 0 },
		"zero payload":          func(c *Config) { c.Fires.MaxPayloadBytes = 0 },
		"poll not before stale": func(c *Config) { c.Fires.PollInterval = c.Fires.StaleAfter },
	} {
		cfg := good(t)
		mutate(&cfg)
		if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), "fires.") {
			t.Errorf("%s: Validate() = %v, want a fires. error", name, err)
		}
	}
}

func TestCommittedFiresSettings(t *testing.T) {
	c := good(t).Fires
	const base = "https://firms.modaps.eosdis.nasa.gov/data/active_fire/"
	if !c.Enabled || len(c.URLs) != 2 ||
		c.URLs["NOAA-20"] != base+"noaa-20-viirs-c2/csv/J1_VIIRS_C2_Europe_24h.csv" ||
		c.URLs["NOAA-21"] != base+"noaa-21-viirs-c2/csv/J2_VIIRS_C2_Europe_24h.csv" ||
		c.PollInterval != 30*time.Minute || c.StaleAfter != 24*time.Hour || c.MaxAge != 5*time.Minute ||
		c.UserAgent != CollectorUserAgent(good(t).Listen.BaseURL) {
		t.Errorf("fires = %+v", c)
	}
}
