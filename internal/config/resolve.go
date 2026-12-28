package config

import (
	"maps"
	"slices"
	"strings"
	"time"
)

// Config is the resolved configuration: value types, no pointers, no defaults.
// Every field is guaranteed set, because readRaw refuses to return a schema with
// a nil leaf. That guarantee is why resolve can dereference freely and why the
// consuming packages never see an Option or a nil check.
type Config struct {
	Listen     Listen
	Timeouts   Timeouts
	Database   Database
	RateLimit  RateLimit
	Cache      Cache
	Upstream   Upstream
	Wind       Wind
	Pollen     Pollen
	UV         UV
	MeteoAlarm MeteoAlarm
	Fires      Fires
	EEA        EEA
	Cloudflare Cloudflare
	Sea        Sea
	Geocoder   Geocoder
	Store      Store
	Series     Series
	Quality    Quality
	Backfill   Backfill
	Frontend   Frontend
	Tiles      Tiles
	I18n       I18n
	DesignKit  DesignKit

	// offline is set by LoadFileOffline: no database credential is required.
	offline  bool
	Social   Social
	Feedback Feedback
}

type Listen struct {
	Addr              string
	MetricsAddr       string
	BaseURL           string
	MaxConns          int32
	TrustedProxyCIDRs []string
	CSP               string
	PermissionsPolicy string

	// AllowedOrigins are the origins, besides BaseURL, permitted to read the
	// JSON API cross-origin. Empty is the shipped setting. Separate from
	// Tiles.AllowedOrigins on purpose: an origin trusted to draw the basemap is
	// not automatically one trusted to read the data behind it, and a single
	// list would make widening one silently widen the other.
	AllowedOrigins []string
	// AllowedOriginSchemes are the URL schemes, beyond http and https, that
	// AllowedOrigins entries may use — "od" for a desktop design tool serving
	// its preview from od://app, say. Naming the scheme does not admit every
	// origin using it; the list is still matched byte for byte.
	AllowedOriginSchemes []string

	// AllowLoopbackOrigins lets any http origin on this machine read the JSON
	// API cross-origin, alongside BaseURL. Separate from the tiles switch of
	// the same name because the two surfaces are not the same risk: the tiles
	// listener holds nothing, while this one carries the rate limiters and the
	// edge-cached overview. Widening the basemap should not silently widen the
	// data API.
	AllowLoopbackOrigins bool
}

type Timeouts struct {
	ReadHeader    time.Duration
	Read          time.Duration
	Write         time.Duration
	Idle          time.Duration
	ShutdownGrace time.Duration
}

type Database struct {
	// URL is env-only (KANARCHE_DATABASE_URL). It is a credential, and the config
	// file is committed.
	URL               string
	APIConns          int32
	CollectorConns    int32
	MaxInflight       int32
	StatementTimeouts StatementTimeouts
}

type StatementTimeouts struct {
	Default  time.Duration
	Assign   time.Duration
	Operator time.Duration
	Series   time.Duration
}

type RateLimit struct {
	API        Bucket
	Pages      Bucket
	Series     SeriesBucket
	Geocode    Bucket
	Alerts     Bucket
	Enumerate  Enumerate
	ShardCount int
}

// Bucket carries no RetryAfter: a rate-limited client's Retry-After is computed
// from its own token deficit, never configured. See rawBucket.
type Bucket struct {
	PerSecond     float64
	Burst         float64
	TTL           time.Duration
	EvictInterval time.Duration
}

// SeriesBucket is the series bucket plus the admission-pressure hint. RetryAfter
// here is the 503 Retry-After of internal/api/series.go's admitQuery, not a
// rate-limit value; embedding Bucket keeps ratelimit.New's argument the plain
// bucket, so the two cannot be confused at a call site.
type SeriesBucket struct {
	Bucket
	RetryAfter time.Duration
}

type Enumerate struct {
	AreasPerWindow   int
	SensorsPerWindow int
	Window           time.Duration
	RetryAfter       time.Duration
}

type Cache struct {
	DataMaxAge   time.Duration
	ScalesMaxAge time.Duration
}

type Upstream struct {
	URL string
	// UserAgent identifies the collector to the upstream; derived from Listen.BaseURL.
	UserAgent string
	// Countries is the ISO 3166-1 alpha-2 allow list. One list, two
	// enforcement points: it builds the upstream fetch filter and it scopes
	// the boundaries area.FilterByBoundary tests against.
	Countries       []string
	RequestTimeout  time.Duration
	PollInterval    time.Duration
	MinPollInterval time.Duration
	MaxPayloadBytes int64
}

