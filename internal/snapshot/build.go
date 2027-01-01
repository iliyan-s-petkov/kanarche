package snapshot

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"sort"
	"time"

	"kanarche.eu/internal/store"
	"kanarche.eu/internal/upstream"
)

// countryKinds and cityKinds define the two choropleth tiers from Phase 1 §7.1.
// The country tier is oblasti only — 28 shapes, ~4 KB. The regional tier adds
// cities and Sofia's districts.
var (
	countryKinds = []string{"oblast"}
	cityKinds    = []string{"city", "town", "neighbourhood"}
)

// areaPayload is the choropleth wire format: one entry per area, aggregate
// values only, and — deliberately — no sensor coordinates. That omission is the
// anti-extraction property from Phase 1 §7.1: the low-zoom response that every
// visitor fetches cannot be assembled into a sensor list.
type areaPayload struct {
	GeneratedAt time.Time          `json:"generated_at"`
	Areas       []areaPayloadEntry `json:"areas"`
}

// withoutGeneratedAt clears the build timestamp so identical areas hash
// identically across builds.
func (p areaPayload) withoutGeneratedAt() any {
	p.GeneratedAt = time.Time{}
	return p
}

var _ canonicalisable = areaPayload{}

type areaPayloadEntry struct {
	Slug   string  `json:"slug"`
	Kind   string  `json:"kind"`
	NameBG string  `json:"name_bg"`
	NameEN string  `json:"name_en"`
	Lon    float64 `json:"lon"`
	Lat    float64 `json:"lat"`
	Zoom   int     `json:"zoom"`
	// Stations, not devices: one per address, matching the markers the map
	// draws for this area. The wire name is unchanged — a station is what a
	// reader calls a sensor — but the number is a count of places.
	SensorCount int                `json:"sensor_count"`
	Covered     bool               `json:"covered"`
	Values      map[string]float64 `json:"values"`
	// "community" or "eea": whose readings Values holds. "eea" means the area
	// has no citizen reading and shows the official median.
	HeadlineSource string `json:"headline_source,omitempty"`
	// Per metric, for the mixed area whose CO is official and PM citizen.
	HeadlineSources map[string]string `json:"headline_sources,omitempty"`
	// Exactly one of the two is ever set, and neither appears for an
	// uncovered area. Source names the one network; BySource breaks out several.
	Source   string                 `json:"source,omitempty"`
	BySource map[string]SourceEntry `json:"by_source,omitempty"`
}

// sensorPayload is columnar (Phase 1 §7.3): each field named once, values in
// parallel arrays. Roughly 40 % smaller than row-per-sensor before compression,
// gzips better because same-typed values are adjacent, and it is the shape
// MapLibre's typed arrays want.
type sensorPayload struct {
	GeneratedAt time.Time     `json:"generated_at"`
	Sensors     sensorColumns `json:"sensors"`
}

// withoutGeneratedAt clears the build timestamp so identical sensor readings
// hash identically across builds.
func (p sensorPayload) withoutGeneratedAt() any {
	p.GeneratedAt = time.Time{}
	return p
}

var _ canonicalisable = sensorPayload{}

