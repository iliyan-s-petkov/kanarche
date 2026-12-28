// Package web renders the server-side HTML.
//
// Server-rendered rather than an SPA shell (Phase 1 §9.1): the pages work with
// JavaScript disabled, they are crawlable, and the first paint does not wait on
// a bundle. Phase 3 hydrates islands into this same markup — the data-island
// attributes are the mount points.
package web

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"html/template"
	"io/fs"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"kanarche.eu/internal/api"
	"kanarche.eu/internal/config"
	"kanarche.eu/internal/httpx"
	"kanarche.eu/internal/i18n"
	"kanarche.eu/internal/news"
	"kanarche.eu/internal/snapshot"
	"kanarche.eu/internal/upstream"
	"kanarche.eu/internal/uv"
)

//go:embed templates/*.gohtml
var templateFS embed.FS

//go:embed static
var staticFS embed.FS

// all:dist rather than dist — the plain form skips files beginning with "." or
// "_", which would exclude both the committed .keep and Vite's
// .vite/manifest.json, and the embed would then fail to compile on a clean
// checkout for a reason with no obvious connection to either.
//
//go:embed all:dist
var distFS embed.FS

type Renderer struct {
	cat             *i18n.Catalogue
	holder          *snapshot.Holder
	baseURL         string
	basemapStyleURL string
	frontend        config.Frontend
	defaultMetric   string
	defaultPeriod   string
	social          config.Social
	feedbackURL     string
	rzi             config.SeaRZI
	rateLimit       config.RateLimit
	pollMinutes     int
	// File order, which is the order the switcher offers them in and the order
	// the config author chose — alphabetical would put "1y" first.
	periodNames []string
	assets      Assets
	static      StaticAssets

	// The policy the embed route sends instead of the process one, which
	// refuses all framing. See httpx.EmbedCSP.
	embedCSP string

	// One parsed template set per page, each cloned from the base. A single
	// set would not work: every page defines "main", and the last parse would
	// win for all of them.
	pages map[string]*template.Template

	// Cached /sitemap.xml, keyed on the snapshot's GeneratedAt.
	sitemapMu   sync.Mutex
	sitemapAt   time.Time
	sitemapDay  string
	sitemapBody []byte

	// sofiaLoc is the zone every area sentence's {time} is printed in
	// (Europe/Sofia), loaded once at construction. Falls back to UTC if the
	// zoneinfo database is somehow unavailable despite the time/tzdata
	// import in cmd/airbg — a wrong zone is a display bug, not a reason to
	// fail startup.
	sofiaLoc *time.Location

	// The /news posts and the clock that decides which are public yet.
	news    *news.Set
	newsNow func() time.Time

	// The UV forecast, nil until SetUV, and the clock that picks its current hour.
	uv        *uv.Cache
	uvNow     func() time.Time
	sitemapUV string
	// sitemapPollen is the /pollen lastmod in the cached sitemap.
	sitemapPollen string

	// alertKey is the VAPID public key; empty hides everything about alerts.
	alertKey string
}

// defaultPeriodName is the period whose window is series.default_window, so a
// period listed before it (1h) does not become the one the page opens on. A
// config with no matching entry falls back to the first listed.
func defaultPeriodName(s config.Series) string {
	for _, name := range s.PeriodNames {
		if p, ok := s.Periods[name]; ok && p.Window == s.DefaultWindow {
			return name
		}
	}
	return s.PeriodNames[0]
}

// NewRenderer builds the page renderer.
//
// The basemap style URL is derived from config.Tiles, which is empty when no
// basemap is configured — the map then renders data markers over a plain
// background instead. Derived once, here, because the same tiles.public_url
// also produces the CSP origin the browser must be allowed to fetch from, and
// two copies is how those two drift apart.
//
// cfg supplies the frontend paint values and zoom thresholds (config.Frontend)
// and the default metric/period (config.Series) that reach the browser as
// data-* attributes — see PageData. Taking the whole resolved config.Config
// rather than a growing list of scalars matches server.Options: adding a knob
// changes no signature here either.
func NewRenderer(cat *i18n.Catalogue, holder *snapshot.Holder, cfg config.Config) (*Renderer, error) {
	// config.Config.Validate rejects an empty series.periods list before
	// LoadFile ever returns one, so this cannot happen with the config this
	// package actually gets called with today. Guarded anyway: this function
	// already returns an error, and relying on a guarantee enforced by a
	// different package for an indexing operation is exactly the kind of
	// invariant that survives a refactor of validate.go silently until this
	// panics in production.
	if len(cfg.Series.PeriodNames) == 0 {
		return nil, fmt.Errorf("web: config.Series.PeriodNames is empty")
	}
	rr := &Renderer{
		cat: cat, holder: holder,
		baseURL:         strings.TrimSuffix(cfg.Listen.BaseURL, "/"),
		basemapStyleURL: cfg.Tiles.StyleURL(),
		frontend:        cfg.Frontend,
		social:          cfg.Social,
		feedbackURL:     cfg.Feedback.URL,
		rzi:             cfg.Sea.RZI,
		rateLimit:       cfg.RateLimit,
		pollMinutes:     int(cfg.Upstream.PollInterval / time.Minute),
		defaultMetric:   cfg.Series.DefaultMetric,
		defaultPeriod:   defaultPeriodName(cfg.Series),
		periodNames:     cfg.Series.PeriodNames,
		pages:           make(map[string]*template.Template),
	}
	// Parsed once at construction, like the templates: with no manifest this
	// resolves to the zero Assets, and every template call site degrades to
	// no <script> tag rather than failing.
	rr.assets, _ = LoadAssets()
	rr.static = LoadStaticAssets()

	loc, err := time.LoadLocation("Europe/Sofia")
	if err != nil {
		loc = time.UTC
	}
	rr.sofiaLoc = loc
	rr.newsNow = time.Now
	rr.uvNow = time.Now
	if err := rr.loadEmbeddedNews(); err != nil {
		return nil, err
	}

	rr.embedCSP = httpx.EmbedCSP(cfg.Listen.CSP)

	// "embed" is parsed with base.gohtml like the rest, and then redefines
	// "base" itself: it needs base's map partials but none of its chrome.
	for _, page := range []string{"index", "area", "about", "about_project", "privacy", "licences", "open_data", "terms", "pm", "air_pollution", "ranking", "uv", "pollen", "build", "bathing", "news_list", "news_post", "error", "embed"} {
		t, err := template.New("base.gohtml").Funcs(templateFuncs).ParseFS(templateFS,
			"templates/base.gohtml", "templates/"+page+".gohtml")
		if err != nil {
			// Parsed at startup, not per request: a template typo must fail the
			// process at boot, not produce a 500 the first time a user hits
			// that page.
			return nil, fmt.Errorf("web: parsing %s: %w", page, err)
		}
		rr.pages[page] = t
	}
	return rr, nil
}