// Wind configures the forecast overlay. Enabled false means the routes and the
// collector loop are never constructed. See docs/wind-overlay.md.
type Wind struct {
	Enabled bool
	URL     string
	// UserAgent is derived from Listen.BaseURL.
	UserAgent string
	// Model and ResolutionDeg are shown to the user, not just used to build
	// the request: the overlay names the model it is upsampling from.
	Model           string
	ResolutionDeg   float64
	RequestTimeout  time.Duration
	PollInterval    time.Duration
	ForecastHours   int
	PointsPerReq    int
	MaxPayloadBytes int64
	Retention       time.Duration
}

// UV configures the UV index forecast, kept in memory.
type UV struct {
	Enabled bool
	URL     string
	// UserAgent is derived from Listen.BaseURL.
	UserAgent       string
	PollInterval    time.Duration
	RetryInterval   time.Duration
	StaleAfter      time.Duration
	RequestTimeout  time.Duration
	PointsPerReq    int
	MaxPayloadBytes int64
}

// MeteoAlarm configures the weather warnings, kept in memory.
type MeteoAlarm struct {
	Enabled bool
	URL     string
	// UserAgent is derived from Listen.BaseURL.
	UserAgent       string
	PollInterval    time.Duration
	RetryInterval   time.Duration
	StaleAfter      time.Duration
	MaxAge          time.Duration
	RequestTimeout  time.Duration
	MaxPayloadBytes int64
}

// Fires configures the satellite heat detections, kept in memory.
type Fires struct {
	Enabled bool
	// URLs maps a satellite name to its CSV file.
	URLs map[string]string
	// UserAgent is derived from Listen.BaseURL.
	UserAgent       string
	PollInterval    time.Duration
	RetryInterval   time.Duration
	StaleAfter      time.Duration
	MaxAge          time.Duration
	RequestTimeout  time.Duration
	MaxPayloadBytes int64
}

// Pollen configures the CAMS pollen forecast collector and table.
type Pollen struct {
	Enabled bool
	URL     string
	// UserAgent is derived from Listen.BaseURL.
	UserAgent string
	Domain    string
	// Country is the area.country_code whose extent the lattice covers.
	Country         string
	LatticeDeg      float64
	LatticeMarginKm float64
	// CellReachKm bounds the nearest-cell fallback for areas with no cell inside.
	CellReachKm float64
	// RunAtUTC are "HH:MM" times of day the collector fetches.
	RunAtUTC        []string
	StaleAfter      time.Duration
	PastDays        int
	ForecastDays    int
	DaysShown       int
	MinHours        int
	RequestTimeout  time.Duration
	PointsPerReq    int
	MaxPayloadBytes int64
	// Species in display order.
	Species []PollenSpecies
}

// PollenSpecies holds the lower bounds of low, moderate, high and very high
// in grains/m3.
type PollenSpecies struct {
	Name   string
	Levels []float64
}

// EEA configures the official-station feed. See internal/upstream/eea/README.md.
type EEA struct {
	Enabled bool
	// UserAgent is derived from Listen.BaseURL.
	UserAgent string
	// URL is the download API base; MetadataURL is a different host on a much
	// longer refresh cycle.
	URL           string
	MetadataURL   string
	MetadataCache string
	// FileHosts are the hosts a parquet download may come from. /ParquetFile/urls
	// answers with blob-storage URLs on a different host than URL, so the
	// allowlist cannot be derived from URL; it is configured instead, so a
	// compromised response still cannot steer a fetch at an arbitrary host.
	FileHosts        []string
	Countries        []string
	RequestTimeout   time.Duration
	PollInterval     time.Duration
	MinPollInterval  time.Duration
	MetadataInterval time.Duration
	MaxPayloadBytes  int64
}

// Cloudflare configures the visitor_daily job. See
// internal/upstream/cloudflare/README.md. ZoneID is not secret (the zone is
// public knowledge once the domain resolves), so it lives here; the API
// token is env-only (KANARCHE_CF_ANALYTICS_TOKEN) and is not a field of this
// struct at all.
type Cloudflare struct {
	Enabled        bool
	URL            string
	ZoneID         string
	RequestTimeout time.Duration
	PollInterval   time.Duration
}

// Sea configures the EEA bathing-water import. See internal/upstream/bathing/README.md.
type Sea struct {
	Enabled bool
	// URL is the Discodata SQL endpoint; Country is the only value interpolated into its queries.
	URL     string
	Country string
	// UserAgent is derived from Listen.BaseURL.
	UserAgent       string
	RequestTimeout  time.Duration
	RefreshInterval time.Duration
	MaxPayloadBytes int64
	// MaxRows is the nrOfHits page size; a page that comes back full is treated as truncated.
	MaxRows int
	Datahub SeaDatahub
	RZI     SeaRZI
}