type sensorColumns struct {
	ID      []int64   `json:"id"`
	Type    []string  `json:"type"`
	Lon     []float64 `json:"lon"`
	Lat     []float64 `json:"lat"`
	Quality []string  `json:"quality"`
	// Flags is, per sensor, the metrics whose newest reading carries an unusable
	// flag, mapped to that flag. Same length as ID; {} for a healthy sensor.
	// Quality is only the worst flag across metrics and cannot say which failed.
	Flags []map[string]string `json:"flags"`
	// Faulty is, per sensor, the metrics store.RefreshFaulty's 24h rule marks
	// faulty. Same length as ID; [] for a healthy sensor.
	Faulty [][]string `json:"faulty"`
	// Station names the physical site each sensor stands at — see stationIDs.
	// Same length as ID, and for a sensor standing alone it is that sensor's
	// own id.
	Station []int64 `json:"station"`
	// Measures names, per sensor, the metrics that piece of hardware measures.
	// Same length as ID.
	//
	// The metric columns below cannot answer that on their own: every canonical
	// metric gets a column for every sensor, so a null in the temperature
	// column means BOTH "an SDS011 has no thermometer" and "the thermometer's
	// last reading was rejected as out of range". Those are different things to
	// tell a reader — one is a row that should not be on screen, the other is a
	// row that should say no reading right now — and this column is the only
	// thing that distinguishes them.
	Measures [][]string `json:"measures"`
	// FirstSeen and LastSeen are the device's lifetime as our ingest saw it —
	// not a registration date, which upstream does not publish. Same length as
	// ID. The panel prints them so a reader can tell a box that has reported
	// for two years from one that appeared this morning.
	// An official station's LastSeen is the time of its newest fresh measurement.
	FirstSeen []time.Time `json:"first_seen"`
	LastSeen  []time.Time `json:"last_seen"`
	// Metrics holds one column per canonical metric, each the same length as
	// ID. A nil entry means that sensor does not report that metric — which is
	// distinct from reporting zero, and must stay distinct: 0 µg/m³ is a
	// reading, absence is not.
	Metrics map[string][]*float64 `json:"-"`
	// Source is "sensor.community" or "eea", one per row, len(ID).
	Source []string `json:"source"`
	// EEA classification, empty strings for a sensor.community device. Each
	// len(ID).
	StationCode []string `json:"station_code"`
	StationName []string `json:"station_name"`
	StationType []string `json:"station_type"`
	StationArea []string `json:"station_area"`
}

// MarshalJSON flattens Metrics into sibling keys of the fixed columns, so the
// wire format is {"id":[…],"lon":[…],"P1":[…],"P2":[…]} rather than nesting the
// metrics under another object. Phase 1 §7.3's example payload has them as
// siblings, and Phase 3 reads them that way.
func (c sensorColumns) MarshalJSON() ([]byte, error) {
	out := map[string]any{
		"id":           c.ID,
		"type":         c.Type,
		"lon":          c.Lon,
		"lat":          c.Lat,
		"quality":      c.Quality,
		"flags":        c.Flags,
		"faulty":       c.Faulty,
		"station":      c.Station,
		"measures":     c.Measures,
		"first_seen":   c.FirstSeen,
		"last_seen":    c.LastSeen,
		"source":       c.Source,
		"station_code": c.StationCode,
		"station_name": c.StationName,
		"station_type": c.StationType,
		"station_area": c.StationArea,
	}
	for metric, col := range c.Metrics {
		out[metric] = col
	}
	return json.Marshal(out)
}