// PageData is what every template sees. Methods rather than precomputed fields
// where the value depends on the template's own argument (T, Path).
type PageData struct {
	Lang        string
	RequestPath string // language-stripped, e.g. "/area/sofia"
	BaseURL     string
	GeneratedAt time.Time
	// Now is the wall-clock time of THIS request, distinct from GeneratedAt
	// (the snapshot's own build time): the area-page sentence's "stale"
	// state is how far Now has drifted past GeneratedAt, not a property of
	// the snapshot itself. Set once in newPageData so a test can pin both
	// independently.
	Now time.Time

	Areas []AreaRow
	Area  *AreaRow

	// Directory is the /areas province-by-province link tree (§3 of the
	// SEO6 plan). Set only for the /areas route; nil everywhere else, which
	// is what keeps it off the home page's lighter render.
	Directory []DirGroup

	// Crumbs is the visible breadcrumb trail, last entry Current. The nav and
	// the BreadcrumbList both read it. Empty on pages with no breadcrumb.
	Crumbs []Crumb
	// AirPollutionFAQ is the /air-pollution explainer FAQ, set on that page only.
	AirPollutionFAQ *FAQBlock
	// BuildFAQ and BathingFAQ are the FAQs of /build-a-sensor and /bathing-water, set on those pages only.
	BuildFAQ   *FAQBlock
	BathingFAQ *FAQBlock
	// PM is set on the /pm25 and /pm10 explainer pages only.
	PM *PMPage
	// AreaParentBlock, AreaChildrenBlock and AreaNearestBlock are the
	// nav.area-links blocks below the readouts strip — see buildAreaLinks.
	// Each nil when that block has nothing to show.
	AreaParentBlock   *AreaLinkBlock
	AreaChildrenBlock *AreaLinkBlock
	AreaTownsBlock    *AreaLinkBlock
	AreaNearestBlock  *AreaLinkBlock
	// AreaNowHTML and AreaDayHTML are the air-now and 24h sentences, fully
	// rendered server HTML including one <p> each — see areaNowHTML and
	// areaDayHTML. AreaDayHTML is empty when the state does not call for it
	// (stale, uncovered, no value, or no DayRange).
	AreaNowHTML template.HTML
	AreaDayHTML template.HTML
	// AreaHealthHTML is the EEA guidance block; empty under the AreaDayHTML gate.
	AreaHealthHTML template.HTML
	// AreaCompareHTML and AreaSeasonHTML are the city-only limit comparison and season paragraph.
	AreaCompareHTML template.HTML
	AreaSeasonHTML  template.HTML
	// AreaWHODaysHTML is the year of days over the WHO guideline, empty under minWHODays.
	AreaWHODaysHTML template.HTML
	// AreaYearProfileHTML is the 12 month profile section, empty without a profile.
	AreaYearProfileHTML template.HTML
	// AreaPollen is the pollen table and chip; nil without a forecast.
	AreaPollen *PollenBlock
	// WarningProvince is the slug of the province whose weather warnings the area page shows; "" without one.
	WarningProvince string
	// AreaUV is the UV index section; nil without a forecast.
	AreaUV *UVBlock
	// UV is set on /uv only.
	UV *UVPage
	// Pollen is set on /pollen only.
	Pollen *PollenPage
	// AreaFAQ is the area page's FAQ, rendered once so the markup and the FAQPage JSON-LD share strings.
	AreaFAQ *FAQBlock
	// AreaFacts is the place, network and rank section above the FAQ.
	AreaFacts *AreaFacts
	// AboutFAQ is the About the data page's FAQ, built the same way.
	AboutFAQ *FAQBlock
	// AreaSensorDistricts is JSON {sensor id: district name} for the sensor table, "" outside Sofia.
	AreaSensorDistricts string
	// AreaStations is the same table as plain HTML for readers without JS, nil when the area has none.
	AreaStations *StationList
	// AreaOfficial is the table of official stations inside the area, nil when it has none.
	AreaOfficial *OfficialList

	TitleKey string
	BodyKey  string

	// Title and Description are the rendered <title> and meta description,
	// composed per handler from the seo.* catalogue keys (OpenProject #605).
	// Title already carries the brand suffix when it fits; see composeTitle.
	Title       string
	Description string

	// NoIndex marks a page that must not be indexed or linked as canonical: an
	// error render. base.gohtml drops canonical/alternate/OG tags and emits
	// robots noindex instead.
	NoIndex bool
	// RefreshSeconds, when set, adds a meta refresh. Only the restart notice sets it.
	RefreshSeconds int

	// AltLangs limits the languages a page exists in. Nil means every loaded
	// language. Fewer than two means no hreflang alternates at all.
	AltLangs []string
	// AltFallbackPath is where the language switcher sends a language the page
	// does not exist in. Empty keeps the same path.
	AltFallbackPath string
	// NewsPosts is the /news list, NewsPost the single post page.
	NewsPosts []NewsItem
	NewsPost  *NewsPostView
	// FeedURL, when set, is advertised as the page's Atom feed.
	FeedURL string
	// JSONLD is the schema.org graph for this page (jsonld.go); empty emits no script.
	JSONLD template.JS

	// Assets resolves to hashed script/style paths when a Vite build has been
	// embedded, and to nothing when the dist tree holds only .keep — see
	// assets.go and internal/web/dist/.keep.
	Assets Assets

	// static stamps the hand-written /static/ files with their content hash;
	// templates reach it through the Static method below.
	static StaticAssets

	// BasemapStyleURL is the self-hosted MapLibre style document's URL, or
	// empty when no basemap is configured. See config.Tiles.StyleURL.
	BasemapStyleURL string

	// Frontend paint values and zoom thresholds. They reach the browser as
	// data-* attributes because the CSP has no 'unsafe-inline' — there is no
	// inline <script> to put a config object in, and there never will be.
	NoDataColour        string
	UnscaledColour      string
	MarkerStrokeColour  string
	MarkerLabelColour   string
	EmptyBasemapColour  string
	HexOpacity          float64
	ChartLineColour     string
	ChartCompareColour  string
	ChartSeriesColours  string
	ChartCompareColours string
	SeaClassColours     string
	ZoomCity            int
	ZoomSensor          int
	DefaultMetric       string
	DefaultPeriod       string
	// The national fallback view the home page's map opens on. Templated, not
	// written into index.gohtml: the same three numbers are what
	// /api/v1/locate returns, and a template literal is a second home for
	// them that no test compares against the first.
	DefaultZoom int
	DefaultLon  float64
	DefaultLat  float64

	// Metrics, MetricLabels and MetricUnits are POSITIONAL triples:
	// MetricLabels[i] names Metrics[i] and MetricUnits[i] is what it is
	// measured in. Parallel attributes rather than a JSON blob because the CSP
	// has no 'unsafe-inline' and data-* attributes are the only channel.
	//
	// The units come from the catalogue and not from /api/v1/scales, which also
	// carries one: the catalogue is the metric vocabulary itself, so it names a
	// unit for every entry in upstream.CanonicalMetrics, whereas a scale exists
	// only where someone published a table to draw.
	Metrics      []string
	MetricLabels []string
	MetricUnits  []string

	// Periods and PeriodLabels are the same positional pairing for the chart's
	// window switcher, in the config's file order.
	//
	// Offered from the server's own vocabulary rather than listed in a template
	// or an island: the API rejects any period it does not recognise (see
	// api.parsePeriod), so a hard-coded list is a button that starts returning
	// 400 the day someone edits series.periods. The design kit's mockup lists
	// 6/12/24/42-hour windows, which describe a 42-hour archive; this site keeps
	// a year, so the vocabulary is read rather than copied.
	Periods      []string
	PeriodLabels []string
	// PeriodShortLabels are the same periods in the phone control's short form.
	PeriodShortLabels []string

	// PanelHostClass is an extra class on the sensor card's host div, beside
	// the kit's own "place-host": "embed__panel" caps the card inside the
	// embed's frame, and "place-host--docked" hides it from 1024px on the home
	// page, where the map's panel carries it (web/src/lib/panelhost.js). The one
	// real difference between the three pages' otherwise identical host
	// markup (see the "sensorCardHost" partial), so it travels as data
	// rather than a second copy of the block.
	PanelHostClass string

	// BadgeExampleSlug and BadgeExampleAlt fill the /open-data badge snippet.
	BadgeExampleSlug, BadgeExampleAlt string

	// StorageKeys is the privacy section's rendered allow-list — every
	// browser-storage key this site writes, each with its plain-language
	// purpose from the catalogue. Built from static/storage-keys.json (the
	// same file the vitest/e2e guards check code and the browser against), so
	// the published list cannot drift from the enforced one — see
	// storageKeyInfos in storagekeys.go.
	StorageKeys []StorageKeyInfo
	// StorageKeysCSV is the same keys, comma-joined, for the "clear my
	// settings" island's data-keys attribute — see clearsettings.js.
	StorageKeysCSV string

	// FooterAreas are the footer's Explore links: the busiest cities in the
	// snapshot, named in the page language. Empty without a snapshot.
	FooterAreas []FooterArea
	// HomeBigCities are the rows of the home "Big cities now" block, HomeSofia
	// whether the block links the Sofia districts.
	HomeBigCities []AreaRow
	HomeSofia     bool
	// HasRanking shows the links to /ranking, Ranking is that page's content.
	HasRanking bool
	Ranking    *Ranking
	// TrendLine says which two weeks the /areas labels compare. Empty hides the labels.
	TrendLine string
	// HomeDistricts and HomeCapitals feed the home area-links block, each sorted by name.
	HomeDistricts, HomeCapitals []AreaRow
	// FacebookURL and LinkedInURL are the optional footer profiles; empty hides the icon.
	FacebookURL, LinkedInURL string

	rzi         config.SeaRZI
	rateLimit   config.RateLimit
	feedbackURL string
	alertKey    string
	// noFavourites is set by the embed, a third-party frame that keeps no list.
	noFavourites bool

	cat *i18n.Catalogue
	// sofiaLoc is the zone the area sentences' {time} placeholders are
	// printed in — see Renderer.sofiaLoc.
	sofiaLoc *time.Location
	// pollMinutes is upstream.poll_interval in whole minutes, for the FAQ's {minutes}.
	pollMinutes int
}