// SeaRZI configures the RZI document fetcher. The host allow-list per source
// is code, not config. PageURL only picks the page on an allowed host.
type SeaRZI struct {
	Enabled           bool
	InboxDir          string
	OutboxDir         string
	InSeasonInterval  time.Duration
	OffSeasonInterval time.Duration
	MaxFileBytes      int64
	RequestTimeout    time.Duration
	Varna             SeaRZISource
	Burgas            SeaRZISource
	Dobrich           SeaRZISource
}

type SeaRZISource struct {
	PageURL string
}

// SeaDatahub pins the yearly EEA Excel release. SHA256 and Size are the pins:
// a different file is a deliberate config change.
type SeaDatahub struct {
	URL              string
	SHA256           string
	Size             int64
	AllowedHosts     []string
	RequestTimeout   time.Duration
	MaxDownloadBytes int64
	// Merge guard thresholds, ratios in (0,1].
	MaxDisagree     float64
	MinSiteCoverage float64
}

// Geocoder configures the address-search proxy. See internal/geocode.
type Geocoder struct {
	URL string
	// UserAgent is derived from Listen.BaseURL; Nominatim's policy requires an
	// identifying one.
	UserAgent      string
	RequestTimeout time.Duration
	CacheTTL       time.Duration
	// CacheMaxEntries bounds the LRU; the oldest-used entry is dropped first.
	CacheMaxEntries int
	// UpstreamPerSecond is the global rate to the upstream, across all visitors.
	UpstreamPerSecond float64
}

type Store struct {
	CoverageThreshold int
	FreshnessWindow   time.Duration
	// OfficialFreshnessWindow is FreshnessWindow for EEA stations. Their
	// readings are hourly means stamped at the start of the hour and published
	// about an hour after it closes, so an official reading is already older
	// than FreshnessWindow when it arrives and the layer never shows at all.
	OfficialFreshnessWindow time.Duration
	// Faulty is read from the quality block; the store applies it.
	Faulty Faulty
}

// Faulty: a sensor is faulty for a metric when at least Share of its readings
// over Window were unusable and it had at least MinReadings of them.
type Faulty struct {
	Window      time.Duration
	Share       float64
	MinReadings int
}

type Series struct {
	DefaultMetric string
	DefaultWindow time.Duration
	Periods       map[string]Period
	// PeriodNames preserves file order, which is the order the UI offers them in.
	PeriodNames []string
}

// Hourly picks the table, Bucket picks the resolution; they are independent.
// Sensors report asynchronously at second resolution, so a series that does not
// bucket returns one point per sensor per report rather than one point per
// instant in time.
type Period struct {
	Window time.Duration
	Hourly bool
	Bucket time.Duration
	MaxAge time.Duration
}

type Quality struct {
	MinNeighbours         int
	MADScale              float64
	MADThreshold          float64
	NeighbourRadiusMetres float64
	EarthRadiusMetres     float64
	HistoryDepth          int
	// TemperatureFrozenTolerance is the largest spread (degrees C) across the
	// history window still treated as a frozen temperature.
	TemperatureFrozenTolerance float64
	// HistorySeedWindow bounds how far back startup reads to seed the stuck history.
	HistorySeedWindow time.Duration
	// PMRatioThreshold and PMAbsoluteThreshold are the PM guard: a reading must
	// exceed BOTH — many times the neighbourhood median AND high in absolute
	// terms — before it is called an outlier.
	PMRatioThreshold    float64
	PMAbsoluteThreshold float64
	// SmoothFieldFloors is keyed by canonical metric name and holds only the
	// metrics that vary smoothly across space. Membership is meaningful: a
	// metric absent from this map has no spatial expectation at all.
	SmoothFieldFloors map[string]float64
	// LoneCaps maps a metric to the value above which a reading with too few
	// neighbours is out_of_range. Empty or nil means no cap.
	LoneCaps map[string]float64
	// Ranges is keyed by canonical metric name.
	Ranges map[string]Range
	// ClampSentinels is keyed by canonical metric name. Membership is
	// meaningful: a metric absent from it is never clamp-checked.
	ClampSentinels map[string]float64
}

type Range struct {
	Min float64
	Max float64
}

type Backfill struct {
	HighRejectionFraction float64
}

