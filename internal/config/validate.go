package config

import (
	"fmt"
	"maps"
	"math"
	"net"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
)

// hostPattern and maxHostLength are validation mechanics, not tunables: they
// describe what a hostname is, which is not an operator decision.
var hostPattern = regexp.MustCompile(`^[A-Za-z0-9.-]+(:[0-9]+)?$`)

const maxHostLength = 253

var colourPattern = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// canonicalMetrics mirrors upstream.CanonicalMetrics(). It is a second copy
// because internal/upstream imports internal/config, so importing back would be
// a cycle; TestCanonicalMetricsMatchUpstream in the external test package
// compares the two and fails if either drifts.
var canonicalMetrics = map[string]bool{
	"P1": true, "P2": true, "temperature": true, "humidity": true,
	"pressure": true, "noise_LAeq": true, "noise_LA_max": true,
	"SO2": true, "O3": true, "NO2": true, "NOX": true, "CO": true, "C6H6": true,
}

// problems accumulates every violation so an operator sees the whole list in one
// startup attempt rather than one per restart.
type problems []string

func (p *problems) addf(format string, args ...any) {
	*p = append(*p, fmt.Sprintf(format, args...))
}

func (p *problems) positive(path string, d time.Duration) {
	if d <= 0 {
		p.addf("%s = %v, must be greater than zero", path, d)
	}
}

// within rejects a duration outside [lo, hi].
func (p *problems) within(path string, d, lo, hi time.Duration) {
	if d < lo || d > hi {
		p.addf("%s = %v, must be between %v and %v", path, d, lo, hi)
	}
}

func (p *problems) positiveInt(path string, n int) {
	if n <= 0 {
		p.addf("%s = %d, must be greater than zero", path, n)
	}
}

func (p *problems) positiveFloat(path string, x float64) {
	if x <= 0 {
		p.addf("%s = %v, must be greater than zero", path, x)
	}
}

// parseErrorReason extracts the underlying reason from a url.Parse failure
// without the input string url.Error.Error() would otherwise quote. Used
// wherever the parsed URL comes from operator input, such as tiles.public_url.
func parseErrorReason(err error) string {
	if ue, ok := err.(*url.Error); ok {
		return ue.Err.Error()
	}
	return err.Error()
}

func (c Config) Validate() error {
	var p problems

	c.validateListen(&p)
	c.validateTimeouts(&p)
	c.validateDatabase(&p)
	c.validateRateLimit(&p)
	c.validateUpstreamAndCache(&p)
	c.validateWind(&p)
	c.validatePollen(&p)
	c.validateUV(&p)
	c.validateMeteoAlarm(&p)
	c.validateFires(&p)
	c.validateEEA(&p)
	c.validateCloudflare(&p)
	c.validateSea(&p)
	c.validateGeocoder(&p)
	c.validateStoreAndSeries(&p)
	c.validateQuality(&p)
	c.validateFrontend(&p)
	c.validateTiles(&p)
	c.validateSocial(&p)
	c.validateFeedback(&p)

	if len(p) > 0 {
		return fmt.Errorf("config: %d problem(s):\n  %s", len(p), strings.Join(p, "\n  "))
	}
	return nil
}

func (c Config) validateListen(p *problems) {
	addr := c.Listen.Addr
	if addr == "" {
		p.addf("listen.addr is empty")
	} else {
		if len(addr) > maxHostLength {
			p.addf("listen.addr is %d bytes, must be at most %d", len(addr), maxHostLength)
		}
		if !hostPattern.MatchString(addr) {
			p.addf("listen.addr = %q, must be host:port", addr)
		}
	}
	c.validateMetricsAddr(p)
	// Sharing the address means /metrics is reachable from the public chain,
	// which hands an attacker the counters that show whether their probing is
	// being rate limited.
	if sameListenAddr(c.Listen.Addr, c.Listen.MetricsAddr) {
		p.addf("listen.addr and listen.metrics_addr are both %q; the private listener must be separate", c.Listen.Addr)
	}
	if u, err := url.Parse(c.Listen.BaseURL); err != nil {
		p.addf("listen.base_url = %q is not a URL: %v", c.Listen.BaseURL, err)
	} else if u.Scheme != "http" && u.Scheme != "https" {
		p.addf("listen.base_url = %q must use http or https", c.Listen.BaseURL)
	} else if u.Host == "" {
		p.addf("listen.base_url = %q must be absolute", c.Listen.BaseURL)
	} else if u.User != nil {
		p.addf("listen.base_url must not contain userinfo")
	}
	if c.Listen.MaxConns <= 0 {
		p.addf("listen.max_conns = %d, must be greater than zero; zero would be an unlimited public listener", c.Listen.MaxConns)
	}
	for _, cidr := range c.Listen.TrustedProxyCIDRs {
		if _, _, err := net.ParseCIDR(cidr); err != nil {
			p.addf("listen.trusted_proxy_cidrs contains %q, which is not a CIDR: %v", cidr, err)
		}
	}
	// A CSP with either of these is decorative. Making the policy configurable
	// must not make it disableable.
	for _, bad := range []string{"unsafe-inline", "unsafe-eval"} {
		if strings.Contains(c.Listen.CSP, bad) {
			p.addf("listen.csp contains %q, which is never permitted", bad)
		}
	}
	if !strings.Contains(c.Listen.CSP, "default-src") {
		p.addf("listen.csp has no default-src directive")
	}
	if c.Listen.PermissionsPolicy == "" {
		p.addf("listen.permissions_policy is empty; write an explicit denial list instead")
	}
	validateOriginSchemes(p, "listen.allowed_origin_schemes", "listen.allowed_origins",
		c.Listen.AllowedOriginSchemes)
	validateOrigins(p, "listen.allowed_origins", "listen.allowed_origin_schemes",
		c.Listen.AllowedOrigins, c.Listen.AllowedOriginSchemes)
}

// validateMetricsAddr rejects any listen.metrics_addr not reachable only from
// this host. /metrics sits outside the public chain's rate limiter and CSP,
// so binding it off-host hands every counter to whoever can reach the port.
func (c Config) validateMetricsAddr(p *problems) {
	addr := c.Listen.MetricsAddr
	if addr == "" {
		p.addf("listen.metrics_addr is empty")
		return
	}
	if len(addr) > maxHostLength {
		p.addf("listen.metrics_addr is %d bytes, must be at most %d", len(addr), maxHostLength)
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		p.addf("listen.metrics_addr = %q, must be host:port: %v", addr, err)
		return
	}
	if host == "localhost" {
		return
	}
	// No DNS lookup here: config validation runs before a resolver exists,
	// and any hostname other than "localhost" is deliberately unrecognised.
	if host == "" || host == "0.0.0.0" || host == "::" {
		p.addf("listen.metrics_addr = %q, must be loopback (the metrics listener must never be reachable off-host)", addr)
		return
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		p.addf("listen.metrics_addr = %q, must be loopback (the metrics listener must never be reachable off-host)", addr)
	}
}