type AreaRow struct {
	// Trend is snapshot.Week.Trend, empty when there is nothing to compare.
	Trend       string
	Slug        string
	Name        string
	Kind        string
	Lon, Lat    float64
	Zoom        int
	Covered     bool
	SensorCount int
	// Official is how many of SensorCount are official stations.
	Official int
	// Value is the reading for the page's default metric; HasValue says
	// whether there is one. 0 is a legitimate reading, so absence gets its own
	// flag rather than being encoded as a zero the template would print.
	Value    float64
	HasValue bool
	// Pre-formatted, because the decimal separator is the language's: Bulgarian
	// writes 12,4 where English writes 12.4, and a Go template cannot localise
	// a float on its own. Formatting once here also keeps every row identical
	// in precision.
	ValueText string
	// The band colour for Value under the page's default metric, or empty when
	// there is no reading, or for a metric api.Scales has no band table for.
	// Server-side because the row is server-rendered: the table's swatch has to
	// be right with no JavaScript, and it must agree with the dot the map draws
	// for the same province — see bandColour.
	Colour string
	// Class is the band index for Value, -1 when Colour is empty; app.css
	// weights the chip's outline by it (A11Y-05).
	Class int
	// Every metric this area is currently reporting, unformatted. Value above is
	// one of these — the page's default metric — kept as its own field because
	// the province list only ever prints that one and reaching into a map per
	// row in a template is how a missing key becomes a silent blank cell. The
	// area page needs the rest: it is the page about this one area, so it shows
	// what the area measures rather than the one column a list can hold.
	Values map[string]float64
	// The attribution the snapshot published. Exactly one is ever set.
	Source   string
	BySource map[string]snapshot.SourceEntry
	// Whose reading Values holds, as the snapshot published it: per metric,
	// with the scalar as the fallback for a snapshot that predates the map.
	HeadlineSource  string
	HeadlineSources map[string]string
	// ParentSlug mirrors snapshot.AreaMeta.ParentSlug — see ParentChain.
	ParentSlug string
	// DistrictCity is the parent city's name on a district page. Empty for Sofia districts, which keep the original copy.
	DistrictCity string
	// Day is the 24h min/max range, or nil — see snapshot.DayRange and
	// PageData.AreaDay.
	Day *snapshot.DayRange
	// Day24Mean mirrors snapshot.AreaMeta.Day24Mean.
	Day24Mean map[string]float64
	// WHODays mirrors snapshot.AreaMeta.WHODays.
	WHODays *snapshot.WHODays
	// YearProfile mirrors snapshot.AreaMeta.YearProfile.
	YearProfile *snapshot.YearProfile
}

// Readout is one cell of the country summary strip: what was measured, the
// figure, its unit, and one line saying what the figure covers. Tier is part
// of the cell rather than decoration — a bare number on this page would not
// say whether it is one sensor, one province, or the country (DESIGN.md §9.1).
type Readout struct {
	Label string
	Value string
	Unit  string
	// UnitSpoken is what a screen reader says for Unit; empty when the symbol
	// is already speakable or the cell has no unit.
	UnitSpoken string
	Tier       string
	// Band is the health class word under the figure and BandColour the bar
	// beneath it. Both are empty for a metric with no health band and for a
	// count, so no bar claims a class that no index publishes.
	Band       string
	BandColour string
	// Weather puts the card in the weather group, and Heading, on the first
	// card of a group only, names that group for the H3 above it.
	Weather bool
	Heading string
	// Source names the official stations when the figure is their median
	// because no citizen sensor reports the metric. Official is the secondary
	// line "<official stations>: <value> <unit>" under a citizen figure. At
	// most one of the two is set.
	Source   string
	Official string
}

// readoutMetricSep joins a metric name to the rest of a Readout's Label (see
// the "· " built at Label: metric + " · " + ... above).
const readoutMetricSep = " · "

// templateFuncs are helpers available to every page template.
var templateFuncs = template.FuncMap{
	"readoutGroups": readoutGroups,
	// readoutMetric and readoutRest split a Readout's Label back into its
	// metric prefix and the rest, so the template can wrap the prefix in its
	// own span without a new field on Readout or a second copy of the i18n
	// string that builds Label.
	"readoutMetric": func(label string) string {
		if before, _, ok := strings.Cut(label, readoutMetricSep); ok {
			return before
		}
		return ""
	},
	"readoutRest": func(label string) string {
		if _, after, ok := strings.Cut(label, readoutMetricSep); ok {
			return after
		}
		return label
	},
}

// band sets the card's health class word and bar colour, and leaves a metric
// with no health band bare.
func (r *Readout) band(p PageData, metric string, value float64) {
	colour, key := healthBand(metric, value)
	if colour == "" || key == "" {
		return
	}
	r.BandColour, r.Band = colour, p.T("band."+key)
}

// Readouts summarises the province list the page already renders rather than
// asking the snapshot a second set of questions. The strip and the list are
// then two views of one set of numbers and cannot drift apart — a "highest"
// cell that named a province the list below ranked second would be worse than
// no cell at all.
//
// Nil when there is no list, so a page without one (about, error) renders no
// strip instead of four zeroes.
func (p PageData) Readouts() []Readout {
	if len(p.Areas) == 0 {
		return nil
	}

	values := make([]float64, 0, len(p.Areas))
	top, topValue := "", 0.0
	sensors, silent := 0, 0
	for _, a := range p.Areas {
		// Sensor counts come from covered provinces only: an uncovered one
		// reports a count the aggregates do not use, and adding it here would
		// make the strip's total disagree with what the map is drawing.
		if a.Covered {
			sensors += a.SensorCount
		}
		if !a.HasValue {
			silent++
			continue
		}
		if len(values) == 0 || a.Value > topValue {
			topValue, top = a.Value, a.Name
		}
		values = append(values, a.Value)
	}

	unit := p.T("unit." + p.DefaultMetric)
	none := p.T("panel.no_value")
	// The tier line is not optional. With nothing reporting, "highest" still
	// has to say WHY there is no figure — an empty third line reads as a cell
	// that failed to render rather than a country that is quiet tonight.
	// Both figures are of ONE metric — the map's default — and the card used to
	// name only the unit, so "113,5 µg/m³" left the reader to guess whether it
	// was PM2.5 or PM10.
	metric := p.T("metric." + p.DefaultMetric)
	highest := Readout{Label: metric + " · " + p.T("read.highest"), Value: none, Tier: p.T("home.tier_silent")}
	median := Readout{Label: metric + " · " + p.T("read.median"), Value: none}
	if len(values) > 0 {
		medianValue := medianOf(values)
		highest.Value, highest.Unit = formatValue(topValue, p.Lang), unit
		highest.UnitSpoken = p.readoutUnitSpoken(p.DefaultMetric)
		highest.Tier = top + " · " + p.T("areas.tier")
		median.Value, median.Unit = formatValue(medianValue, p.Lang), unit
		median.UnitSpoken = p.readoutUnitSpoken(p.DefaultMetric)
		highest.band(p, p.DefaultMetric, topValue)
		median.band(p, p.DefaultMetric, medianValue)
	}
	median.Tier = strconv.Itoa(len(values)) + " " + p.T("home.tier_covered")

	// The counts carry no unit: their labels already say what was counted, and
	// "608 сензора" under "Сензори в мрежата" prints the word twice.
	return []Readout{
		highest,
		median,
		{Label: p.T("read.sensors"), Value: strconv.Itoa(sensors), Tier: p.T("home.tier_sensors")},
		silentReadout(p.T("read.no_data"), silent, len(p.Areas), p.T("read.of_total")),
	}
}