// Build reads everything the memory-backed endpoints need and prepares each
// response completely: JSON, gzip, ETag.
//
// now is passed in rather than read from the clock so a test can build twice
// with different timestamps and assert the ETag did not move.
//
// h supplies the default series combination (metric and window) rather than a
// separate config.Series argument, because the holder that will store this
// snapshot already carries it — Build and the snapshot it produces must agree
// on the same combination the holder was constructed with, and passing the
// holder itself is the only way that agreement cannot drift apart.
func Build(ctx context.Context, s *store.Store, h *Holder, now time.Time) (*Snapshot, error) {
	sensors, err := s.LatestSensors(ctx)
	if err != nil {
		return nil, fmt.Errorf("snapshot: sensors: %w", err)
	}
	roundSensorPositions(sensors)

	snap := &Snapshot{
		GeneratedAt: now,
		bodies:      &bodyCache{},
	}

	seriesBySlug, err := buildAreas(ctx, s, h, snap, now)
	if err != nil {
		return nil, err
	}

	if communitySilent(sensors) {
		if snap.communityDownSince, err = s.CommunityLastSeen(ctx); err != nil {
			slog.Warn("snapshot: community outage time unavailable", "error", err)
		}
	}
	if err := buildHexes(snap, sensors, now); err != nil {
		return nil, err
	}

	// The forecast overlay, read from our own table rather than fetched here:
	// the collector stores hourly rows every few hours and the ingest cycle runs
	// every five minutes. A failure is logged and leaves Wind empty rather than failing
	// the build — the PM map is the site, and an optional layer must not be
	// able to take it down. See docs/wind-overlay.md.
	if h.wind.Enabled {
		vectors, validAt, model, err := s.CurrentWind(ctx, now, WindGridKM)
		switch {
		case err != nil:
			slog.Warn("snapshot: wind unavailable", "error", err)
		case len(vectors) == 0:
			slog.Warn("snapshot: no wind forecast for the current hour", "valid_at", validAt)
		default:
			if snap.Wind, err = encode(windPayloadFrom(now, validAt, model, h.wind.ResolutionDeg, vectors)); err != nil {
				return nil, fmt.Errorf("snapshot: encode wind: %w", err)
			}
		}
	}

	if h.pollen.Enabled {
		if err := buildPollen(ctx, s, h, h.Load(), snap, now); err != nil {
			return nil, err
		}
	}

	buildDayMeans(ctx, s, snap, now)
	buildWHODays(ctx, s, h, snap, now)
	buildHourProfiles(ctx, s, h, snap, now)
	buildAirForecast(ctx, s.LatestAirForecast, h.Load(), snap)

	counts, err := s.AllAreaSeriesCounts(ctx, h.metric, now.Add(-h.window), false, h.bucket)
	if err != nil {
		return nil, fmt.Errorf("snapshot: area series counts: %w", err)
	}
	// The stamps outlive the process; without them every restart forgets when an
	// area last changed. A read failure leaves ChangedAt unknown, not wrong.
	stamps, err := s.AreaChanges(ctx)
	if err != nil {
		slog.Warn("snapshot: area change times unavailable", "error", err)
		stamps = nil
	}
	registry, err := s.OfficialStations(ctx)
	if err != nil {
		slog.Warn("snapshot: official station registry unavailable, listing only fresh stations", "error", err)
		registry = sensors
	}
	roundSensorPositions(registry)
	changed, err := buildSensors(snap, h, sensors, registry, seriesBySlug, counts, s.CoverageThreshold(), stamps, now)
	if err != nil {
		return nil, err
	}
	if err := s.SaveAreaChanges(ctx, changed); err != nil {
		slog.Warn("snapshot: area change times not saved", "error", err)
	}
	buildStationHistory(ctx, s, h.Load(), snap, now)

	// The animation history extends the snapshot currently being served, which
	// is what h holds until this build replaces it. On the first build after a
	// restart there is none, and the whole ring is read.
	if err := buildTimelapse(ctx, s, h.Load(), snap, now); err != nil {
		return nil, err
	}

	// Last, because a window is the live snapshot with some bodies replaced and
	// therefore needs the live one finished first.
	if err := buildWindows(ctx, s, snap, now); err != nil {
		return nil, err
	}

	return snap, nil
}