func (c Config) validateTimeouts(p *problems) {
	p.positive("timeouts.read_header", c.Timeouts.ReadHeader)
	p.positive("timeouts.read", c.Timeouts.Read)
	p.positive("timeouts.write", c.Timeouts.Write)
	p.positive("timeouts.idle", c.Timeouts.Idle)
	p.positive("timeouts.shutdown_grace", c.Timeouts.ShutdownGrace)
	if c.Timeouts.Read < c.Timeouts.ReadHeader {
		p.addf("timeouts.read (%v) is shorter than timeouts.read_header (%v)", c.Timeouts.Read, c.Timeouts.ReadHeader)
	}
}

func (c Config) validateDatabase(p *problems) {
	if c.Database.URL == "" && !c.offline {
		p.addf("%s is not set in the environment (directly, or via %s naming a file); it is required and must never be written to the config file", DatabaseURLEnv, DatabaseURLFileEnv)
	}
	if c.Database.APIConns <= 0 {
		p.addf("database.api_conns = %d, must be greater than zero", c.Database.APIConns)
	}
	if c.Database.CollectorConns <= 0 {
		p.addf("database.collector_conns = %d, must be greater than zero", c.Database.CollectorConns)
	}
	if c.Database.MaxInflight <= 0 {
		p.addf("database.max_inflight = %d, must be greater than zero", c.Database.MaxInflight)
	}
	t := c.Database.StatementTimeouts
	p.positive("database.statement_timeouts.default", t.Default)
	p.positive("database.statement_timeouts.assign", t.Assign)
	p.positive("database.statement_timeouts.operator", t.Operator)
	p.positive("database.statement_timeouts.series", t.Series)
	// /series is the most expensive public query, so its budget must stay at or
	// below the default rather than above it.
	if t.Series > t.Default {
		p.addf("database.statement_timeouts.series (%v) exceeds .default (%v); the public series query must be the tighter budget", t.Series, t.Default)
	}
}

func (c Config) validateRateLimit(p *problems) {
	for path, b := range map[string]Bucket{
		"ratelimit.api":     c.RateLimit.API,
		"ratelimit.pages":   c.RateLimit.Pages,
		"ratelimit.series":  c.RateLimit.Series.Bucket,
		"ratelimit.geocode": c.RateLimit.Geocode,
		"ratelimit.alerts":  c.RateLimit.Alerts,
	} {
		p.positiveFloat(path+".per_second", b.PerSecond)
		p.positiveFloat(path+".burst", b.Burst)
		p.positive(path+".ttl", b.TTL)
		p.positive(path+".evict_interval", b.EvictInterval)
		if b.Burst < b.PerSecond {
			p.addf("%s.burst (%v) is below .per_second (%v); the bucket could never fill for one second of traffic", path, b.Burst, b.PerSecond)
		}
		if b.EvictInterval > b.TTL {
			p.addf("%s.evict_interval (%v) exceeds .ttl (%v); entries would outlive their bucket", path, b.EvictInterval, b.TTL)
		}
	}
	// Only the series bucket carries a retry_after: it is the 503 admission hint,
	// not a rate-limit value. The API bucket's 429 Retry-After is computed.
	p.positive("ratelimit.series.retry_after", c.RateLimit.Series.RetryAfter)
	e := c.RateLimit.Enumerate
	p.positiveInt("ratelimit.enumerate.areas_per_window", e.AreasPerWindow)
	p.positiveInt("ratelimit.enumerate.sensors_per_window", e.SensorsPerWindow)
	p.positive("ratelimit.enumerate.window", e.Window)
	p.positive("ratelimit.enumerate.retry_after", e.RetryAfter)
	p.positiveInt("ratelimit.shard_count", c.RateLimit.ShardCount)
}

func (c Config) validateUpstreamAndCache(p *problems) {
	if u, err := url.Parse(c.Upstream.URL); err != nil {
		p.addf("upstream.url = %q is not a URL: %v", c.Upstream.URL, err)
	} else if u.Scheme != "http" && u.Scheme != "https" {
		p.addf("upstream.url = %q must use http or https", c.Upstream.URL)
	} else if u.Host == "" {
		p.addf("upstream.url = %q must be absolute", c.Upstream.URL)
	} else if strings.Contains(u.Path, "country=") {
		// The country filter is now built from upstream.countries. A URL that
		// still carries its own would win silently — the client appends a
		// second segment and sensor.community honours the first — leaving the
		// fetch narrower than the boundary set, which looks exactly like
		// "those countries have no sensors".
		p.addf("upstream.url = %q still contains a country= filter; move the countries to upstream.countries and end the url at the filter path", c.Upstream.URL)
	}

	// An empty list is rejected rather than treated as "everything": it would
	// fetch the entire global feed and then have no boundary to filter it
	// against, which is the unfiltered-ingest hole task 17 closed.
	if len(c.Upstream.Countries) == 0 {
		p.addf("upstream.countries is empty; list at least one ISO 3166-1 alpha-2 code, e.g. [\"BG\"]")
	}
	seenCountry := make(map[string]bool, len(c.Upstream.Countries))
	for i, code := range c.Upstream.Countries {
		if !IsCountryCode(code) {
			p.addf("upstream.countries[%d] = %q, must be an uppercase two-letter ISO 3166-1 alpha-2 code such as \"BG\"", i, code)
			continue
		}
		if seenCountry[code] {
			// A duplicate changes no sensor's fate — the boundary query uses
			// ANY() and the LATERAL join takes one row — but it does repeat
			// the code in the fetch URL and in the "configured but not
			// imported" warning, so it is a typo worth naming.
			p.addf("upstream.countries[%d] = %q is listed more than once", i, code)
		}
		seenCountry[code] = true
	}
	p.positive("upstream.request_timeout", c.Upstream.RequestTimeout)
	p.positive("upstream.min_poll_interval", c.Upstream.MinPollInterval)
	// Polling a volunteer-run public API faster than the floor is abusive, so
	// the floor is enforced rather than advisory.
	if c.Upstream.PollInterval < c.Upstream.MinPollInterval {
		p.addf("upstream.poll_interval (%v) is below upstream.min_poll_interval (%v)", c.Upstream.PollInterval, c.Upstream.MinPollInterval)
	}
	if c.Upstream.MaxPayloadBytes <= 0 {
		p.addf("upstream.max_payload_bytes = %d, must be greater than zero", c.Upstream.MaxPayloadBytes)
	}
	p.positive("cache.data_max_age", c.Cache.DataMaxAge)
	p.positive("cache.scales_max_age", c.Cache.ScalesMaxAge)
	// A client caching for longer than one ingest cycle can show a reading that
	// has already been superseded. This was a code comment; here it is checked.
	if half := c.Upstream.PollInterval / 2; c.Cache.DataMaxAge > half {
		p.addf("cache.data_max_age (%v) exceeds half of upstream.poll_interval (%v)", c.Cache.DataMaxAge, half)
	}
}