// StripReadouts is whichever set the page in hand draws, so the one island
// wrapper in base.gohtml serves both without either template naming the other's
// field.
func (p PageData) StripReadouts() []Readout {
	if p.Area != nil {
		return p.AreaReadouts()
	}
	return p.Readouts()
}

// SensorReadoutRow reports whether the readouts island should also mount its
// own client-side row for the open sensor. False on an area page: its strip
// already states the area's medians and the sensor card already states the
// open sensor's readings, so the row would restate both. True everywhere else
// the readouts-island partial appears, including the index page, where the
// strip is national rather than area-scoped and the row is additive.
func (p PageData) SensorReadoutRow() bool {
	return p.Area == nil
}

// weatherMetrics are the metrics the Weather group holds: the meteo scale tables.
// Everything else the area reports is a pollutant, noise included.
var weatherMetrics = map[string]bool{"temperature": true, "humidity": true, "pressure": true}

// AreaReadouts is the card grid at the top of one area's page: one card per
// metric the area actually reports, pollutants first and weather second.
//
// One card per metric the area reports, rather than a fixed set: which
// instruments an area carries is a property of the area, and an empty card
// would claim the site looked and found the air unmeasurable when no sensor
// there carries that instrument. The cards follow the site's canonical metric
// order so the page is byte-identical between two requests, with the default
// metric first. No tier line per card: AreaReadoutsSub says it once.
//
// Nil for an uncovered area. It publishes no average at all, and the page
// already says so in a sentence; cards beside that notice would contradict it.
func (p PageData) AreaReadouts() []Readout {
	if p.Area == nil || !p.Area.Covered {
		return nil
	}

	var pollutants, weather []Readout
	cell := func(m string) {
		v, ok := p.Area.Values[m]
		if !ok {
			return
		}
		c := Readout{
			Label:      p.T("metric." + m),
			Value:      formatValue(v, p.Lang),
			Unit:       p.T("unit." + m),
			UnitSpoken: p.readoutUnitSpoken(m),
			Weather:    weatherMetrics[m],
		}
		c.band(p, m, v)
		c.officialSource(p, m)
		if c.Weather {
			weather = append(weather, c)
		} else {
			pollutants = append(pollutants, c)
		}
	}

	// The default metric leads, then the rest in canonical order. Canonical
	// order is alphabetical, which would put PM10 in the first card while the
	// chart, the map and the province list on the same site show PM2.5.
	cell(p.DefaultMetric)
	for _, m := range p.Metrics {
		if m != p.DefaultMetric {
			cell(m)
		}
	}

	if len(pollutants) > 0 {
		pollutants[0].Heading = p.T("area.heading.pollutants")
	}
	if len(weather) > 0 {
		weather[0].Heading = p.T("area.heading.weather")
	}
	return append(pollutants, weather...)
}

// headlineSourceOf says whose median the area's figure for metric m is.
func (r AreaRow) headlineSourceOf(m string) string {
	if s, ok := r.HeadlineSources[m]; ok {
		return s
	}
	return r.HeadlineSource
}

// officialSource marks the card for metric m. A fallback figure is labelled as
// the official stations'. A citizen figure gets the official median beneath it
// when the area has one, and an area without an official station gets nothing.
func (c *Readout) officialSource(p PageData, m string) {
	name := p.T("source.name.eea")
	if p.Area.headlineSourceOf(m) == "eea" {
		c.Source = name
		return
	}
	if v, ok := p.Area.BySource["eea"].Values[m]; ok && p.Area.headlineSourceOf(m) == "community" {
		c.Official = name + ": " + formatValue(v, p.Lang) + " " + p.T("unit."+m)
	}
}

// AreaChip is the header's value and band chip for the default metric, or nil
// when the area is uncovered, stale or reports no such value. A chip with no
// band keeps the figure and drops the word.
func (p PageData) AreaChip() *Readout {
	if p.Area == nil || !p.Area.Covered || p.stale() {
		return nil
	}
	v, ok := p.Area.Values[p.DefaultMetric]
	if !ok {
		return nil
	}
	c := Readout{
		Label:      p.T("metric." + p.DefaultMetric),
		Value:      formatValue(v, p.Lang),
		Unit:       p.T("unit." + p.DefaultMetric),
		UnitSpoken: p.readoutUnitSpoken(p.DefaultMetric),
	}
	c.band(p, p.DefaultMetric, v)
	return &c
}

// AreaReadoutsSub is the one line under the section heading that says what every
// card covers and how many sensors it comes from.
func (p PageData) AreaReadoutsSub() string {
	if p.Area == nil {
		return ""
	}
	count := p.Area.MedianCount(p.Area.HeadlineSource)
	if p.Area.Official > 0 && (p.Area.Citizens() == 0 || p.Area.HeadlineSource == "eea") {
		// The headline fell back to the official median, so name the stations, not citizen sensors.
		return p.AreaTier() + " · " + p.countText("area.facts.net.stations", count)
	}
	return p.AreaTier() + " · " + p.sensorsText(count)
}

// Citizens is the sensor count behind the citizen median.
func (a AreaRow) Citizens() int { return max(a.SensorCount-a.Official, 0) }

// MedianCount is the count behind a median from source: the citizen sensors,
// or the official stations when the median is theirs or the area has no citizen sensor.
func (a AreaRow) MedianCount(source string) int {
	if c := a.Citizens(); c > 0 && (source != "eea" || a.Official == 0) {
		return c
	}
	return min(a.Official, a.SensorCount)
}

// readoutGroups splits cards at each one that carries a Heading, so the template
// draws one grid per group with its H3 above it. A strip with no headings is one group.
func readoutGroups(cards []Readout) [][]Readout {
	var groups [][]Readout
	for _, c := range cards {
		if c.Heading != "" || len(groups) == 0 {
			groups = append(groups, nil)
		}
		groups[len(groups)-1] = append(groups[len(groups)-1], c)
	}
	return groups
}

// silentReadout states the silent count against every province there is: 9 of
// 28 says something 9 alone does not, so the tier line carries the denominator.
func silentReadout(label string, silent, total int, tier string) Readout {
	r := Readout{Label: label, Value: strconv.Itoa(silent), Tier: tier}
	if total > 0 {
		r.Tier = strings.ReplaceAll(tier, "{total}", strconv.Itoa(total))
	}
	return r
}

// medianOf takes ownership of values and sorts it in place. The median rather
// than the mean because a handful of provinces sitting in a temperature
// inversion pulls a national mean somewhere no province actually is.
func medianOf(values []float64) float64 {
	sort.Float64s(values)
	n := len(values)
	if n%2 == 1 {
		return values[n/2]
	}
	return (values[n/2-1] + values[n/2]) / 2
}

type alternate struct {
	Lang string
	URL  string
}