// buildAreas computes the two choropleth tiers (country, city), the combined
// area list, and the boundaries overlay, and populates snap.KnownSlugs. It
// returns the per-area series this cycle read, so buildSensors can reuse it
// rather than querying again.
func buildAreas(ctx context.Context, s *store.Store, h *Holder, snap *Snapshot, now time.Time) (map[string][]store.Point, error) {
	countryAggs, err := s.AreaAggregates(ctx, countryKinds)
	if err != nil {
		return nil, fmt.Errorf("snapshot: country tier: %w", err)
	}
	cityAggs, err := s.AreaAggregates(ctx, cityKinds)
	if err != nil {
		return nil, fmt.Errorf("snapshot: city tier: %w", err)
	}

	// One query for every area, not one per area: Build runs on the collector
	// pool (4 connections) and the neighbourhood import multiplies the area
	// count by an order of magnitude.
	seriesBySlug, err := s.AllAreaSeries(ctx, h.metric, now.Add(-h.window), false, h.bucket)
	if err != nil {
		return nil, fmt.Errorf("snapshot: area series: %w", err)
	}

	all := make([]store.AreaAggregate, 0, len(countryAggs)+len(cityAggs))
	all = append(all, countryAggs...)
	all = append(all, cityAggs...)

	// Areas change only on boundary import, so this is one query per build
	// cycle, not per area. A failure here must not take the rest of the
	// snapshot down with it — the parent/child link block simply renders
	// empty, same degradation as a missing Boundaries overlay.
	parents, err := s.AreaParents(ctx)
	if err != nil {
		slog.Warn("snapshot: area parents unavailable", "error", err)
		parents = nil
	}

	// Same degradation as the parents: a missing size drops the size sentences, not the page.
	sizes, err := s.AreaKm2(ctx)
	if err != nil {
		slog.Warn("snapshot: area sizes unavailable", "error", err)
		sizes = nil
	}

	snap.AreaSensors = make(map[string]Body, len(all))
	snap.AreaSeries = make(map[string]Body, len(all))
	snap.KnownSlugs = make(map[string]AreaMeta, len(all))

	for _, a := range all {
		metaSource, metaBySource := collapseSources(a.BySource)
		meta := AreaMeta{
			Slug: a.Slug, Kind: a.Kind, NameBG: a.NameBG, NameEN: a.NameEN,
			CentroidLon: a.CentroidLon, CentroidLat: a.CentroidLat,
			DefaultZoom: a.DefaultZoom, Covered: a.Covered, SensorCount: a.SensorCount,
			Values: a.Values, Source: metaSource, BySource: metaBySource,
			HeadlineSource:  a.HeadlineSource,
			HeadlineSources: a.HeadlineSources,
			ParentSlug:      parents[a.Slug], Km2: sizes[a.Slug],
		}
		snap.KnownSlugs[a.Slug] = meta
	}

	if snap.Overview, err = encode(areaPayloadFrom(now, countryAggs)); err != nil {
		return nil, fmt.Errorf("snapshot: encode overview: %w", err)
	}
	if snap.OverviewCity, err = encode(areaPayloadFrom(now, cityAggs)); err != nil {
		return nil, fmt.Errorf("snapshot: encode city overview: %w", err)
	}
	if snap.Areas, err = encode(areaPayloadFrom(now, all)); err != nil {
		return nil, fmt.Errorf("snapshot: encode areas: %w", err)
	}
	// The province outlines. A failure leaves Boundaries empty and logs rather
	// than failing the build: the overlay says which province you are looking
	// at, and losing it must not take the readings down with it.
	if boundaries, err := s.AreaBoundaries(ctx, countryKinds); err != nil {
		slog.Warn("snapshot: area boundaries unavailable", "error", err)
	} else if snap.Boundaries, err = encode(boundaryPayloadFrom(boundaries)); err != nil {
		return nil, fmt.Errorf("snapshot: encode boundaries: %w", err)
	}

	return seriesBySlug, nil
}

// communitySilent reports that no community sensor has a fresh reading, so the map shows official stations only.
func communitySilent(sensors []store.SensorReading) bool {
	return !slices.ContainsFunc(sensors, func(sr store.SensorReading) bool { return sourceOf(sr) == "sensor.community" })
}

// buildHexes bins sensors into every published hex tier and the point tier.
//
// sensors is the one fetch Build made, not a second query: the grid is a
// different view of the same cycle's readings, and a separate poller would
// both double the upstream load and let the two views disagree about what
// "now" means.
func buildHexes(snap *Snapshot, sensors []store.SensorReading, now time.Time) error {
	// Every tier is binned from the same sensors in the same cycle, so the
	// tiers agree about the ground rather than describing two different
	// moments. They are NOT nested — hexagons do not subdivide into hexagons,
	// so a coarse bin is not the union of the fine bins under it. What makes
	// serving several resolutions no more revealing than the finest one is that
	// the finest one is published outright; see HexResolutionKM.
	// Faulty metrics leave the medians and coverage; points keep them.
	usable := withoutFaulty(sensors)
	snap.coverage = coverageFrom(usable)
	snap.hexTiers = make(map[float64]hexPayload, len(HexTiersKM))
	for _, res := range HexTiersKM {
		p := hexPayloadFrom(now, usable, res)
		p.Coverage = snap.coverage
		p.CommunityDownSince = snap.communityDownSince
		snap.hexTiers[res] = p
	}
	var err error
	if snap.Hexes, err = encode(snap.hexTiers[HexResolutionKM]); err != nil {
		return fmt.Errorf("snapshot: encode hexes: %w", err)
	}
	snap.points = pointsFrom(sensors)
	snap.pointsIndex = buildBBoxIndex(snap.points)
	return nil
}