type Frontend struct {
	NoDataColour       string
	UnscaledColour     string
	MarkerStrokeColour string
	MarkerLabelColour  string
	EmptyBasemapColour string
	HexOpacity         float64
	ChartLineColour    string
	ChartCompareColour string
	// The third line onwards, comma-separated: the panel draws as many metrics
	// as the reader ticks, and the two above only name two of them.
	ChartSeriesColours string
	// Positional, one per compared sensor; slot 0 is the open one.
	ChartCompareColours string
	// Bathing-water markers: excellent, good, sufficient, poor, not classified.
	SeaClassColours string
	ZoomCity        int
	ZoomSensor      int
	// The national fallback view: roughly Bulgaria's centre, at a zoom that
	// fits the country. Used for the home page's map and for a visitor whose
	// location cannot be determined (internal/api/locate.go).
	DefaultZoom int
	DefaultLon  float64
	DefaultLat  float64
}

// Tiles configures the self-hosted basemap listener. All four keys or none:
// a partial setting starts a server whose map fetches from nowhere and says
// nothing about it. Validate enforces that.
type Tiles struct {
	// Addr is the third listener's address. It serves static files only — no
	// pool, no snapshot, no limiter — which is what makes it safe to expose
	// directly while the application port accepts only Cloudflare's ranges.
	Addr string
	// Dir holds the PMTiles archive, style.json and glyphs/.
	Dir string
	// PublicURL is what the browser is told to fetch. One home for it: it
	// produces both the style URL handed to the map island and the origin the
	// CSP must allow, and two copies is how those two drift apart.
	PublicURL string
	// Archive is the PMTiles filename inside Dir, and the only archive name the
	// handler will serve. Configurable rather than compiled in because
	// docs/tiles.md has the operator generate a dated name
	// (bulgaria-20260815.pmtiles) and write it into style.json: a fixed name
	// meant that style referenced a file the handler 404s, and it also made the
	// year-long immutable Cache-Control a lie, since a regenerated basemap would
	// reuse the URL a visitor already has cached. Validate requires a plain
	// filename.
	Archive string
	// AllowedOrigins are the origins, besides listen.base_url, permitted to
	// read the basemap cross-origin. Empty is the shipped setting and means
	// the site alone. Additive rather than a replacement, and deliberately
	// outside the all-or-nothing rule above: it is optional, so an empty list
	// must not read as a half-configured tiles block.
	AllowedOrigins []string
	// AllowedOriginSchemes are the URL schemes, beyond http and https, that
	// AllowedOrigins entries may use. A desktop design tool that serves its
	// preview from a registered scheme — od://app — has a real, specific origin
	// that is neither loopback nor https, and this is how it gets named without
	// weakening the check that catches a mistyped https.
	AllowedOriginSchemes []string
	// AllowLoopbackOrigins additionally permits any http origin on this
	// machine — 127.0.0.0/8, ::1 or localhost, on any port. It exists for
	// design-preview hosts, which bind an ephemeral port and so cannot be named
	// in AllowedOrigins: the port changes on every launch, and the handler
	// matches that list byte for byte. A separate switch rather than a wildcard
	// entry, so the no-wildcards rule the list depends on stays intact.
	AllowLoopbackOrigins bool
}

// I18n points at operator-supplied message overrides.
type I18n struct {
	// Dir holds <lang>.json files whose keys are overlaid on the embedded
	// catalogues at startup — the way copy gets reworded without a rebuild.
	// Empty means embedded only, which is the shipped setting: the catalogues
	// in internal/i18n ARE the site's copy, and this exists so an operator can
	// correct a sentence before the next release, not as the normal home for
	// it. internal/i18n rejects an unknown language, an unknown key and a blank
	// value, so a stale override file fails at startup rather than quietly
	// serving the wrong words.
	Dir string
}

// DesignKit points at the design kit's directory tree.
type DesignKit struct {
	// Dir is served under /design-kit/. Empty means the route does not exist,
	// which is the shipped setting — see rawDesignKit.
	//
	// It is the OpenDesign project root, not ui_kits/ inside it: the entry page
	// resolves ../../tokens.css to the root. That root is an editor's working
	// directory rather than a curated public tree, which is why the handler
	// serves an allowlist of five roots rather than everything it finds.
	Dir string
}

// Social holds the footer's optional profile links; an empty URL hides the icon.
type Social struct {
	FacebookURL string
	LinkedInURL string
}

// Feedback holds the survey's base URL; empty hides every survey link.
type Feedback struct {
	URL string
}

// Enabled reports whether the design-kit route exists.
func (d DesignKit) Enabled() bool { return d.Dir != "" }

// Enabled reports whether a basemap is configured. Validate guarantees the
// four keys are all set or all empty, so testing one would do — testing all
// four keeps this honest if that guarantee is ever weakened.
func (t Tiles) Enabled() bool {
	return t.Addr != "" && t.Dir != "" && t.PublicURL != "" && t.Archive != ""
}