// validateWind checks the overlay's settings even when it is disabled, so a
// block that has rotted while switched off is caught before someone enables it.
// See docs/wind-overlay.md.
func (c Config) validateWind(p *problems) {
	if u, err := url.Parse(c.Wind.URL); err != nil {
		p.addf("wind.url = %q is not a URL: %v", c.Wind.URL, err)
	} else if u.Scheme != "https" {
		// https only, unlike upstream.url: this is a third party the operator
		// does not run, reached from the collector.
		p.addf("wind.url = %q must use https", c.Wind.URL)
	} else if u.Host == "" {
		p.addf("wind.url = %q must be absolute", c.Wind.URL)
	} else if u.RawQuery != "" {
		// The client builds every parameter, including the model. A query
		// string here would be silently dropped.
		p.addf("wind.url = %q must carry no query string; the model goes in wind.model", c.Wind.URL)
	}

	if c.Wind.Model == "" {
		p.addf("wind.model is empty; it names the model in the overlay's own label, so it cannot be blank")
	}
	// The resolution is shown to the user as the grid the arrows are upsampled
	// from. Wrong here means the map understates how coarse it is.
	p.positiveFloat("wind.resolution_deg", c.Wind.ResolutionDeg)
	p.positive("wind.request_timeout", c.Wind.RequestTimeout)
	p.positive("wind.poll_interval", c.Wind.PollInterval)
	p.positive("wind.retention", c.Wind.Retention)
	p.positiveInt("wind.forecast_hours", c.Wind.ForecastHours)
	p.positiveInt("wind.points_per_request", c.Wind.PointsPerReq)

	if c.Wind.MaxPayloadBytes <= 0 {
		p.addf("wind.max_payload_bytes must be positive, got %d", c.Wind.MaxPayloadBytes)
	}
	// Retention shorter than the forecast would delete rows the overlay is
	// still serving, which reads as a layer that goes blank at the far end.
	if h := time.Duration(c.Wind.ForecastHours) * time.Hour; c.Wind.Retention < h {
		p.addf("wind.retention (%v) is shorter than wind.forecast_hours (%v); stored forecasts would expire while still being served", c.Wind.Retention, h)
	}
	// Each run writes forecast_hours from its fetch hour; the next run must land inside that span.
	if h := time.Duration(c.Wind.ForecastHours) * time.Hour; c.Wind.PollInterval >= h {
		p.addf("wind.poll_interval (%v) is not shorter than wind.forecast_hours (%v); hours past the last run would have no forecast", c.Wind.PollInterval, h)
	}
}

// validateUV checks the block even when disabled, like validateWind.
func (c Config) validateUV(p *problems) {
	uc := c.UV
	if u, err := url.Parse(uc.URL); err != nil {
		p.addf("uv.url = %q is not a URL: %s", uc.URL, parseErrorReason(err))
	} else if u.Scheme != "https" {
		p.addf("uv.url = %q must use https", uc.URL)
	} else if u.Host == "" {
		p.addf("uv.url = %q must be absolute", uc.URL)
	} else if u.RawQuery != "" {
		p.addf("uv.url = %q must carry no query string; the client builds every parameter", uc.URL)
	}
	p.positive("uv.poll_interval", uc.PollInterval)
	p.positive("uv.retry_interval", uc.RetryInterval)
	p.positive("uv.stale_after", uc.StaleAfter)
	p.positive("uv.request_timeout", uc.RequestTimeout)
	p.positiveInt("uv.points_per_request", uc.PointsPerReq)
	if uc.MaxPayloadBytes <= 0 {
		p.addf("uv.max_payload_bytes must be positive, got %d", uc.MaxPayloadBytes)
	}
}

// meteoAlarmMaxDelay is the longest delay the MeteoAlarm terms allow.
const meteoAlarmMaxDelay = 10 * time.Minute

// validateMeteoAlarm checks the block even when disabled, like validateWind.
func (c Config) validateMeteoAlarm(p *problems) {
	mc := c.MeteoAlarm
	if u, err := url.Parse(mc.URL); err != nil {
		p.addf("meteoalarm.url = %q is not a URL: %s", mc.URL, parseErrorReason(err))
	} else if u.Scheme != "https" {
		p.addf("meteoalarm.url = %q must use https", mc.URL)
	} else if u.Host == "" {
		p.addf("meteoalarm.url = %q must be absolute", mc.URL)
	}
	p.positive("meteoalarm.poll_interval", mc.PollInterval)
	p.positive("meteoalarm.retry_interval", mc.RetryInterval)
	p.positive("meteoalarm.stale_after", mc.StaleAfter)
	p.positive("meteoalarm.max_age", mc.MaxAge)
	p.positive("meteoalarm.request_timeout", mc.RequestTimeout)
	if mc.MaxPayloadBytes <= 0 {
		p.addf("meteoalarm.max_payload_bytes must be positive, got %d", mc.MaxPayloadBytes)
	}
	if mc.PollInterval >= mc.StaleAfter {
		p.addf("meteoalarm.poll_interval (%v) must be shorter than meteoalarm.stale_after (%v)", mc.PollInterval, mc.StaleAfter)
	}
	if d := mc.StaleAfter + mc.MaxAge; d > meteoAlarmMaxDelay {
		p.addf("meteoalarm.stale_after plus meteoalarm.max_age (%v) exceeds the %v the MeteoAlarm terms allow", d, meteoAlarmMaxDelay)
	}
}

// validateFires checks the block even when disabled, like validateWind.
func (c Config) validateFires(p *problems) {
	fc := c.Fires
	if len(fc.URLs) == 0 {
		p.addf("fires.urls must not be empty")
	}
	for _, name := range slices.Sorted(maps.Keys(fc.URLs)) {
		if u, err := url.Parse(fc.URLs[name]); err != nil {
			p.addf("fires.urls.%s is not a URL: %s", name, parseErrorReason(err))
		} else if u.Scheme != "https" || u.Host == "" {
			p.addf("fires.urls.%s = %q must be an absolute https URL", name, fc.URLs[name])
		}
	}
	p.positive("fires.poll_interval", fc.PollInterval)
	p.positive("fires.retry_interval", fc.RetryInterval)
	p.positive("fires.stale_after", fc.StaleAfter)
	p.positive("fires.max_age", fc.MaxAge)
	p.positive("fires.request_timeout", fc.RequestTimeout)
	if fc.MaxPayloadBytes <= 0 {
		p.addf("fires.max_payload_bytes must be positive, got %d", fc.MaxPayloadBytes)
	}
	if fc.PollInterval >= fc.StaleAfter {
		p.addf("fires.poll_interval (%v) must be shorter than fires.stale_after (%v)", fc.PollInterval, fc.StaleAfter)
	}
}

// PollenSpeciesNames are the CAMS species the migration's CHECK admits.
var PollenSpeciesNames = map[string]bool{
	"alder": true, "birch": true, "grass": true, "mugwort": true, "olive": true, "ragweed": true,
}