// langLink is one entry in the language switcher. Name is that language's name
// written IN that language ("Български", not "Bulgarian"): a reader who cannot
// read the current page's language is exactly the reader the switcher is for.
//
// Flag is a path or "". A flag names a nation and not every language has one, so
// the picker falls back to Code, the language's own two letters. Presence is
// decided by whether
// static/flags/<lang>.svg exists, which keeps adding a language a matter of
// dropping in files rather than editing this type.
type langLink struct {
	Lang    string
	URL     string
	Name    string
	Code    string
	Flag    string
	Current bool
}

// flagURL returns the content-stamped URL of a language's flag, or "" when the
// checkout ships none for it. Stamped so it is served immutable like app.css.
func (p PageData) flagURL(lang string) string {
	name := "flags/" + lang + ".svg"
	if _, err := staticFS.Open("static/" + name); err != nil {
		return ""
	}
	return p.static.URL(name)
}

// SilentAreas counts the rows the table prints with no reading. Derived from
// the rows themselves rather than carried as a field: the count line under the
// table says how many of the rows above it are silent, and a stored number is
// how that sentence starts disagreeing with the table it describes.
func (p PageData) SilentAreas() int {
	n := 0
	for _, a := range p.Areas {
		if !a.HasValue {
			n++
		}
	}
	return n
}

func (p PageData) T(key string) string { return p.cat.T(p.Lang, key) }

// PollenCredit is the Copernicus notice, which must name the year of the data shown.
func (p PageData) PollenCredit() string {
	return strings.ReplaceAll(p.T("pollen.credit"), "{year}", p.Now.In(p.sofiaLoc).Format("2006"))
}

// InitialTierKey is the caption tier the map island settles on at the opening zoom.
// Never "sensors": cellTier (mapdata.js) only says so above the grid's point handover, which no page opens at.
func (p PageData) InitialTierKey() string {
	zoom := p.DefaultZoom
	if p.Area != nil {
		zoom = p.Area.Zoom
	}
	if zoom < p.ZoomCity {
		return "country"
	}
	return "city"
}

// InitialTier is the server-rendered legend__tier text; mountChrome adopts the node.
func (p PageData) InitialTier() string {
	return p.T("map.legend.tier." + p.InitialTierKey())
}

// titleBrandSep joins a title core to the brand name — see composeTitle.
const titleBrandSep = " | "

// composeTitle appends " | <brand>" to core, but only when the result stays
// within Google's ~60-character display budget; past it the suffix is
// dropped rather than truncating the core, which would cut off the place
// name a search result is trying to match (OpenProject #605 / seo-copy.md §2).
func composeTitle(core, brand string) string {
	full := core + titleBrandSep + brand
	if utf8.RuneCountInString(full) <= 60 {
		return full
	}
	return core
}

// MetaDescription is the meta/og description: the per-page value a handler
// set, or the site tagline for a page that set none (today, only the error
// page).
func (p PageData) MetaDescription() string {
	if p.Description != "" {
		return p.Description
	}
	return p.T("site.tagline")
}

// OGTitle is the title core with the brand suffix stripped, per seo-copy.md
// §5: og:site_name already carries the brand, so og:title repeating it would
// be redundant on every share card.
func (p PageData) OGTitle() string {
	return strings.TrimSuffix(p.Title, titleBrandSep+p.T("seo.title_brand"))
}

// BaseHost is the host of BaseURL, or BaseURL itself when it does not parse.
func (p PageData) BaseHost() string {
	if u, err := url.Parse(p.BaseURL); err == nil && u.Host != "" {
		return u.Host
	}
	return p.BaseURL
}

// OGImageURL is the absolute URL of the static share-card image, built from
// BaseURL rather than hard-coded, so it agrees with whatever host the
// deployment is actually configured for.
func (p PageData) OGImageURL() string {
	if name, _ := p.shareCard(); name != "" {
		return p.BaseURL + p.Static(name)
	}
	return p.BaseURL + p.Static("social-preview.png")
}

// OGImageAlt describes whichever image OGImageURL picks.
func (p PageData) OGImageAlt() string {
	_, alt := p.shareCard()
	return alt
}

// OGImageWidth and OGImageHeight are the pixel size of whichever image OGImageURL picks.
func (p PageData) OGImageWidth() int {
	if name, _ := p.shareCard(); name != "" {
		return ogCardWidth
	}
	return ogFallbackWidth
}

func (p PageData) OGImageHeight() int {
	if name, _ := p.shareCard(); name != "" {
		return ogCardHeight
	}
	return ogFallbackHeight
}

const (
	ogCardWidth, ogCardHeight         = 1200, 630
	ogFallbackWidth, ogFallbackHeight = 1280, 640
)

// ogCards is the set of embedded og/<lang>/<slug>.png files, read once at startup.
var ogCards = func() map[string]bool {
	set := map[string]bool{}
	_ = fs.WalkDir(staticFS, "static/og", func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			set[strings.TrimPrefix(p, "static/")] = true
		}
		return nil
	})
	return set
}()

// pageCards are the non-area pages with a card of their own: its file name and
// the catalogue key of the heading drawn on it. Mirrored in tools/ogcards.
var pageCards = map[string]struct{ name, heading string }{
	"/pm25":           {"pm25", "pm25.h1"},
	"/pm10":           {"pm10", "pm10.h1"},
	"/air-pollution":  {"air", "air_pollution.h1"},
	rankingPath:       {"ranking", "ranking.h1"},
	uvPath:            {"uv", "uv.h1"},
	pollenPath:        {"pollen", "pollen_page.h1"},
	"/bathing-water":  {"bathing", "bathing.h1"},
	"/build-a-sensor": {"build", "build.h1"},
}

// shareCard is the static name and alt of this page's card: the area's own, the
// page's own, else the home card. The name is "" for a language with no cards.
func (p PageData) shareCard() (name, alt string) {
	dir := "og/" + p.Lang + "/"
	if p.Area != nil {
		if n := dir + p.Area.Slug + ".png"; ogCards[n] {
			return n, strings.ReplaceAll(p.T("seo.card_alt"), "{name}", p.Area.Name)
		}
	} else if c, ok := pageCards[p.RequestPath]; ok && ogCards[dir+"page-"+c.name+".png"] {
		return dir + "page-" + c.name + ".png", strings.ReplaceAll(p.T("seo.page_card_alt"), "{name}", p.T(c.heading))
	}
	if n := dir + "page-home.png"; ogCards[n] {
		return n, p.T("seo.image_alt")
	}
	return "", p.T("seo.image_alt")
}

// OGLocale is this page's og:locale, in the seo.locale key's og-style form
// ("bg_BG", not "bg").
func (p PageData) OGLocale() string { return p.T("seo.locale") }

// OGLocaleAlternates is og:locale:alternate for every OTHER served language,
// mirroring LangLinks/Alternates: the set is whatever catalogues loaded, not a
// hardcoded pair.
func (p PageData) OGLocaleAlternates() []string {
	langs := p.pageLangs()
	out := make([]string, 0, len(langs))
	for _, lang := range langs {
		if lang == p.Lang {
			continue
		}
		out = append(out, p.cat.T(lang, "seo.locale"))
	}
	return out
}

// MetricsAttr and MetricLabelsAttr are the comma-joined form of Metrics and
// MetricLabels that the switcher island's data-metrics / data-metric-labels
// attributes carry. Joined here, not in the template, so the same rule that
// splits them back apart in web/src/lib/metrics.js (parseMetricList) has one
// counterpart on this side, not a {{range}} loop reproducing it.
func (p PageData) MetricsAttr() string      { return strings.Join(p.Metrics, ",") }
func (p PageData) MetricLabelsAttr() string { return strings.Join(p.MetricLabels, ",") }
func (p PageData) MetricUnitsAttr() string  { return strings.Join(p.MetricUnits, ",") }
func (p PageData) PeriodsAttr() string      { return strings.Join(p.Periods, ",") }
func (p PageData) PeriodLabelsAttr() string { return strings.Join(p.PeriodLabels, ",") }