// StyleURL is the MapLibre style document's URL, or empty when no basemap is
// configured. Empty is not a failure: the map island renders markers over
// frontend.empty_basemap_colour.
func (t Tiles) StyleURL() string {
	if !t.Enabled() {
		return ""
	}
	return strings.TrimSuffix(t.PublicURL, "/") + "/style.json"
}

// CollectorUserAgent is "<host> collector (+<base url>)", so an upstream
// operator can find who is polling them from the configured public URL alone.
func CollectorUserAgent(baseURL string) string {
	base := strings.TrimSuffix(baseURL, "/")
	host := strings.TrimPrefix(strings.TrimPrefix(base, "https://"), "http://")
	return host + " collector (+" + base + ")"
}

// resolve dereferences every pointer in the raw schema. Safe to dereference
// unconditionally because readRaw has already guaranteed no leaf is nil.
// Database.URL is populated by LoadFile from the environment.
func resolve(r *raw) Config {
	cfg := Config{
		Listen: Listen{
			Addr:                 *r.Listen.Addr,
			MetricsAddr:          *r.Listen.MetricsAddr,
			BaseURL:              *r.Listen.BaseURL,
			MaxConns:             *r.Listen.MaxConns,
			TrustedProxyCIDRs:    *r.Listen.TrustedProxyCIDRs,
			CSP:                  *r.Listen.CSP,
			PermissionsPolicy:    *r.Listen.PermissionsPolicy,
			AllowedOrigins:       *r.Listen.AllowedOrigins,
			AllowedOriginSchemes: *r.Listen.AllowedOriginSchemes,
			AllowLoopbackOrigins: *r.Listen.AllowLoopbackOrigins,
		},
		Timeouts: Timeouts{
			ReadHeader:    r.Timeouts.ReadHeader.Std(),
			Read:          r.Timeouts.Read.Std(),
			Write:         r.Timeouts.Write.Std(),
			Idle:          r.Timeouts.Idle.Std(),
			ShutdownGrace: r.Timeouts.ShutdownGrace.Std(),
		},
		Database: Database{
			APIConns:       *r.Database.APIConns,
			CollectorConns: *r.Database.CollectorConns,
			MaxInflight:    *r.Database.MaxInflight,
			StatementTimeouts: StatementTimeouts{
				Default:  r.Database.StatementTimeouts.Default.Std(),
				Assign:   r.Database.StatementTimeouts.Assign.Std(),
				Operator: r.Database.StatementTimeouts.Operator.Std(),
				Series:   r.Database.StatementTimeouts.Series.Std(),
			},
		},
		RateLimit: RateLimit{
			API:        resolveBucket(r.RateLimit.API),
			Pages:      resolveBucket(r.RateLimit.Pages),
			Series:     resolveSeriesBucket(r.RateLimit.Series),
			Geocode:    resolveBucket(r.RateLimit.Geocode),
			Alerts:     resolveBucket(r.RateLimit.Alerts),
			ShardCount: *r.RateLimit.ShardCount,
			Enumerate: Enumerate{
				AreasPerWindow:   *r.RateLimit.Enumerate.AreasPerWindow,
				SensorsPerWindow: *r.RateLimit.Enumerate.SensorsPerWindow,
				Window:           r.RateLimit.Enumerate.Window.Std(),
				RetryAfter:       r.RateLimit.Enumerate.RetryAfter.Std(),
			},
		},
		Cache: Cache{
			DataMaxAge:   r.Cache.DataMaxAge.Std(),
			ScalesMaxAge: r.Cache.ScalesMaxAge.Std(),
		},
		Upstream: Upstream{
			UserAgent:       CollectorUserAgent(*r.Listen.BaseURL),
			URL:             *r.Upstream.URL,
			Countries:       *r.Upstream.Countries,
			RequestTimeout:  r.Upstream.RequestTimeout.Std(),
			PollInterval:    r.Upstream.PollInterval.Std(),
			MinPollInterval: r.Upstream.MinPollInterval.Std(),
			MaxPayloadBytes: *r.Upstream.MaxPayloadBytes,
		},
		Wind: Wind{
			UserAgent:       CollectorUserAgent(*r.Listen.BaseURL),
			Enabled:         *r.Wind.Enabled,
			URL:             *r.Wind.URL,
			Model:           *r.Wind.Model,
			ResolutionDeg:   *r.Wind.ResolutionDeg,
			RequestTimeout:  r.Wind.RequestTimeout.Std(),
			PollInterval:    r.Wind.PollInterval.Std(),
			ForecastHours:   *r.Wind.ForecastHours,
			PointsPerReq:    *r.Wind.PointsPerReq,
			MaxPayloadBytes: *r.Wind.MaxPayloadBytes,
			Retention:       r.Wind.Retention.Std(),
		},
		UV: UV{
			Enabled:         *r.UV.Enabled,
			URL:             *r.UV.URL,
			UserAgent:       CollectorUserAgent(*r.Listen.BaseURL),
			PollInterval:    r.UV.PollInterval.Std(),
			RetryInterval:   r.UV.RetryInterval.Std(),
			StaleAfter:      r.UV.StaleAfter.Std(),
			RequestTimeout:  r.UV.RequestTimeout.Std(),
			PointsPerReq:    *r.UV.PointsPerReq,
			MaxPayloadBytes: *r.UV.MaxPayloadBytes,
		},
		MeteoAlarm: MeteoAlarm{
			Enabled:         *r.MeteoAlarm.Enabled,
			URL:             *r.MeteoAlarm.URL,
			UserAgent:       CollectorUserAgent(*r.Listen.BaseURL),
			PollInterval:    r.MeteoAlarm.PollInterval.Std(),
			RetryInterval:   r.MeteoAlarm.RetryInterval.Std(),
			StaleAfter:      r.MeteoAlarm.StaleAfter.Std(),
			MaxAge:          r.MeteoAlarm.MaxAge.Std(),
			RequestTimeout:  r.MeteoAlarm.RequestTimeout.Std(),
			MaxPayloadBytes: *r.MeteoAlarm.MaxPayloadBytes,
		},
		Fires: Fires{
			Enabled:         *r.Fires.Enabled,
			URLs:            *r.Fires.URLs,
			UserAgent:       CollectorUserAgent(*r.Listen.BaseURL),
			PollInterval:    r.Fires.PollInterval.Std(),
			RetryInterval:   r.Fires.RetryInterval.Std(),
			StaleAfter:      r.Fires.StaleAfter.Std(),
			MaxAge:          r.Fires.MaxAge.Std(),
			RequestTimeout:  r.Fires.RequestTimeout.Std(),
			MaxPayloadBytes: *r.Fires.MaxPayloadBytes,
		},
		Pollen: Pollen{
			Enabled:         *r.Pollen.Enabled,
			URL:             *r.Pollen.URL,
			UserAgent:       CollectorUserAgent(*r.Listen.BaseURL),
			Domain:          *r.Pollen.Domain,
			Country:         *r.Pollen.Country,
			LatticeDeg:      *r.Pollen.LatticeDeg,
			LatticeMarginKm: *r.Pollen.LatticeMarginKm,
			CellReachKm:     *r.Pollen.CellReachKm,
			RunAtUTC:        *r.Pollen.RunAtUTC,
			StaleAfter:      r.Pollen.StaleAfter.Std(),
			PastDays:        *r.Pollen.PastDays,
			ForecastDays:    *r.Pollen.ForecastDays,
			DaysShown:       *r.Pollen.DaysShown,
			MinHours:        *r.Pollen.MinHours,
			RequestTimeout:  r.Pollen.RequestTimeout.Std(),
			PointsPerReq:    *r.Pollen.PointsPerReq,
			MaxPayloadBytes: *r.Pollen.MaxPayloadBytes,
			Species:         resolvePollenSpecies(r.Pollen.Species),
		},
		EEA: EEA{
			UserAgent:        CollectorUserAgent(*r.Listen.BaseURL),
			Enabled:          *r.EEA.Enabled,
			URL:              *r.EEA.URL,
			MetadataURL:      *r.EEA.MetadataURL,
			MetadataCache:    *r.EEA.MetadataCache,
			FileHosts:        *r.EEA.FileHosts,
			Countries:        *r.EEA.Countries,
			RequestTimeout:   r.EEA.RequestTimeout.Std(),
			PollInterval:     r.EEA.PollInterval.Std(),
			MinPollInterval:  r.EEA.MinPollInterval.Std(),
			MetadataInterval: r.EEA.MetadataInterval.Std(),
			MaxPayloadBytes:  *r.EEA.MaxPayloadBytes,
		},
		Cloudflare: Cloudflare{
			Enabled:        *r.Cloudflare.Enabled,
			URL:            *r.Cloudflare.URL,
			ZoneID:         *r.Cloudflare.ZoneID,
			RequestTimeout: r.Cloudflare.RequestTimeout.Std(),
			PollInterval:   r.Cloudflare.PollInterval.Std(),
		},
		Sea: Sea{
			Enabled:         *r.Sea.Enabled,
			URL:             *r.Sea.URL,
			Country:         *r.Sea.Country,
			UserAgent:       CollectorUserAgent(*r.Listen.BaseURL),
			RequestTimeout:  r.Sea.RequestTimeout.Std(),
			RefreshInterval: r.Sea.RefreshInterval.Std(),
			MaxPayloadBytes: *r.Sea.MaxPayloadBytes,
			MaxRows:         *r.Sea.MaxRows,
			Datahub: SeaDatahub{
				URL:              *r.Sea.Datahub.URL,
				SHA256:           *r.Sea.Datahub.SHA256,
				Size:             *r.Sea.Datahub.Size,
				AllowedHosts:     slices.Clone(*r.Sea.Datahub.AllowedHosts),
				RequestTimeout:   r.Sea.Datahub.RequestTimeout.Std(),
				MaxDownloadBytes: *r.Sea.Datahub.MaxDownloadBytes,
				MaxDisagree:      *r.Sea.Datahub.MaxDisagree,
				MinSiteCoverage:  *r.Sea.Datahub.MinSiteCoverage,
			},
			RZI: SeaRZI{
				Enabled:           *r.Sea.RZI.Enabled,
				InboxDir:          *r.Sea.RZI.InboxDir,
				OutboxDir:         *r.Sea.RZI.OutboxDir,
				InSeasonInterval:  r.Sea.RZI.InSeasonInterval.Std(),
				OffSeasonInterval: r.Sea.RZI.OffSeasonInterval.Std(),
				MaxFileBytes:      *r.Sea.RZI.MaxFileBytes,
				RequestTimeout:    r.Sea.RZI.RequestTimeout.Std(),
				Varna:             SeaRZISource{PageURL: *r.Sea.RZI.Varna.PageURL},
				Burgas:            SeaRZISource{PageURL: *r.Sea.RZI.Burgas.PageURL},
				Dobrich:           SeaRZISource{PageURL: *r.Sea.RZI.Dobrich.PageURL},
			},
		},
		Geocoder: Geocoder{
			URL:               *r.Geocoder.URL,
			UserAgent:         CollectorUserAgent(*r.Listen.BaseURL),
			RequestTimeout:    r.Geocoder.RequestTimeout.Std(),
			CacheTTL:          r.Geocoder.CacheTTL.Std(),
			CacheMaxEntries:   *r.Geocoder.CacheMaxEntries,
			UpstreamPerSecond: *r.Geocoder.UpstreamPerSecond,
		},
		Store: Store{
			CoverageThreshold:       *r.Store.CoverageThreshold,
			FreshnessWindow:         r.Store.FreshnessWindow.Std(),
			OfficialFreshnessWindow: r.Store.OfficialFreshnessWindow.Std(),
			Faulty: Faulty{
				Window:      r.Quality.FaultyWindow.Std(),
				Share:       *r.Quality.FaultyShare,
				MinReadings: *r.Quality.FaultyMinReadings,
			},
		},
		Series: Series{
			DefaultMetric: *r.Series.DefaultMetric,
			DefaultWindow: r.Series.DefaultWindow.Std(),
			Periods:       make(map[string]Period, len(r.Series.Periods)),
		},
		Quality: Quality{
			MinNeighbours:              *r.Quality.MinNeighbours,
			MADScale:                   *r.Quality.MADScale,
			MADThreshold:               *r.Quality.MADThreshold,
			NeighbourRadiusMetres:      *r.Quality.NeighbourRadiusMetres,
			EarthRadiusMetres:          *r.Quality.EarthRadiusMetres,
			HistoryDepth:               *r.Quality.HistoryDepth,
			TemperatureFrozenTolerance: *r.Quality.TemperatureFrozenTolerance,
			HistorySeedWindow:          r.Quality.HistorySeedWindow.Std(),
			PMRatioThreshold:           *r.Quality.PMRatioThreshold,
			PMAbsoluteThreshold:        *r.Quality.PMAbsoluteThreshold,
			SmoothFieldFloors: map[string]float64{
				"temperature": *r.Quality.SmoothFieldFloors.Temperature,
				"humidity":    *r.Quality.SmoothFieldFloors.Humidity,
				"pressure":    *r.Quality.SmoothFieldFloors.Pressure,
			},
			LoneCaps: maps.Clone(r.Quality.LoneCaps),
			Ranges: map[string]Range{
				"P1":           resolveRange(r.Quality.Ranges.P1),
				"P2":           resolveRange(r.Quality.Ranges.P2),
				"temperature":  resolveRange(r.Quality.Ranges.Temperature),
				"humidity":     resolveRange(r.Quality.Ranges.Humidity),
				"pressure":     resolveRange(r.Quality.Ranges.Pressure),
				"noise_LAeq":   resolveRange(r.Quality.Ranges.NoiseLAeq),
				"noise_LA_max": resolveRange(r.Quality.Ranges.NoiseLAMax),
				"SO2":          resolveRange(r.Quality.Ranges.SO2),
				"O3":           resolveRange(r.Quality.Ranges.O3),
				"NO2":          resolveRange(r.Quality.Ranges.NO2),
				"NOX":          resolveRange(r.Quality.Ranges.NOX),
				"CO":           resolveRange(r.Quality.Ranges.CO),
				"C6H6":         resolveRange(r.Quality.Ranges.C6H6),
			},
			ClampSentinels: map[string]float64{
				"P1": *r.Quality.ClampSentinels.P1,
				"P2": *r.Quality.ClampSentinels.P2,
			},
		},
		Backfill: Backfill{
			HighRejectionFraction: *r.Backfill.HighRejectionFraction,
		},
		Frontend: Frontend{
			NoDataColour:        *r.Frontend.NoDataColour,
			UnscaledColour:      *r.Frontend.UnscaledColour,
			MarkerStrokeColour:  *r.Frontend.MarkerStrokeColour,
			MarkerLabelColour:   *r.Frontend.MarkerLabelColour,
			EmptyBasemapColour:  *r.Frontend.EmptyBasemapColour,
			HexOpacity:          *r.Frontend.HexOpacity,
			ChartLineColour:     *r.Frontend.ChartLineColour,
			ChartCompareColour:  *r.Frontend.ChartCompareColour,
			ChartSeriesColours:  *r.Frontend.ChartSeriesColours,
			ChartCompareColours: *r.Frontend.ChartCompareColours,
			SeaClassColours:     *r.Frontend.SeaClassColours,
			ZoomCity:            *r.Frontend.ZoomCity,
			ZoomSensor:          *r.Frontend.ZoomSensor,
			DefaultZoom:         *r.Frontend.DefaultZoom,
			DefaultLon:          *r.Frontend.DefaultLon,
			DefaultLat:          *r.Frontend.DefaultLat,
		},
		Tiles: Tiles{
			Addr:                 *r.Tiles.Addr,
			Dir:                  *r.Tiles.Dir,
			PublicURL:            *r.Tiles.PublicURL,
			Archive:              *r.Tiles.Archive,
			AllowedOrigins:       *r.Tiles.AllowedOrigins,
			AllowedOriginSchemes: *r.Tiles.AllowedOriginSchemes,
			AllowLoopbackOrigins: *r.Tiles.AllowLoopbackOrigins,
		},
		I18n: I18n{
			Dir: *r.I18n.Dir,
		},
		DesignKit: DesignKit{
			Dir: *r.DesignKit.Dir,
		},
		Social: Social{
			FacebookURL: *r.Social.FacebookURL,
			LinkedInURL: *r.Social.LinkedInURL,
		},
		Feedback: Feedback{
			URL: *r.Feedback.URL,
		},
	}

	// Resolve periods: iterate in file order and build both the map and the
	// ordered list.
	for _, p := range r.Series.Periods {
		cfg.Series.Periods[*p.Name] = Period{
			Window: p.Window.Std(),
			Hourly: *p.Hourly,
			Bucket: p.Bucket.Std(),
			MaxAge: p.MaxAge.Std(),
		}
		cfg.Series.PeriodNames = append(cfg.Series.PeriodNames, *p.Name)
	}

	return cfg
}

func resolveBucket(b *rawBucket) Bucket {
	return Bucket{
		PerSecond:     *b.PerSecond,
		Burst:         *b.Burst,
		TTL:           b.TTL.Std(),
		EvictInterval: b.EvictInterval.Std(),
	}
}

func resolveSeriesBucket(b *rawSeriesBucket) SeriesBucket {
	return SeriesBucket{
		Bucket: Bucket{
			PerSecond:     *b.PerSecond,
			Burst:         *b.Burst,
			TTL:           b.TTL.Std(),
			EvictInterval: b.EvictInterval.Std(),
		},
		RetryAfter: b.RetryAfter.Std(),
	}
}

func resolveRange(r *rawRange) Range {
	return Range{Min: *r.Min, Max: *r.Max}
}

func resolvePollenSpecies(raw []rawPollenSpecies) []PollenSpecies {
	out := make([]PollenSpecies, 0, len(raw))
	for _, s := range raw {
		out = append(out, PollenSpecies{Name: *s.Name, Levels: *s.Levels})
	}
	return out
}