// validatePollen checks the block even when disabled, like validateWind.
func (c Config) validatePollen(p *problems) {
	pc := c.Pollen
	if u, err := url.Parse(pc.URL); err != nil {
		p.addf("pollen.url = %q is not a URL: %s", pc.URL, parseErrorReason(err))
	} else if u.Scheme != "https" {
		p.addf("pollen.url = %q must use https", pc.URL)
	} else if u.Host == "" {
		p.addf("pollen.url = %q must be absolute", pc.URL)
	} else if u.RawQuery != "" {
		p.addf("pollen.url = %q must carry no query string; the client builds every parameter", pc.URL)
	}
	if pc.Domain == "" {
		p.addf("pollen.domain is empty")
	}
	if pc.Country == "" {
		p.addf("pollen.country is empty")
	}
	// The CAMS Europe grid is 0.1 degrees; a step off it samples between cells.
	if steps := pc.LatticeDeg / 0.1; pc.LatticeDeg <= 0 || math.Abs(steps-math.Round(steps)) > 1e-9 {
		p.addf("pollen.lattice_deg = %v, must be a positive multiple of 0.1", pc.LatticeDeg)
	}
	if pc.LatticeMarginKm < 0 {
		p.addf("pollen.lattice_margin_km = %v, must not be negative", pc.LatticeMarginKm)
	}
	p.positiveFloat("pollen.cell_reach_km", pc.CellReachKm)
	if len(pc.RunAtUTC) == 0 {
		p.addf("pollen.run_at_utc is empty")
	}
	for _, s := range pc.RunAtUTC {
		if _, ok := parseClock(s); !ok {
			p.addf("pollen.run_at_utc entry %q, must be HH:MM", s)
		}
	}
	p.positive("pollen.stale_after", pc.StaleAfter)
	p.positive("pollen.request_timeout", pc.RequestTimeout)
	if pc.PastDays < 0 {
		p.addf("pollen.past_days = %d, must not be negative", pc.PastDays)
	}
	p.positiveInt("pollen.forecast_days", pc.ForecastDays)
	p.positiveInt("pollen.days_shown", pc.DaysShown)
	if pc.DaysShown > pc.ForecastDays {
		p.addf("pollen.days_shown (%d) exceeds pollen.forecast_days (%d)", pc.DaysShown, pc.ForecastDays)
	}
	if pc.MinHours <= 0 || pc.MinHours > 24 {
		p.addf("pollen.min_hours = %d, must be between 1 and 24", pc.MinHours)
	}
	p.positiveInt("pollen.points_per_request", pc.PointsPerReq)
	if pc.MaxPayloadBytes <= 0 {
		p.addf("pollen.max_payload_bytes must be positive, got %d", pc.MaxPayloadBytes)
	}
	if len(pc.Species) == 0 {
		p.addf("pollen.species is empty")
	}
	seen := map[string]bool{}
	for i, s := range pc.Species {
		if !PollenSpeciesNames[s.Name] {
			p.addf("pollen.species[%d].name = %q is not a CAMS species", i, s.Name)
		}
		if seen[s.Name] {
			p.addf("pollen.species[%d].name = %q is listed twice", i, s.Name)
		}
		seen[s.Name] = true
		if len(s.Levels) != 2 {
			p.addf("pollen.species[%d].levels has %d entries, want 2 (season start, peak)", i, len(s.Levels))
			continue
		}
		for j, v := range s.Levels {
			if v <= 0 || (j > 0 && v <= s.Levels[j-1]) {
				p.addf("pollen.species[%d].levels = %v, must be positive and strictly ascending", i, s.Levels)
				break
			}
		}
	}
}

// parseClock reads "HH:MM" as an offset from midnight.
func parseClock(s string) (time.Duration, bool) {
	t, err := time.Parse("15:04", s)
	if err != nil || len(s) != 5 {
		return 0, false
	}
	return time.Duration(t.Hour())*time.Hour + time.Duration(t.Minute())*time.Minute, true
}