// minDayBuckets is how many coverage-gated 5-minute buckets six hours holds —
// buildDayRange's floor for publishing a 24h min/max at all. Derived from the
// holder's own bucket width rather than a literal 72, so it stays six hours if
// series.periods["24h"].bucket is ever retuned.
func minDayBuckets(bucket time.Duration) int {
	if bucket <= 0 {
		return 0
	}
	const window = 6 * time.Hour
	n := window / bucket
	if window%bucket != 0 {
		n++ // a bucket that does not divide 6h evenly rounds up, never down
	}
	return int(n)
}

// buildSensors groups the cycle's sensors by area and encodes the per-area
// sensor list and series. It is handed the readings rather than querying for
// its own: a second fetch would let this view and the grid's disagree about
// what "now" means.
func buildSensors(snap *Snapshot, h *Holder, sensors, registry []store.SensorReading, seriesBySlug map[string][]store.Point, counts map[string]map[time.Time]int, coverageThreshold int, stamps map[string]store.AreaChange, now time.Time) ([]store.AreaChange, error) {
	// Group sensors by area. A sensor in three nested areas appears in three
	// entries; that is correct, since each is a separate response.
	bySlug := make(map[string][]store.SensorReading, len(snap.KnownSlugs))
	for _, sr := range sensors {
		for _, slug := range sr.AreaSlugs {
			bySlug[slug] = append(bySlug[slug], sr)
		}
	}
	floor := minDayBuckets(h.bucket)
	// The registry names the stations inside each boundary; the fresh readings only say which report now.
	stationsIn := stationCodesByArea(registry)
	freshIn := stationCodesByArea(sensors)
	snap.Stations = officialStationsFrom(registry)
	snap.StationReadings = stationReadingsFrom(registry, sensors)
	for code, at := range snap.Stations {
		r := snap.StationReadings[code]
		r.Near = nearCitizenSensors(at, sensors)
		snap.StationReadings[code] = r
	}
	var err error
	if snap.OfficialStationsBody, err = encode(stationsPayloadFrom(now, registry, sensors)); err != nil {
		return nil, fmt.Errorf("snapshot: encode stations: %w", err)
	}
	var changed []store.AreaChange
	// Iterate the known areas, not bySlug, so every existing area gets an
	// entry — including empty ones. See TestBuildIncludesEmptyAreasInAreaSensors.
	for slug, meta := range snap.KnownSlugs {
		body, err := encode(sensorPayloadFrom(now, bySlug[slug]))
		if err != nil {
			return nil, fmt.Errorf("snapshot: encode sensors for %q: %w", slug, err)
		}
		snap.AreaSensors[slug] = body

		points := seriesBySlug[slug]
		seriesBody, err := encode(seriesPayloadFrom(slug, h.metric, points))
		if err != nil {
			return nil, fmt.Errorf("snapshot: encode series for %q: %w", slug, err)
		}
		snap.AreaSeries[slug] = seriesBody

		if meta.Covered {
			if day := buildDayRange(points, counts[slug], coverageThreshold, floor); day != nil {
				meta.Day = day
			}
		}
		meta.Stations = stationsIn[slug]
		meta.FreshStations = len(freshIn[slug])
		// After Day is set, so the 24h range counts as part of what the page shows.
		if stamps != nil {
			stamp := changeStamp(stamps, meta, now)
			meta.ChangedAt = stamp.ChangedAt
			if old, ok := stamps[slug]; !ok || old.Fingerprint != stamp.Fingerprint {
				changed = append(changed, stamp)
			}
		}
		snap.KnownSlugs[slug] = meta
	}
	snap.SensorLocations = sensorLocationsFrom(sensors, snap.KnownSlugs)
	return changed, nil
}