// PeriodShortLabelsAttr is the phone segmented control's labels (24h, 7d).
func (p PageData) PeriodShortLabelsAttr() string { return strings.Join(p.PeriodShortLabels, ",") }

// areaMeasuredMetrics is the metric keys the chart offers for this one area:
// the default metric first if this area measures it, then whichever of the
// rest this area actually reports, in canonical order — the same rule
// AreaReadouts cells by, including the default: a menu entry that cannot
// plot is worse than one fewer entry. Kept separate from
// Metrics/MetricLabels/MetricUnits above, which are the site's whole
// vocabulary (what the top switcher and the map offer) — a metric this area
// has no sensor for still belongs on those, but a menu entry for it on the
// chart would ask the API for a series it can never return.
//
// Nil for an area with no measured metric at all: the chart still mounts
// (data-metric keeps naming the site default, for the heading and the
// fetch), but with no menu to offer, and a fetch for an unmeasured metric
// resolves through the chart's own existing failed-fetch path to its
// unavailable message — no second "no metrics" string is needed.
func (p PageData) areaMeasuredMetrics() []string {
	if p.Area == nil {
		return nil
	}
	out := make([]string, 0, len(p.Metrics))
	if _, ok := p.Area.Values[p.DefaultMetric]; ok {
		out = append(out, p.DefaultMetric)
	}
	for _, m := range p.Metrics {
		if m == p.DefaultMetric {
			continue
		}
		if _, ok := p.Area.Values[m]; ok {
			out = append(out, m)
		}
	}
	return out
}

// AreaMetricsAttr, AreaMetricLabelsAttr and AreaMetricUnitsAttr are the
// area-scoped counterpart to MetricsAttr/MetricLabelsAttr/MetricUnitsAttr,
// comma-joined the same way. The chart island's own metric menu reads these,
// not the global lists.
func (p PageData) AreaMetricsAttr() string { return strings.Join(p.areaMeasuredMetrics(), ",") }

func (p PageData) AreaMetricLabelsAttr() string {
	metrics := p.areaMeasuredMetrics()
	labels := make([]string, len(metrics))
	for i, m := range metrics {
		labels[i] = p.T("metric." + m)
	}
	return strings.Join(labels, ",")
}

func (p PageData) AreaMetricUnitsAttr() string {
	metrics := p.areaMeasuredMetrics()
	units := make([]string, len(metrics))
	for i, m := range metrics {
		units[i] = p.T("unit." + m)
	}
	return strings.Join(units, ",")
}

// AreaTier is the wording for what an aggregate on this page covers — a
// province or a city. The chart's heading is composed in the browser from the
// metric, the period and this, so it has to arrive as its own string; the
// readouts strip uses the same two keys for the same reason.
func (p PageData) AreaTier() string {
	if p.Area != nil {
		switch p.Area.Kind {
		case "city", "town":
			return p.T("area.tier_city")
		case "neighbourhood":
			return p.T("area.tier_district")
		}
	}
	return p.T("areas.tier")
}

// HasBasemap reports whether the page renders basemap tiles, which is what
// makes the footer's ODbL credit required — and, when false, wrong.
func (p PageData) HasBasemap() bool { return p.BasemapStyleURL != "" }