// RunTimes returns RunAtUTC as sorted offsets from UTC midnight. Validate
// rejects unparseable entries, so none are dropped here in practice.
func (pc Pollen) RunTimes() []time.Duration {
	out := make([]time.Duration, 0, len(pc.RunAtUTC))
	for _, s := range pc.RunAtUTC {
		if d, ok := parseClock(s); ok {
			out = append(out, d)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// validateGeocoder takes http as well as https so a local stub can stand in for
// the upstream in tests; the URL comes from config only, never from a request.
func (c Config) validateGeocoder(p *problems) {
	u, err := url.Parse(c.Geocoder.URL)
	switch {
	case err != nil:
		p.addf("geocoder.url = %q is not a URL: %s", c.Geocoder.URL, parseErrorReason(err))
	case u.Scheme != "http" && u.Scheme != "https":
		p.addf("geocoder.url = %q must use http or https", c.Geocoder.URL)
	case u.Host == "":
		p.addf("geocoder.url = %q must be absolute", c.Geocoder.URL)
	case u.RawQuery != "":
		p.addf("geocoder.url = %q must carry no query string", c.Geocoder.URL)
	}
	p.positive("geocoder.request_timeout", c.Geocoder.RequestTimeout)
	p.positive("geocoder.cache_ttl", c.Geocoder.CacheTTL)
	p.positiveInt("geocoder.cache_max_entries", c.Geocoder.CacheMaxEntries)
	p.positiveFloat("geocoder.upstream_per_second", c.Geocoder.UpstreamPerSecond)
}

// validateEEA runs whether or not the feed is enabled, so a bad setting fails
// at startup rather than when an operator switches it on.
func (c Config) validateEEA(p *problems) {
	for name, raw := range map[string]string{"eea.url": c.EEA.URL, "eea.metadata_url": c.EEA.MetadataURL} {
		u, err := url.Parse(raw)
		if err != nil {
			p.addf("%s = %q is not a URL: %v", name, raw, err)
			continue
		}
		if u.Scheme != "https" {
			p.addf("%s = %q must use https", name, raw)
		}
		if u.Host == "" {
			p.addf("%s = %q must be absolute", name, raw)
		}
	}

	// Empty would mean every candidate URL in the API's response is refused and
	// the official layer silently stays empty, which is how this was found in
	// the first place. Each entry is a bare host: url.Parse of "host:port" reads
	// the host as a scheme, so anything with a scheme or path is a typo.
	if len(c.EEA.FileHosts) == 0 {
		p.addf("eea.file_hosts must name at least one host the parquet files may be downloaded from")
	}
	for _, host := range c.EEA.FileHosts {
		if strings.ContainsAny(host, "/:") {
			p.addf("eea.file_hosts contains %q, which must be a bare host with no scheme, port or path", host)
		}
	}

	if len(c.EEA.Countries) == 0 {
		p.addf("eea.countries must name at least one ISO 3166-1 alpha-2 code")
	}
	for _, code := range c.EEA.Countries {
		if !IsCountryCode(code) {
			p.addf("eea.countries contains %q, which is not an ISO 3166-1 alpha-2 code", code)
		}
	}

	p.positive("eea.request_timeout", c.EEA.RequestTimeout)
	p.positive("eea.poll_interval", c.EEA.PollInterval)
	p.positive("eea.min_poll_interval", c.EEA.MinPollInterval)
	p.positive("eea.metadata_interval", c.EEA.MetadataInterval)

	if c.EEA.PollInterval > 0 && c.EEA.MinPollInterval > 0 && c.EEA.PollInterval < c.EEA.MinPollInterval {
		p.addf("eea.poll_interval (%v) is below eea.min_poll_interval (%v); the agency's own cadence is hourly",
			c.EEA.PollInterval, c.EEA.MinPollInterval)
	}
	if c.EEA.MaxPayloadBytes <= 0 {
		p.addf("eea.max_payload_bytes must be positive, got %d", c.EEA.MaxPayloadBytes)
	}
	if c.EEA.MetadataCache == "" {
		p.addf("eea.metadata_cache must name a directory for the coordinate file")
	}
}

// validateCloudflare runs whether or not the job is enabled, same reasoning
// as validateEEA. It never looks at a token: that credential is env-only and
// is not part of Config at all.
func (c Config) validateCloudflare(p *problems) {
	u, err := url.Parse(c.Cloudflare.URL)
	if err != nil {
		p.addf("cloudflare.url = %q is not a URL: %v", c.Cloudflare.URL, err)
	} else {
		if u.Scheme != "https" {
			p.addf("cloudflare.url = %q must use https", c.Cloudflare.URL)
		}
		if u.Host == "" {
			p.addf("cloudflare.url = %q must be absolute", c.Cloudflare.URL)
		}
	}
	if c.Cloudflare.ZoneID == "" {
		p.addf("cloudflare.zone_id must be set")
	}
	p.positive("cloudflare.request_timeout", c.Cloudflare.RequestTimeout)
	p.positive("cloudflare.poll_interval", c.Cloudflare.PollInterval)
}

// validateSea runs whether or not the import is enabled. Country is spliced
// into the Discodata SQL, so IsCountryCode is also the injection guard.
func (c Config) validateSea(p *problems) {
	u, err := url.Parse(c.Sea.URL)
	if err != nil {
		p.addf("sea.url = %q is not a URL: %v", c.Sea.URL, err)
	} else {
		if u.Scheme != "https" {
			p.addf("sea.url = %q must use https", c.Sea.URL)
		}
		if u.Host == "" {
			p.addf("sea.url = %q must be absolute", c.Sea.URL)
		}
	}
	if !IsCountryCode(c.Sea.Country) {
		p.addf("sea.country = %q must be two uppercase letters", c.Sea.Country)
	}
	p.positive("sea.request_timeout", c.Sea.RequestTimeout)
	p.positive("sea.refresh_interval", c.Sea.RefreshInterval)
	if c.Sea.MaxPayloadBytes <= 0 {
		p.addf("sea.max_payload_bytes must be positive, got %d", c.Sea.MaxPayloadBytes)
	}
	p.positiveInt("sea.max_rows", c.Sea.MaxRows)
	c.validateSeaDatahub(p)
	c.validateSeaRZI(p)
}

// validateSeaRZI runs whether or not the fetcher is enabled. The per-source
// host allow-list lives in internal/upstream/rzi, which checks page_url
// against it when the fetcher is built.
func (c Config) validateSeaRZI(p *problems) {
	r := c.Sea.RZI
	for _, d := range []struct{ key, dir string }{{"inbox_dir", r.InboxDir}, {"outbox_dir", r.OutboxDir}} {
		if !filepath.IsAbs(d.dir) {
			p.addf("sea.rzi.%s = %q must be an absolute path", d.key, d.dir)
		}
	}
	if r.InboxDir == r.OutboxDir {
		p.addf("sea.rzi.inbox_dir and outbox_dir must differ")
	}
	p.within("sea.rzi.in_season_interval", r.InSeasonInterval, time.Minute, 7*24*time.Hour)
	p.within("sea.rzi.off_season_interval", r.OffSeasonInterval, time.Minute, 7*24*time.Hour)
	p.within("sea.rzi.request_timeout", r.RequestTimeout, time.Millisecond, 5*time.Minute)
	if r.MaxFileBytes <= 0 || r.MaxFileBytes > 64<<20 {
		p.addf("sea.rzi.max_file_bytes must be in 1..%d, got %d", 64<<20, r.MaxFileBytes)
	}
	for _, s := range []struct{ key, page string }{{"varna", r.Varna.PageURL}, {"burgas", r.Burgas.PageURL}, {"dobrich", r.Dobrich.PageURL}} {
		u, err := url.Parse(s.page)
		switch {
		case err != nil:
			p.addf("sea.rzi.%s.page_url is not a URL", s.key)
		case u.Scheme != "https" || u.Host == "" || u.User != nil:
			p.addf("sea.rzi.%s.page_url = %q must be an absolute https URL without credentials", s.key, s.page)
		}
	}
}

var sha256Pin = regexp.MustCompile(`^[0-9a-f]{64}$`)

// validateSeaDatahub guards the pinned download. The yearly file is untrusted,
// so the URL, host and pins are all checked at load, not at first use.
func (c Config) validateSeaDatahub(p *problems) {
	d := c.Sea.Datahub
	if len(d.AllowedHosts) == 0 {
		p.addf("sea.datahub.allowed_hosts must name at least one host")
	}
	for _, host := range d.AllowedHosts {
		if host == "" || strings.ContainsAny(host, "/:@?# ") {
			p.addf("sea.datahub.allowed_hosts contains %q, which must be a bare host with no scheme, port or path", host)
		}
	}
	u, err := url.Parse(d.URL)
	switch {
	case err != nil:
		p.addf("sea.datahub.url = %q is not a URL: %v", d.URL, err)
	case u.Scheme != "https":
		p.addf("sea.datahub.url = %q must use https", d.URL)
	case u.Hostname() == "":
		p.addf("sea.datahub.url = %q must be absolute", d.URL)
	default:
		if !slices.Contains(d.AllowedHosts, u.Hostname()) {
			p.addf("sea.datahub.url host %q is not in sea.datahub.allowed_hosts", u.Hostname())
		}
		if !strings.HasSuffix(u.Path, ".xlsx") {
			p.addf("sea.datahub.url path %q must end in .xlsx", u.Path)
		}
	}
	if !sha256Pin.MatchString(d.SHA256) {
		p.addf("sea.datahub.sha256 must be 64 lowercase hex characters")
	}
	if d.Size <= 0 {
		p.addf("sea.datahub.size must be positive, got %d", d.Size)
	}
	p.positive("sea.datahub.request_timeout", d.RequestTimeout)
	if d.MaxDownloadBytes <= 0 {
		p.addf("sea.datahub.max_download_bytes must be positive, got %d", d.MaxDownloadBytes)
	}
	if d.Size > d.MaxDownloadBytes {
		p.addf("sea.datahub.size %d exceeds max_download_bytes %d", d.Size, d.MaxDownloadBytes)
	}
	for name, v := range map[string]float64{"max_disagree": d.MaxDisagree, "min_site_coverage": d.MinSiteCoverage} {
		if !(v > 0 && v <= 1) {
			p.addf("sea.datahub.%s = %v, must be in (0,1]", name, v)
		}
	}
}

func (c Config) validateStoreAndSeries(p *problems) {
	if c.Store.CoverageThreshold < 1 {
		p.addf("store.coverage_threshold = %d, must be at least 1; below that a single sensor would be painted as a whole area", c.Store.CoverageThreshold)
	}
	p.positive("store.freshness_window", c.Store.FreshnessWindow)
	p.positive("store.official_freshness_window", c.Store.OfficialFreshnessWindow)
	// Shorter than the community window would hide official stations sooner than
	// citizen devices, which is backwards: EEA readings arrive already older than
	// freshness_window and the whole point of the key is to admit them.
	if c.Store.OfficialFreshnessWindow < c.Store.FreshnessWindow {
		p.addf("store.official_freshness_window (%v) is shorter than store.freshness_window (%v)",
			c.Store.OfficialFreshnessWindow, c.Store.FreshnessWindow)
	}

	if !canonicalMetrics[c.Series.DefaultMetric] {
		p.addf("series.default_metric = %q is not a canonical metric", c.Series.DefaultMetric)
	}
	p.positive("series.default_window", c.Series.DefaultWindow)
	if len(c.Series.Periods) == 0 {
		p.addf("series.periods is empty")
	}
	seen := map[string]bool{}
	for _, name := range c.Series.PeriodNames {
		if seen[name] {
			p.addf("series.periods has a duplicate entry named %q", name)
		}
		seen[name] = true
		pd := c.Series.Periods[name]
		if name == "" {
			p.addf("series.periods has an entry with an empty name")
		}
		p.positive(fmt.Sprintf("series.periods[%s].window", name), pd.Window)
		p.positive(fmt.Sprintf("series.periods[%s].bucket", name), pd.Bucket)
		p.positive(fmt.Sprintf("series.periods[%s].max_age", name), pd.MaxAge)
		// A bucket at least as wide as the window collapses the chart to a
		// single point, which renders as an empty plot rather than an error.
		if pd.Bucket > 0 && pd.Window > 0 && pd.Bucket >= pd.Window {
			p.addf("series.periods[%s].bucket (%v) is not smaller than its window (%v)", name, pd.Bucket, pd.Window)
		}
		// An hourly period reads the hourly rollup, so a sub-hour bucket cannot
		// add resolution — it only splits one row per hour across empty buckets.
		if pd.Hourly && pd.Bucket > 0 && pd.Bucket < time.Hour {
			p.addf("series.periods[%s].bucket (%v) is under an hour but hourly is true", name, pd.Bucket)
		}
	}
	// The snapshot serves the default window without touching the database, so
	// the default window must equal the window api.parsePeriod derives from one
	// of the configured periods. If it does not, the snapshot answers a question
	// no period asks.
	matched := false
	for _, pd := range c.Series.Periods {
		if pd.Window == c.Series.DefaultWindow {
			matched = true
			break
		}
	}
	if !matched && len(c.Series.Periods) > 0 {
		p.addf("series.default_window (%v) matches no entry in series.periods", c.Series.DefaultWindow)
	}
}

func (c Config) validateQuality(p *problems) {
	q := c.Quality
	if q.MinNeighbours < 1 {
		p.addf("quality.min_neighbours = %d, must be at least 1", q.MinNeighbours)
	}
	p.positiveFloat("quality.mad_scale", q.MADScale)
	p.positiveFloat("quality.mad_threshold", q.MADThreshold)
	p.positiveFloat("quality.neighbour_radius_metres", q.NeighbourRadiusMetres)
	p.positiveFloat("quality.earth_radius_metres", q.EarthRadiusMetres)
	if q.HistoryDepth < 1 {
		p.addf("quality.history_depth = %d, must be at least 1", q.HistoryDepth)
	}
	// Zero tolerance would silently turn the frozen-temperature rule back into
	// an exact-repeat check; a zero window would seed nothing.
	p.positiveFloat("quality.temperature_frozen_tolerance", q.TemperatureFrozenTolerance)
	p.positive("quality.history_seed_window", q.HistorySeedWindow)
	// Both PM guards must be positive: a zero ratio or a zero absolute floor
	// turns "flag only what is both relatively and absolutely extreme" into
	// "flag every reading above the median", which discards the point-source
	// spikes that are the signal PM monitoring exists for.
	p.positiveFloat("quality.pm_ratio_threshold", q.PMRatioThreshold)
	p.positiveFloat("quality.pm_absolute_threshold", q.PMAbsoluteThreshold)
	// A zero or negative floor lets an unusually tight neighbourhood (MAD near
	// zero) flag ordinary variation as an outlier.
	for _, metric := range []string{"temperature", "humidity", "pressure"} {
		p.positiveFloat("quality.smooth_field_floors."+metric, q.SmoothFieldFloors[metric])
	}
	for metric, limit := range q.LoneCaps {
		if !canonicalMetrics[metric] {
			p.addf("quality.lone_caps has unknown metric %q", metric)
			continue
		}
		p.positiveFloat("quality.lone_caps."+metric, limit)
	}
	for metric := range canonicalMetrics {
		rng, ok := q.Ranges[metric]
		if !ok {
			p.addf("quality.ranges has no entry for %q; its readings would never be plausibility-checked", metric)
			continue
		}
		if rng.Max <= rng.Min {
			p.addf("quality.ranges.%s: max (%v) must exceed min (%v)", metric, rng.Max, rng.Min)
		}
	}
	// A sentinel equal to its range ceiling makes the flag depend on check
	// order. See internal/quality/README.md.
	for _, metric := range []string{"P1", "P2"} {
		s := q.ClampSentinels[metric]
		p.positiveFloat("quality.clamp_sentinels."+metric, s)
		if rng, ok := q.Ranges[metric]; ok && s == rng.Max {
			p.addf("quality.clamp_sentinels.%s = %v equals quality.ranges.%s.max; the sentinel must sit outside the range or strictly inside it", metric, s, metric)
		}
	}
	p.positive("quality.faulty_window", c.Store.Faulty.Window)
	if sh := c.Store.Faulty.Share; sh <= 0 || sh > 1 {
		p.addf("quality.faulty_share = %v, must be in (0, 1]", sh)
	}
	p.positiveInt("quality.faulty_min_readings", c.Store.Faulty.MinReadings)
	f := c.Backfill.HighRejectionFraction
	if f <= 0 || f > 1 {
		p.addf("backfill.high_rejection_fraction = %v, must be in (0, 1]", f)
	}
}

func (c Config) validateFrontend(p *problems) {
	for path, colour := range map[string]string{
		"frontend.no_data_colour":       c.Frontend.NoDataColour,
		"frontend.unscaled_colour":      c.Frontend.UnscaledColour,
		"frontend.marker_stroke_colour": c.Frontend.MarkerStrokeColour,
		"frontend.marker_label_colour":  c.Frontend.MarkerLabelColour,
		"frontend.empty_basemap_colour": c.Frontend.EmptyBasemapColour,
		"frontend.chart_line_colour":    c.Frontend.ChartLineColour,
		"frontend.chart_compare_colour": c.Frontend.ChartCompareColour,
	} {
		if !colourPattern.MatchString(colour) {
			p.addf("%s = %q, must be a six-digit hex colour such as #9ca3af", path, colour)
		}
	}
	// Entry by entry: an invalid colour reaching a canvas stroke is not an error
	// but a line the browser silently declines to draw.
	for i, colour := range strings.Split(c.Frontend.ChartSeriesColours, ",") {
		colour = strings.TrimSpace(colour)
		if !colourPattern.MatchString(colour) {
			p.addf("frontend.chart_series_colours[%d] = %q, must be a six-digit hex colour such as #9ca3af", i, colour)
		}
	}
	// Positional, one per compared sensor; the frontend reads them by slot.
	compareColours := strings.Split(c.Frontend.ChartCompareColours, ",")
	if len(compareColours) != 4 {
		p.addf("frontend.chart_compare_colours has %d entries, want 4", len(compareColours))
	}
	for i, colour := range compareColours {
		colour = strings.TrimSpace(colour)
		if !colourPattern.MatchString(colour) {
			p.addf("frontend.chart_compare_colours[%d] = %q, must be a six-digit hex colour such as #9ca3af", i, colour)
		}
	}
	// Positional, one per bathing class; the frontend reads them by index.
	seaColours := strings.Split(c.Frontend.SeaClassColours, ",")
	if len(seaColours) != 5 {
		p.addf("frontend.sea_class_colours has %d entries, want 5 (excellent, good, sufficient, poor, not classified)", len(seaColours))
	}
	for i, colour := range seaColours {
		if !colourPattern.MatchString(strings.TrimSpace(colour)) {
			p.addf("frontend.sea_class_colours[%d] = %q, must be a six-digit hex colour such as #9ca3af", i, colour)
		}
	}
	for path, zoom := range map[string]int{
		"frontend.zoom_city":    c.Frontend.ZoomCity,
		"frontend.zoom_sensor":  c.Frontend.ZoomSensor,
		"frontend.default_zoom": c.Frontend.DefaultZoom,
	} {
		if zoom < 0 || zoom > 24 {
			p.addf("%s = %d, must be between 0 and 24", path, zoom)
		}
	}
	// The fallback view is shown to a visitor the service knows nothing about,
	// so an off-globe coordinate would be a blank map with no error anywhere.
	if lon := c.Frontend.DefaultLon; lon < -180 || lon > 180 {
		p.addf("frontend.default_lon = %v, must be between -180 and 180", lon)
	}
	if lat := c.Frontend.DefaultLat; lat < -90 || lat > 90 {
		p.addf("frontend.default_lat = %v, must be between -90 and 90", lat)
	}
	// Fully opaque hexes hide the basemap the visitor navigates by; fully
	// transparent ones are a layer that fetches data and draws nothing, which
	// looks like a broken map rather than a configured one.
	if o := c.Frontend.HexOpacity; o <= 0 || o > 1 {
		p.addf("frontend.hex_opacity = %v, must be in (0, 1]", o)
	}
	if c.Frontend.ZoomCity >= c.Frontend.ZoomSensor {
		p.addf("frontend.zoom_city (%d) must be below frontend.zoom_sensor (%d); the tiers are country, then city, then sensor", c.Frontend.ZoomCity, c.Frontend.ZoomSensor)
	}
}

// validateTiles checks the two couplings the self-hosted basemap depends on.
// Both fail silently at runtime — a blank map and no server-side error — so
// both fail loudly at startup instead.
func (c Config) validateTiles(p *problems) {
	set := map[string]string{
		"tiles.addr":       c.Tiles.Addr,
		"tiles.dir":        c.Tiles.Dir,
		"tiles.public_url": c.Tiles.PublicURL,
		"tiles.archive":    c.Tiles.Archive,
	}
	var empty, filled []string
	for path, v := range set {
		if v == "" {
			empty = append(empty, path)
		} else {
			filled = append(filled, path)
		}
	}
	// Checked before the all-or-nothing gate below, and outside it: the origins
	// are optional, so a list on its own is not a half-configured basemap — but
	// a malformed entry in one is still worth refusing at startup rather than
	// letting it sit in the allowlist matching nothing.
	validateOriginSchemes(p, "tiles.allowed_origin_schemes", "tiles.allowed_origins",
		c.Tiles.AllowedOriginSchemes)
	validateOrigins(p, "tiles.allowed_origins", "tiles.allowed_origin_schemes",
		c.Tiles.AllowedOrigins, c.Tiles.AllowedOriginSchemes)

	if len(filled) == 0 {
		// No basemap configured. Legal: the map renders markers over
		// frontend.empty_basemap_colour, and local development needs neither a
		// vendor account nor a 300 MB file.
		return
	}
	if len(empty) > 0 {
		sort.Strings(empty)
		p.addf("tiles.* is all-or-nothing; %s is set but %s is empty",
			strings.Join(sorted(filled), ", "), strings.Join(empty, ", "))
		return
	}

	if len(c.Tiles.Addr) > maxHostLength || !hostPattern.MatchString(c.Tiles.Addr) {
		p.addf("tiles.addr = %q, must be host:port", c.Tiles.Addr)
	}
	// A third listener that shares an address with either of the other two is
	// the "three listeners simplified back to two" mistake, in configuration.
	if sameListenAddr(c.Tiles.Addr, c.Listen.Addr) {
		p.addf("tiles.addr and listen.addr are both %q; the tiles listener must be separate", c.Tiles.Addr)
	}
	if sameListenAddr(c.Tiles.Addr, c.Listen.MetricsAddr) {
		p.addf("tiles.addr and listen.metrics_addr are both %q; the tiles listener must be separate", c.Tiles.Addr)
	}

	// A plain filename inside tiles.dir, nothing else. This is defence in depth
	// and a clearer error, not the primary control: internal/tiles reads through
	// os.DirFS, which already makes an escape from tiles.dir structurally
	// impossible. What this buys is that a name with a path in it fails here,
	// at startup, instead of passing the handler's existence check and then
	// being refused by its allowlist at request time — which is a blank map.
	if strings.ContainsAny(c.Tiles.Archive, `/\`) || c.Tiles.Archive == "." || c.Tiles.Archive == ".." {
		p.addf("tiles.archive = %q must be a plain filename inside tiles.dir, with no path separator", c.Tiles.Archive)
	}

	u, err := url.Parse(c.Tiles.PublicURL)
	switch {
	case err != nil:
		p.addf("tiles.public_url is not a URL: %s", parseErrorReason(err))
	case u.Scheme != "http" && u.Scheme != "https":
		p.addf("tiles.public_url must use http or https")
	case u.User != nil:
		// Userinfo would put a credential in a URL the browser fetches, and the
		// host below is concatenated into a CSP header.
		p.addf("tiles.public_url must not contain userinfo")
	case len(u.Host) > maxHostLength:
		p.addf("tiles.public_url host is %d bytes, must be at most %d", len(u.Host), maxHostLength)
	case !hostPattern.MatchString(u.Host):
		p.addf("tiles.public_url host = %q is not a valid hostname", u.Host)
	case u.Path != "" && u.Path != "/":
		// StyleURL only trims a trailing slash, so a path here produces
		// ".../basemap/style.json" — two segments, which the handler's allowlist
		// 404s. The CSP coupling below would still pass, because it matches on
		// the host: the map goes blank and every check that exists to catch that
		// says nothing. This is an origin, not a URL prefix.
		p.addf("tiles.public_url = %q must be an origin with no path; the tiles listener serves style.json, glyphs/ and the archive at its root", c.Tiles.PublicURL)
	case u.RawQuery != "":
		// The deleted basemap.style_url carried "?key=..."; a query here is the
		// vendor shape returning, and it would be concatenated into every
		// derived URL where nothing consumes it.
		p.addf("tiles.public_url = %q must not contain a query string", c.Tiles.PublicURL)
	case u.Fragment != "":
		p.addf("tiles.public_url = %q must not contain a fragment", c.Tiles.PublicURL)
	default:
		// MapLibre fetches the style, the glyphs and the .pmtiles ranges over
		// fetch/XHR. A connect-src that omits this host fails closed: a blank
		// map, and nothing anywhere on the server to say why.
		//
		// This must be an exact match against whitespace-separated connect-src
		// tokens, not a substring test: strings.Contains("not-tiles.kanarche.eu",
		// "tiles.kanarche.eu") is true, which would let a CSP that allows a
		// *different* origin satisfy the check for this one.
		//
		// The cost of exactness is that a wildcard source such as
		// "https://*.kanarche.eu" is not recognised, even though a browser would
		// honour it and the map would work. That is accepted rather than fixed:
		// matching wildcards means reimplementing CSP source-expression matching
		// here, and getting that subtly wrong turns a check that catches a real
		// misconfiguration into one that waves it through. So the message below
		// says what this check wants — the host, written literally — instead of
		// telling the operator their CSP is broken, which for a wildcard it is
		// not.
		origin := u.Scheme + "://" + u.Host
		found := false
		for _, tok := range strings.Fields(connectSrc(c.Listen.CSP)) {
			if tok == origin || tok == u.Host {
				found = true
				break
			}
		}
		if !found {
			p.addf("listen.csp's connect-src must list %q literally (as %q or %q); wildcard sources are not recognised here even though browsers honour them, so widen the CSP or add the exact host", u.Host, origin, u.Host)
		}
	}
}

// schemePattern is RFC 3986's scheme production, lowercased. A scheme is
// written on its own here — "od", never "od://" — so anything carrying a colon
// or a slash is a misunderstanding of the key rather than an unusual scheme.
var schemePattern = regexp.MustCompile(`^[a-z][a-z0-9+.-]*$`)

// validateOriginSchemes checks the schemes an operator has declared beyond http
// and https, for the allowed-origins list named by originsKey.
//
// The declaration does not admit a scheme's origins wholesale: it only lets an
// origin using that scheme be NAMED in the list, which is still matched byte
// for byte with no wildcards. Declaring "od" permits "od://app" to be listed;
// it does not permit "od://anything-else". The key exists so that the unusual
// thing is stated by an operator rather than inferred from a typo — see
// validateOrigins, where http and https are the whole default set precisely so
// that "htp://x" is caught instead of quietly matching nothing forever.
func validateOriginSchemes(p *problems, key, originsKey string, schemes []string) {
	for _, s := range schemes {
		switch {
		case s == "":
			p.addf("%s contains an empty entry; remove it or name a scheme", key)
		case !schemePattern.MatchString(s):
			p.addf("%s contains %q; name a scheme alone and in lower case, as %q would be written in %s without the %q",
				key, s, s, originsKey, "://")
		}
	}
}

// validateOrigins checks each extra origin allowed to read a surface
// cross-origin. extraSchemes are the schemes declared acceptable beyond http
// and https, already checked by validateOriginSchemes.
//
// The handler compares these to the browser's Origin header byte for byte, so
// every one of the shapes refused below — a trailing slash, a path, a wildcard
// — produces an entry that can never match anything. That failure is silent and
// looks exactly like the bug it was meant to fix: the other host still cannot
// read the surface, and nothing on either side says why. Refusing at startup,
// by value, is the only place it is visible.
func validateOrigins(p *problems, key, schemesKey string, origins, extraSchemes []string) {
	allowed := map[string]bool{"http": true, "https": true}
	for _, s := range extraSchemes {
		allowed[s] = true
	}
	for _, o := range origins {
		if o == "" {
			p.addf("%s contains an empty entry; remove it or name an origin", key)
			continue
		}
		// Named ahead of the parse because "*" parses cleanly as a path and
		// would otherwise be reported as the wrong problem entirely.
		if strings.Contains(o, "*") {
			p.addf("%s contains %q; wildcards are not matched, name each origin in full", key, o)
			continue
		}
		u, err := url.Parse(o)
		switch {
		case err != nil:
			p.addf("%s contains %q, which is not a URL: %s", key, o, parseErrorReason(err))
		case !allowed[u.Scheme]:
			// The scheme is named back rather than just "must be http or
			// https", because the fix for a deliberate od:// entry is to
			// declare it, not to rewrite it as http.
			p.addf("%s contains %q, whose scheme %q is not one of %s; use http or https, or declare the scheme in %s",
				key, o, u.Scheme, strings.Join(sorted(keysOf(allowed)), ", "), schemesKey)
		case u.User != nil:
			p.addf("%s contains %q; an origin must not contain userinfo", key, o)
		case u.Host == "":
			p.addf("%s contains %q, which names no host", key, o)
		case len(u.Host) > maxHostLength:
			p.addf("%s contains %q, whose host is %d bytes, must be at most %d", key, o, len(u.Host), maxHostLength)
		case !hostPattern.MatchString(u.Host):
			p.addf("%s contains %q, whose host is not a valid hostname", key, o)
		case u.Path != "":
			// Covers the trailing slash too: url.Parse gives "https://x/" a
			// Path of "/". A browser's Origin header never carries either, so
			// both are entries that match nothing.
			p.addf("%s contains %q; an origin is scheme and host only, with no path or trailing slash", key, o)
		case u.RawQuery != "" || u.Fragment != "":
			p.addf("%s contains %q; an origin must not carry a query or fragment", key, o)
		}
	}
}

// keysOf returns a set's members, unordered; pair it with sorted before showing
// them to anyone.
func keysOf(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	return out
}

// sorted returns a sorted copy, so a problem message reads the same on every
// run. Ranging a map is deliberately unordered in Go.
func sorted(in []string) []string {
	out := append([]string(nil), in...)
	sort.Strings(out)
	return out
}

// connectSrc extracts the connect-src directive from a CSP, or default-src when
// connect-src is absent — the fallback the browser itself applies.
func connectSrc(csp string) string {
	var fallback string
	for _, directive := range strings.Split(csp, ";") {
		directive = strings.TrimSpace(directive)
		if name, rest, ok := strings.Cut(directive, " "); ok {
			switch name {
			case "connect-src":
				return rest
			case "default-src":
				fallback = rest
			}
		}
	}
	return fallback
}

// sameListenAddr reports whether two validated host:port strings would bind the
// same socket. String equality misses 0.0.0.0 covering a specific address and
// localhost naming 127.0.0.1, both of which put two listeners on one port.
func sameListenAddr(a, b string) bool {
	ha, pa := splitListenAddr(a)
	hb, pb := splitListenAddr(b)
	if pa != pb {
		return false
	}
	if ha == hb {
		return true
	}
	if ha == "0.0.0.0" || hb == "0.0.0.0" {
		return true
	}
	return loopbackHost(ha) && loopbackHost(hb)
}

func splitListenAddr(addr string) (host, port string) {
	if i := strings.LastIndex(addr, ":"); i >= 0 {
		return addr[:i], addr[i+1:]
	}
	return addr, ""
}

func loopbackHost(h string) bool { return h == "localhost" || h == "127.0.0.1" }

// validateSocial accepts empty or an https URL with a host and no userinfo; the value lands in an href.
func (c Config) validateSocial(p *problems) {
	// A slice, not a map: problems are reported in a fixed order.
	for _, e := range []struct{ key, v string }{
		{"social.facebook_url", c.Social.FacebookURL},
		{"social.linkedin_url", c.Social.LinkedInURL},
	} {
		if e.v == "" {
			continue
		}
		u, err := url.Parse(e.v)
		if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
			p.addf("%s must be empty or an https URL without credentials", e.key)
		}
	}

}

// validateFeedback accepts empty or a bare https URL. The value lands in an
// href and the renderer appends ?lang= itself, so a query or fragment here
// would produce a malformed link.
func (c Config) validateFeedback(p *problems) {
	v := c.Feedback.URL
	if v == "" {
		return
	}
	u, err := url.Parse(v)
	if err != nil || strings.ContainsAny(v, " \t\r\n") || u.Scheme != "https" || u.Host == "" ||
		u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		p.addf("feedback.url must be empty or an https URL without credentials, query or fragment")
	}
}