// buildDayRange is the 24h min/max of one area's median series, ignoring any
// bucket fewer than coverageThreshold sensors reported into — without that
// gate a single overnight sensor could set the day's headline extreme on an
// area that is otherwise well covered. Nil unless at least floor buckets
// survive the gate, so a mostly-silent day does not print a range built from a
// handful of scattered points.
func buildDayRange(points []store.Point, counts map[time.Time]int, coverageThreshold, floor int) *DayRange {
	var day DayRange
	for _, p := range points {
		if counts[p.Time] < coverageThreshold {
			continue
		}
		if day.Buckets == 0 || p.Value < day.Min {
			day.Min, day.MinAt = p.Value, p.Time
		}
		if day.Buckets == 0 || p.Value > day.Max {
			day.Max, day.MaxAt = p.Value, p.Time
		}
		day.Buckets++
		day.Points = append(day.Points, p)
	}
	if day.Buckets < floor {
		return nil
	}
	return &day
}

// collapseSources applies the hexes.go rule: one network is named by the
// scalar, several are broken out, none publishes nothing.
func collapseSources(by map[string]store.SourceAggregate) (string, map[string]SourceEntry) {
	if len(by) == 0 {
		return "", nil
	}
	if len(by) == 1 {
		for src := range by {
			return src, nil
		}
	}
	out := make(map[string]SourceEntry, len(by))
	for src, sa := range by {
		// A windowed row can name a network with no value inside the window.
		v := sa.Values
		if v == nil {
			v = map[string]float64{}
		}
		out[src] = SourceEntry{N: sa.N, Values: v}
	}
	return "", out
}

func areaPayloadFrom(now time.Time, aggs []store.AreaAggregate) areaPayload {
	p := areaPayload{GeneratedAt: now, Areas: make([]areaPayloadEntry, 0, len(aggs))}
	for _, a := range aggs {
		values := a.Values
		if values == nil {
			values = map[string]float64{}
		}
		source, bySource := collapseSources(a.BySource)
		p.Areas = append(p.Areas, areaPayloadEntry{
			Slug: a.Slug, Kind: a.Kind, NameBG: a.NameBG, NameEN: a.NameEN,
			Lon: a.CentroidLon, Lat: a.CentroidLat, Zoom: a.DefaultZoom,
			SensorCount: a.SensorCount, Covered: a.Covered, Values: values,
			HeadlineSource: a.HeadlineSource, HeadlineSources: a.HeadlineSources,
			Source: source, BySource: bySource,
		})
	}
	return p
}

func sensorPayloadFrom(now time.Time, sensors []store.SensorReading) sensorPayload {
	n := len(sensors)
	cols := sensorColumns{
		ID:        make([]int64, 0, n),
		Type:      make([]string, 0, n),
		Lon:       make([]float64, 0, n),
		Lat:       make([]float64, 0, n),
		Quality:   make([]string, 0, n),
		Flags:     make([]map[string]string, 0, n),
		Faulty:    make([][]string, 0, n),
		Measures:  make([][]string, 0, n),
		FirstSeen: make([]time.Time, 0, n),
		LastSeen:  make([]time.Time, 0, n),
		Station:   stationIDs(sensors),
		Metrics:   make(map[string][]*float64),

		Source:      make([]string, 0, n),
		StationCode: make([]string, 0, n),
		StationName: make([]string, 0, n),
		StationType: make([]string, 0, n),
		StationArea: make([]string, 0, n),
	}
	// Every canonical metric gets a column of exactly n entries, present or
	// not. A ragged payload — where P2 has 40 entries and pressure has 3 — has
	// no way to say which sensor a value belongs to.
	metrics := upstream.CanonicalMetrics()
	for _, m := range metrics {
		cols.Metrics[m] = make([]*float64, 0, n)
	}

	for _, sr := range sensors {
		cols.ID = append(cols.ID, sr.SensorID)
		cols.Type = append(cols.Type, sr.SensorType)
		cols.Lon = append(cols.Lon, sr.Lon)
		cols.Lat = append(cols.Lat, sr.Lat)
		cols.Quality = append(cols.Quality, sr.Quality)
		flags := sr.Flags
		if flags == nil {
			flags = map[string]string{}
		}
		cols.Flags = append(cols.Flags, flags)
		faulty := sr.Faulty
		if faulty == nil {
			faulty = []string{}
		}
		cols.Faulty = append(cols.Faulty, faulty)
		cols.Measures = append(cols.Measures, measuresOf(sr, metrics))
		cols.FirstSeen = append(cols.FirstSeen, sr.FirstSeen)
		cols.LastSeen = append(cols.LastSeen, sr.LastSeen)
		cols.Source = append(cols.Source, sr.Source)
		cols.StationCode = append(cols.StationCode, sr.StationCode)
		cols.StationName = append(cols.StationName, sr.StationName)
		cols.StationType = append(cols.StationType, sr.StationType)
		cols.StationArea = append(cols.StationArea, sr.StationArea)
		for _, m := range metrics {
			if v, ok := sr.Values[m]; ok {
				value := v
				cols.Metrics[m] = append(cols.Metrics[m], &value)
			} else {
				cols.Metrics[m] = append(cols.Metrics[m], nil)
			}
		}
	}
	return sensorPayload{GeneratedAt: now, Sensors: cols}
}