// TilesOrigin is the scheme and host of the basemap, for a preconnect hint,
// or empty when no basemap is configured.
func (p PageData) TilesOrigin() string {
	if !p.HasBasemap() {
		return ""
	}
	u, err := url.Parse(p.BasemapStyleURL)
	if err != nil || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

// AttributionURL looks up the licence URL api.Attributions() publishes for a
// source, so the footer's links cannot drift from what /api/v1/meta reports.
// It panics on an unknown source: html/template recovers a panicking template
// function into an execution error, which is safer for a licence-required
// link than silently rendering a dead href.
func (p PageData) AttributionURL(source string) string {
	for _, a := range api.Attributions(true) {
		if a.Source == source {
			return a.URL
		}
	}
	panic(fmt.Sprintf("web: no attribution for source %q", source))
}

// Path prefixes an in-site path with the current language, so every link in a
// template stays in the language the reader chose. A template that hardcoded
// "/area/…" would silently drop an English reader back to Bulgarian.
func (p PageData) Path(path string) string {
	if p.Lang == i18n.DefaultLang {
		return path
	}
	if path == "/" {
		return "/" + p.Lang + "/"
	}
	return "/" + p.Lang + path
}

func (p PageData) CanonicalURL() string { return p.BaseURL + p.Path(p.RequestPath) }

// OnPath reports whether the page being rendered IS the given route, so the
// masthead can mark the current tab. Compared against RequestPath, which is
// language-stripped — the English reader of /en/areas is on /areas.
func (p PageData) OnPath(path string) bool { return p.RequestPath == path }

// LangPrefix is Path's prefix on its own — "" for the default language,
// "/<lang>" otherwise — rendered into the map island as data-lang-prefix.
//
// The island needs it because the language set is data: no expression in the
// browser can tell whether the first path segment is a language or a page, so
// the client cannot derive what the server already knows. Without it, a click
// on a marker returns a non-default reader to the default language.
func (p PageData) LangPrefix() string {
	if p.Lang == i18n.DefaultLang {
		return ""
	}
	return "/" + p.Lang
}

// LangLinks is the switcher: one entry per served language, in the catalogue's
// display order, each pointing at the SAME page in that language.
//
// A list rather than the old binary "other language" link, because the served
// set is whatever catalogues loaded — dropping de.json into i18n.dir adds a
// third link here with no code change. The current language is included and
// marked rather than filtered out, so the switcher does not change width when a
// reader switches, and a template can render it as the selected item.
func (p PageData) LangLinks() []langLink {
	langs := p.cat.Languages()
	out := make([]langLink, 0, len(langs))
	for _, lang := range langs {
		path := p.RequestPath
		if p.AltLangs != nil && p.AltFallbackPath != "" && !slices.Contains(p.AltLangs, lang) {
			path = p.AltFallbackPath
		}
		other := PageData{Lang: lang, RequestPath: path, BaseURL: p.BaseURL}
		out = append(out, langLink{
			Lang:    lang,
			URL:     other.BaseURL + other.Path(path),
			Name:    p.cat.T(lang, "lang.name"),
			Code:    p.cat.T(lang, "lang.code"),
			Flag:    p.flagURL(lang),
			Current: lang == p.Lang,
		})
	}
	return out
}

func (p PageData) Alternates() []alternate {
	langs := p.pageLangs()
	if p.AltLangs != nil && len(langs) < 2 {
		return nil
	}
	out := make([]alternate, 0, len(langs))
	for _, lang := range langs {
		other := PageData{Lang: lang, RequestPath: p.RequestPath, BaseURL: p.BaseURL}
		out = append(out, alternate{Lang: lang, URL: other.BaseURL + other.Path(p.RequestPath)})
	}
	return out
}

// pageLangs is the languages this page exists in: AltLangs when set, else all.
func (p PageData) pageLangs() []string {
	if p.AltLangs != nil {
		return p.AltLangs
	}
	return p.cat.Languages()
}

// XDefaultURL is the default-language alternate, which the head names x-default
// as the sitemap does. Empty when no served language is the default.
func (p PageData) XDefaultURL() string {
	for _, a := range p.Alternates() {
		if a.Lang == i18n.DefaultLang {
			return a.URL
		}
	}
	return ""
}

func (p PageData) GeneratedAtISO() string { return p.GeneratedAt.UTC().Format(time.RFC3339) }

func (p PageData) GeneratedAtHuman() string {
	return p.GeneratedAt.UTC().Format("2006-01-02 15:04 UTC")
}

// Static is the URL for a hand-written static file, carrying the hash of what
// is currently embedded, so an edit cannot be served from a stale cache.
func (p PageData) Static(name string) string { return p.static.URL(name) }

// FooterArea is one city link in the footer.
type FooterArea struct{ Slug, Name string }

// footerCityCount is how many cities the footer's Explore column lists.
const footerCityCount = 4

// footerAreas picks the cities with the most sensors from the snapshot, so the
// slugs are the ones the area pages route on. Ties break by slug for a stable page.
func (rr *Renderer) footerAreas(lang string) []FooterArea {
	return rr.citiesBySensors(lang, footerCityCount)
}

// Year is the current year for the footer's copyright line.
func (p PageData) Year() int { return p.Now.Year() }

// SourceIssuesURL is where the footer's Contact link goes until an email is chosen.
func (p PageData) SourceIssuesURL() string { return sourceRepoURL + "/issues" }

// RZIEnabled reports sea.rzi.enabled, the flag the collector and the importer
// check before they ingest anything. The /licences item and the legend line
// follow it, so the site never names a source it does not show.
func (p PageData) RZIEnabled() bool { return p.rzi.Enabled }

// RZIPage is one RHI result page: the catalogue key of its label and the
// configured address.
type RZIPage struct {
	LabelKey string
	URL      string
}

// RZIPages lists the three RHI result pages from sea.rzi.*.page_url, so the
// addresses are written once, in the config.
func (p PageData) RZIPages() []RZIPage {
	return []RZIPage{
		{"sea.source.rzi_varna", p.rzi.Varna.PageURL},
		{"sea.source.rzi_burgas", p.rzi.Burgas.PageURL},
		{"sea.source.rzi_dobrich", p.rzi.Dobrich.PageURL},
	}
}

// SourceLicenceURL is the repository's LICENSE file.
func (p PageData) SourceLicenceURL() string { return sourceRepoURL + "/blob/master/LICENSE" }

// SourceRepoURL is the public repository; templates take it from here so the
// address is written once (jsonld.go).
func (p PageData) SourceRepoURL() string { return sourceRepoURL }

// FeedbackLink is the survey URL for this page's language, or "" when no survey
// is configured. Templates wrap every survey element in {{with .FeedbackLink}}
// or {{if .FeedbackLink}}, so an unset URL renders nothing. The survey offers
// BG and EN only, so every page language except the default maps to en. Only
// ?lang= is ever sent.
func (p PageData) FeedbackLink() string {
	if p.feedbackURL == "" {
		return ""
	}
	u, err := url.Parse(p.feedbackURL)
	if err != nil {
		return ""
	}
	lang := "en"
	if p.Lang == i18n.DefaultLang {
		lang = "bg"
	}
	u.RawQuery = url.Values{"lang": {lang}}.Encode()
	return u.String()
}

// newPageData builds the common fields for one request.
func (rr *Renderer) newPageData(lang, path string, generatedAt time.Time) PageData {
	// CanonicalMetrics is sorted, not map-ordered — see its own doc comment —
	// so this order is stable across requests and processes; the switcher's
	// server test pins the exact string it produces.
	metrics := upstream.CanonicalMetrics()
	labels := make([]string, len(metrics))
	units := make([]string, len(metrics))
	for i, m := range metrics {
		labels[i] = rr.cat.T(lang, "metric."+m)
		units[i] = rr.cat.T(lang, "unit."+m)
	}
	// Same shape for the chart's periods: the vocabulary comes from the config,
	// the labels from the catalogue, and the two ride as parallel lists the
	// island reads by index.
	periodLabels := make([]string, len(rr.periodNames))
	periodShort := make([]string, len(rr.periodNames))
	for i, p := range rr.periodNames {
		periodLabels[i] = rr.cat.T(lang, "period."+p)
		periodShort[i] = rr.cat.T(lang, "period.short."+p)
	}
	return PageData{
		Lang: lang, RequestPath: path,
		BaseURL: rr.baseURL, GeneratedAt: generatedAt, Now: time.Now(),
		cat: rr.cat, sofiaLoc: rr.sofiaLoc, pollMinutes: rr.pollMinutes,
		Assets:          rr.assets,
		static:          rr.static,
		BasemapStyleURL: rr.basemapStyleURL,
		FooterAreas:     rr.footerAreas(lang),
		FacebookURL:     rr.social.FacebookURL,
		rzi:             rr.rzi,
		rateLimit:       rr.rateLimit,
		feedbackURL:     rr.feedbackURL,
		alertKey:        rr.alertKey,
		LinkedInURL:     rr.social.LinkedInURL,

		NoDataColour:        rr.frontend.NoDataColour,
		UnscaledColour:      rr.frontend.UnscaledColour,
		MarkerStrokeColour:  rr.frontend.MarkerStrokeColour,
		MarkerLabelColour:   rr.frontend.MarkerLabelColour,
		EmptyBasemapColour:  rr.frontend.EmptyBasemapColour,
		HexOpacity:          rr.frontend.HexOpacity,
		ChartLineColour:     rr.frontend.ChartLineColour,
		ChartCompareColour:  rr.frontend.ChartCompareColour,
		ChartSeriesColours:  rr.frontend.ChartSeriesColours,
		ChartCompareColours: rr.frontend.ChartCompareColours,
		SeaClassColours:     rr.frontend.SeaClassColours,
		ZoomCity:            rr.frontend.ZoomCity,
		ZoomSensor:          rr.frontend.ZoomSensor,
		DefaultMetric:       rr.defaultMetric,
		DefaultPeriod:       rr.defaultPeriod,
		DefaultZoom:         rr.frontend.DefaultZoom,
		DefaultLon:          rr.frontend.DefaultLon,
		DefaultLat:          rr.frontend.DefaultLat,
		Metrics:             metrics,
		MetricLabels:        labels,
		MetricUnits:         units,
		Periods:             rr.periodNames,
		PeriodLabels:        periodLabels,
		PeriodShortLabels:   periodShort,
	}
}

// pageCacheControl is what a SUCCESSFUL page render carries.
//
// max-age=0 with an ETag, not a TTL: a page names the content-hashed bundle it
// loads, so a cached page pins a whole deploy's worth of frontend. Revalidation
// is a 304 against the ETag below, which costs one render and no body.
//
// A page is entity-keyed at /{lang}/area/{slug} and still public, unlike the
// entity-keyed JSON endpoints. That is safe for two specific reasons, and it
// stops being safe if either changes: the page exposes nothing beyond what the
// already-public /api/v1/areas aggregate carries — no sensor coordinates, no
// per-sensor detail — and it never calls ObserveArea, so an edge cache serving
// it cannot hide an observation the breadth counter was relying on. If this page
// ever grows sensor-level data, or starts feeding the breadth counter, it must
// become private like /api/v1/area/{slug}/sensors.
const pageCacheControl = "public, max-age=0, must-revalidate"

// render executes one page.
//
// Rendered into a buffer first, then copied out. Writing straight to the
// ResponseWriter means a template error halfway through leaves a truncated page
// under a 200 that has already been committed — the client sees a broken page
// and the status says everything is fine.
func (rr *Renderer) render(w http.ResponseWriter, r *http.Request, status int, page string, data PageData) {
	t, ok := rr.pages[page]
	if !ok {
		rr.writePlain(w, http.StatusInternalServerError)
		return
	}

	var buf strings.Builder
	if err := t.ExecuteTemplate(&buf, "base", data); err != nil {
		// Do not fall back to rendering the error page through the same broken
		// machinery; emit fixed plain text instead.
		rr.writePlain(w, http.StatusInternalServerError)
		return
	}

	body := buf.String()

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	// Cacheability is decided HERE, from the status, rather than trusted from
	// whatever the caller left in the header.
	//
	// It used to be an unconditional "public, max-age=150" set at this point,
	// which silently overwrote the "no-store" RenderError had already set one
	// call frame up — so rendered 404 and 503 pages were edge-cacheable for 150
	// seconds. The 503 is the damaging one: a transient no-snapshot window (a
	// restart, a failed poll) got pinned at the edge and served to every visitor
	// for 150 s after the process was healthy again, turning a blip into an
	// outage.
	//
	// Deriving it from the status rather than fixing the call order is
	// deliberate: ordering is a convention a future caller can break silently,
	// while an error status simply cannot be marked cacheable from here.
	if status == http.StatusOK {
		w.Header().Set("Cache-Control", pageCacheControl)
	} else {
		w.Header().Set("Cache-Control", "no-store")
	}
	w.Header().Set("Vary", "Accept-Encoding")

	// The ETag is what makes max-age=0 cheap, and it is only set on a 200: an
	// error page is no-store, so a validator for it would be a cache key for a
	// response no cache may keep.
	if status == http.StatusOK {
		sum := sha256.Sum256([]byte(body))
		etag := `"` + hex.EncodeToString(sum[:])[:16] + `"`
		w.Header().Set("ETag", etag)
		if matchesETag(r.Header.Get("If-None-Match"), etag) {
			w.WriteHeader(http.StatusNotModified)
			return
		}
	}

	w.WriteHeader(status)
	_, _ = w.Write([]byte(body))
}

// matchesETag reports whether an If-None-Match header covers etag.
//
// "*" matches anything, and the header may carry a list; a weak validator
// ("W/...") compares equal to its strong form, which is what a proxy that
// weakened the tag on the way out will send back.
func matchesETag(header, etag string) bool {
	for _, candidate := range strings.Split(header, ",") {
		candidate = strings.TrimSpace(candidate)
		if candidate == "*" || strings.TrimPrefix(candidate, "W/") == etag {
			return true
		}
	}
	return false
}

func (rr *Renderer) writePlain(w http.ResponseWriter, status int) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write([]byte("Internal server error.\n"))
}