// measuresOf is the metrics one device measures, in the canonical order.
//
// The store's answer is every metric with a fresh reading of any quality; this
// filters it to the canonical set (the same set the columns are built from, so
// the client can never be told about a metric it has no column for) and adds
// anything present in Values but missing from it — a usable value the device
// did not also report as measured would otherwise be a reading the panel
// refuses to show.
//
// A device the store has no Measures for at all — a row written before the
// column existed — falls back to what it has values for, which is the old
// behaviour minus the phantom rows.
func measuresOf(sr store.SensorReading, canonical []string) []string {
	reported := make(map[string]bool, len(sr.Measures))
	for _, m := range sr.Measures {
		reported[m] = true
	}
	out := make([]string, 0, len(canonical))
	for _, m := range canonical {
		if _, has := sr.Values[m]; has || reported[m] {
			out = append(out, m)
		}
	}
	return out
}

// stationIDs answers, for each sensor and in the same order, which physical
// site it stands at.
//
// Upstream publishes a station as SEVERAL sensor ids at one address: the PM
// box (SDS011, SPS30, PMS5003) and the climate box (BME280, SHT3x) are
// separate devices with separate ids and identical published coordinates, each
// reporting only the metrics its own hardware measures. Nationwide that is 259
// sensors at 151 addresses. A map of one marker per id therefore draws the
// climate box exactly underneath the PM box, where nothing can click it, and
// the PM box's panel answers "no reading" for temperature, humidity and
// pressure that are being measured a metre away.
//
// Grouped on the exact published coordinate, not on a radius. Both devices of
// a pair carry the same position to the last digit, so exact equality catches
// every real pair; a radius would additionally merge devices at genuinely
// different addresses on the same street, which is a claim about the data
// nobody made.
//
// The station's id is the SMALLEST member id, so the grouping does not depend
// on the order rows arrive in, and so the same site keeps the same id from one
// snapshot to the next for as long as that member reports.
func stationIDs(sensors []store.SensorReading) []int64 {
	lowest := make(map[stationKey]int64, len(sensors))
	for _, sr := range sensors {
		k := stationKeyOf(sr)
		if id, seen := lowest[k]; !seen || sr.SensorID < id {
			lowest[k] = sr.SensorID
		}
	}
	out := make([]int64, 0, len(sensors))
	for _, sr := range sensors {
		out = append(out, lowest[stationKeyOf(sr)])
	}
	return out
}

// seriesPayloadFrom converts store points to the wire shape.
//
// The slices are allocated with make even when there are no points: a nil slice
// marshals to `null`, and a charting library handed null throws instead of
// drawing an empty axis.
func seriesPayloadFrom(slug, metric string, points []store.Point) SeriesPayload {
	p := SeriesPayload{
		Slug:   slug,
		Metric: metric,
		Period: DefaultSeriesPeriod,
		Hourly: false,
		Times:  make([]time.Time, 0, len(points)),
		Values: make([]float64, 0, len(points)),
	}
	for _, pt := range points {
		p.Times = append(p.Times, pt.Time)
		p.Values = append(p.Values, pt.Value)
	}
	return p
}

// encode serialises, gzips, and hashes one payload.
//
// The ETag is the SHA-256 of the JSON body with GeneratedAt zeroed out first.
// Hashing the timestamped body would change the ETag every cycle even when no
// value moved, invalidating every cached copy five minutes after it was stored
// — which defeats the edge cache entirely on a dataset that changes slowly.
func encode(payload canonicalisable) (Body, error) {
	withTime, err := json.Marshal(payload)
	if err != nil {
		return Body{}, err
	}

	etagSource, err := json.Marshal(zeroGeneratedAt(payload))
	if err != nil {
		return Body{}, err
	}
	sum := sha256.Sum256(etagSource)

	var buf bytes.Buffer
	zw, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err != nil {
		return Body{}, err
	}
	if _, err := zw.Write(withTime); err != nil {
		return Body{}, err
	}
	if err := zw.Close(); err != nil {
		return Body{}, err
	}

	return Body{
		JSON: withTime,
		Gzip: buf.Bytes(),
		// Quoted, as RFC 9110 requires. A bare hex string is not a valid
		// entity-tag and intermediaries are free to ignore it.
		ETag: `"` + hex.EncodeToString(sum[:]) + `"`,
	}, nil
}

// canonicalisable is implemented by every payload type encode hashes for its
// ETag. withoutGeneratedAt returns a copy with the build timestamp cleared (or
// unchanged, for a payload that carries none), so identical data hashes
// identically across builds.
//
// encode takes this interface rather than any: a payload type that forgets
// the method fails to compile at its call site, instead of silently falling
// through to a hash that includes the timestamp.
type canonicalisable interface {
	withoutGeneratedAt() any
}

// zeroGeneratedAt returns a copy of the payload with its timestamp cleared,
// for hashing only.
func zeroGeneratedAt(payload canonicalisable) any {
	return payload.withoutGeneratedAt()
}

// changeStamp returns the area's change stamp: the stored time while the
// fingerprint of what the page shows is unchanged, now once it differs or the
// area has no stamp yet.
func changeStamp(stamps map[string]store.AreaChange, meta AreaMeta, now time.Time) store.AreaChange {
	fp := fingerprint(meta)
	if old, ok := stamps[meta.Slug]; ok && old.Fingerprint == fp {
		return old
	}
	return store.AreaChange{Slug: meta.Slug, Fingerprint: fp, ChangedAt: now}
}

// fingerprint hashes the page content at display precision. Values are whole
// numbers and the sensor count is left out, so a median wobbling by tenths
// every cycle does not count as the page changing.
func fingerprint(meta AreaMeta) string {
	type content struct {
		Slug, Kind, NameBG, NameEN, ParentSlug, Source, HeadlineSource string
		HeadlineSources                                                map[string]string
		Covered                                                        bool
		Values                                                         map[string]float64
		Sources                                                        []string
		DayMin, DayMax                                                 *float64
	}
	c := content{
		Slug: meta.Slug, Kind: meta.Kind, NameBG: meta.NameBG, NameEN: meta.NameEN,
		ParentSlug: meta.ParentSlug, Source: meta.Source, Covered: meta.Covered,
		HeadlineSource:  meta.HeadlineSource,
		HeadlineSources: meta.HeadlineSources,
		Values:          make(map[string]float64, len(meta.Values)),
	}
	for m, v := range meta.Values {
		c.Values[m] = math.Round(v)
	}
	for src := range meta.BySource {
		c.Sources = append(c.Sources, src)
	}
	sort.Strings(c.Sources)
	if meta.Day != nil {
		lo, hi := math.Round(meta.Day.Min), math.Round(meta.Day.Max)
		c.DayMin, c.DayMax = &lo, &hi
	}
	// Marshal sorts map keys, so the encoding is stable.
	raw, _ := json.Marshal(c)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// roundSensorPositions is the one place served sensor positions are rounded,
// to three decimals (about 100 m). Everything built from sensors reads these.
func roundSensorPositions(sensors []store.SensorReading) {
	for i := range sensors {
		sensors[i].Lon = math.Round(sensors[i].Lon*1000) / 1000
		sensors[i].Lat = math.Round(sensors[i].Lat*1000) / 1000
	}
}