// RenderError renders the error page in the request's language.
//
// kind is "not_found", "unavailable" or "internal" — a fixed set, so the keys
// it builds always exist in the catalogue.
func (rr *Renderer) RenderError(w http.ResponseWriter, r *http.Request, status int, kind string) {
	lang, path := rr.cat.LangFromPath(r.URL.Path)
	data := rr.newPageData(lang, path, time.Time{})
	data.TitleKey = "error." + kind + ".title"
	data.BodyKey = "error." + kind + ".body"
	data.Title = data.T(data.TitleKey) + titleBrandSep + data.T("seo.title_brand")
	// Never indexed and never a canonical target: base.gohtml drops
	// canonical/alternate/OG tags for this page and emits robots noindex
	// instead — see OpenProject #605's error-page audit finding.
	data.NoIndex = true
	// The restart notice asks the client to come back and reloads itself.
	// Other errors are final, so they send neither.
	if kind == "unavailable" {
		w.Header().Set("Retry-After", "30")
		data.RefreshSeconds = 20
	}
	// No Cache-Control set here: render derives it from the status, so an error
	// page is no-store by construction. Setting it here as well was how the
	// overwrite bug hid — it looked handled at this level and was undone below.
	rr.render(w, r, status, "error", data)
}

// AboutStep is the data one Getting started card renders from: the page data
// (for T, Static, Lang) plus the card name that keys its copy and images.
type AboutStep struct {
	PageData
	Name string
}

// Step returns the data for the "about-step" template, since templates cannot
// build a struct of their own.
func (p PageData) Step(name string) AboutStep { return AboutStep{PageData: p, Name: name} }

// involvedLink is the target and link text for one {placeholder} in the
// about.involved.body sentence.
type involvedLink struct{ Href, Label string }

// involvedPart is one run of the sentence: plain Text, or a link when Href is
// set (Text is then the link text). Text is always a plain string, so the
// template escapes it and translated copy never becomes trusted HTML.
type involvedPart struct{ Text, Href string }

// involvedParts splits body on {name} placeholders found in links. A
// placeholder with no entry stays in the text as written.
func involvedParts(body string, links map[string]involvedLink) []involvedPart {
	var parts []involvedPart
	rest := body
	for {
		start := strings.IndexByte(rest, '{')
		if start < 0 {
			break
		}
		end := strings.IndexByte(rest[start:], '}')
		if end < 0 {
			break
		}
		link, ok := links[rest[start+1:start+end]]
		if !ok {
			// Not ours: keep the brace as text and carry on after it.
			parts = append(parts, involvedPart{Text: rest[:start+1]})
			rest = rest[start+1:]
			continue
		}
		if start > 0 {
			parts = append(parts, involvedPart{Text: rest[:start]})
		}
		parts = append(parts, involvedPart{Text: link.Label, Href: link.Href})
		rest = rest[start+end+1:]
	}
	if rest != "" {
		parts = append(parts, involvedPart{Text: rest})
	}
	return parts
}

// AboutNoteParts is about.station.note with {terms} turned into the link.
func (p PageData) AboutNoteParts() []involvedPart {
	return involvedParts(p.T("about.station.note"), map[string]involvedLink{
		"terms": {Href: p.Path("/terms"), Label: p.T("about.station.terms")},
	})
}

// LicencesAPIParts is licences.api with {terms} as a link to the terms page.
func (p PageData) LicencesAPIParts() []involvedPart {
	return involvedParts(p.T("licences.api"), map[string]involvedLink{
		"terms": {Href: p.Path("/terms"), Label: p.T("licences.api.terms")},
	})
}

// OpenDataLicenceParts is opendata.licence.body with {licences} as a link.
func (p PageData) OpenDataLicenceParts() []involvedPart {
	return involvedParts(p.T("opendata.licence.body"), map[string]involvedLink{
		"licences": {Href: p.Path("/licences"), Label: p.T("terms.licences.link")},
	})
}

// OpenDataFair is opendata.fair.body with its numbers read from ratelimit.*,
// so the copy cannot drift from the limits the server enforces.
func (p PageData) OpenDataFair() string {
	num := func(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }
	rl := p.rateLimit
	return strings.NewReplacer(
		"{api_rps}", num(rl.API.PerSecond),
		"{series_rps}", num(rl.Series.PerSecond),
		"{areas}", strconv.Itoa(rl.Enumerate.AreasPerWindow),
		"{sensors}", strconv.Itoa(rl.Enumerate.SensorsPerWindow),
		"{minutes}", strconv.Itoa(int(rl.Enumerate.RetryAfter/time.Minute)),
	).Replace(p.T("opendata.fair.body"))
}

// TermsLicencesParts is terms.licences.body with {licences} as a link.
func (p PageData) TermsLicencesParts() []involvedPart {
	return involvedParts(p.T("terms.licences.body"), map[string]involvedLink{
		"licences": {Href: p.Path("/licences"), Label: p.T("terms.licences.link")},
	})
}

// TermsPrivacyParts is terms.privacy.body with {privacy} and {about} as links.
func (p PageData) TermsPrivacyParts() []involvedPart {
	return involvedParts(p.T("terms.privacy.body"), map[string]involvedLink{
		"privacy": {Href: p.Path("/privacy"), Label: p.T("terms.privacy.link")},
		"about":   {Href: p.Path("/about") + "#privacy", Label: p.T("terms.privacy.about_link")},
	})
}

// TermsContactParts is terms.contact.body with {issues} as the GitHub link.
func (p PageData) TermsContactParts() []involvedPart {
	return involvedParts(p.T("terms.contact.body"), map[string]involvedLink{
		"issues": {Href: p.SourceIssuesURL(), Label: p.T("terms.contact.issues")},
	})
}

// InvolvedParts is the about.involved.body sentence with {repo} and {issues}
// turned into the two links.
func (p PageData) InvolvedParts() []involvedPart {
	return involvedParts(p.T("about.involved.body"), map[string]involvedLink{
		"repo":   {Href: p.SourceRepoURL(), Label: p.T("about.involved.repo")},
		"issues": {Href: p.SourceRepoURL() + "/issues", Label: p.T("about.involved.issues")},
	})
}
