package store

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"kanarche.eu/internal/db"
)

// usableQuality is the quality filter every published aggregate applies.
// 'no_neighbours' is usable: it records that the spatial-outlier check had
// nothing to compare against, not that the reading failed it. Excluding it
// would silently drop every rural sensor.
var usableQuality = []string{"ok", "no_neighbours"}

// HeadlineSource values.
const (
	HeadlineCommunity = "community"
	HeadlineOfficial  = "eea"
)

// SourceAggregate is one network's own station count and median per metric.
// json tags because it is scanned straight out of a jsonb object.
type SourceAggregate struct {
	N      int                `json:"n"`
	Values map[string]float64 `json:"values"`
}

type AreaAggregate struct {
	Slug        string
	Kind        string
	NameBG      string
	NameEN      string
	CentroidLon float64
	CentroidLat float64
	DefaultZoom int
	// SensorCount counts distinct STATIONS with a usable, fresh reading — one
	// per address, not per device. Upstream publishes one address as several
	// sensor ids (a particulate box and a climate box; see snapshot.stationIDs),
	// and the map draws one marker per address, so counting ids made the card
	// say 44 over a map with 27 dots on it.
	//
	// It is also the number the coverage threshold is applied to, and stations
	// are the right basis for it: three devices bolted to one balcony are one
	// place, and painting a whole oblast from them is exactly what the threshold
	// exists to refuse.
	SensorCount int
	// Values is the headline median per metric: the citizen median at the
	// station threshold, else the official one, else no entry (see
	// perAreaCTE). Covered is SensorCount at the threshold or some metric on
	// the official median, so a covered area can lack a metric.
	Values  map[string]float64
	Covered bool
	// HeadlineSource summarises whose readings Values holds: HeadlineCommunity
	// when any metric is a citizen median, HeadlineOfficial when all are
	// official, "" when there is no value.
	HeadlineSource string
	// HeadlineSources is the same per metric: a metric only an official
	// station reports is "eea" even when the area's PM headline is "community".
	HeadlineSources map[string]string
	// Each contributing network's own figures, keyed "sensor.community" or
	// "eea". Empty for an uncovered area.
	BySource map[string]SourceAggregate
	// ParentSlug is the containing area (a city for a neighbourhood, an
	// oblast for a city), or "" for an oblast. Filled in by the caller from
	// AreaParents, not by this query — see AreaParents.
	ParentSlug string
}

// The CTEs are named fragments rather than one string because the same area
// aggregate is asked two questions: what is the reading NOW, and what was the
// figure over the last day or week (see window.go). Only the per-area
// summary changes between them — the freshness rule, the coverage rule and
// the projection must not, or the two answers would disagree about which areas
// exist and how many stations they have.
// freshnessPredicate admits a reading under whichever cutoff applies to its
// source. $1 is the wider official cutoff so the index range scan keeps a single
// lower bound; the second parameter tightens it back for community devices.
// Source is read off the sensor id rather than joined from sensor: migration
// 00012 constrains 'eea' and the 9e9 id range to mean the same thing, and the
// join would run per reading row.
const freshnessPredicate = `r.time >= $1
       AND (r.sensor_id >= %d OR r.time >= $%d)`

// latestCTE feeds the area summaries, so faulty pairs are left out here; the
// marker query (latestSensorsCTE) keeps them and reports them instead.
func latestCTE(communityCutoff int) string {
	return fmt.Sprintf(`
latest AS (
    SELECT DISTINCT ON (r.sensor_id, r.metric)
           r.sensor_id, r.metric, r.value
      FROM reading r
     WHERE `+freshnessPredicate+`
       AND r.quality = ANY($2::quality_flag[])
       AND `+notFaulty+`
     ORDER BY r.sensor_id, r.metric, r.time DESC
)`, OfficialSensorIDFloor, communityCutoff)
}

// cutoffs are the two freshness bounds, official first — the order the queries
// bind them in.
func (s *Store) cutoffs() (official, community time.Time) {
	now := time.Now().UTC()
	return now.Add(-s.cfg.OfficialFreshnessWindow), now.Add(-s.cfg.FreshnessWindow)
}

// officialCutoff is the freshness bound an official reading must meet to count as now.
func (s *Store) officialCutoff() time.Time {
	official, _ := s.cutoffs()
	return official
}

// perAreaCTE is the headline median, built from per_area_source so the live
// and windowed queries share it. Reference-grade and low-cost data are not
// blended: the citizen median is the headline, and a metric with too few
// citizen stations falls back to the official median. Both figures stay in
// per_area_source either way.
func perAreaCTE(thresholdParam int) string {
	return fmt.Sprintf(`
per_area AS (
    -- Per (area, metric): 1) citizen stations >= threshold: citizen median.
    -- 2) else a fresh official station: official median. 3) else nothing.
    SELECT ps.slug, ps.source, ps.metric, ps.avg_value
      FROM per_area_source ps
     WHERE (ps.source = '%[1]s' AND ps.stations >= $%[3]d)
        OR (ps.source = '%[2]s'
            AND NOT EXISTS (SELECT 1 FROM per_area_source c
                             WHERE c.slug = ps.slug AND c.metric = ps.metric
                               AND c.source = '%[1]s' AND c.stations >= $%[3]d))
)`, communitySource, officialSource, thresholdParam)
}

const coverageCTE = `
coverage AS (
    -- Distinct published coordinates, not distinct sensor ids: the pair of
    -- devices at one address is one station, one marker on the map and one
    -- thing to count. Exact equality on the coordinate, the same rule
    -- snapshot.stationIDs groups markers by, so the count and the map cannot
    -- disagree.
    SELECT slug, count(*) AS stations
      FROM (SELECT DISTINCT a.slug,
                   ST_X(s.location::geometry) AS lon,
                   ST_Y(s.location::geometry) AS lat
              FROM area a
              JOIN area_sensor asx ON asx.area_slug = a.slug
              JOIN latest l        ON l.sensor_id = asx.sensor_id
              JOIN sensor s        ON s.sensor_id = asx.sensor_id
             WHERE a.kind = ANY($3::text[])) sites
     GROUP BY slug
)`

// The two network keys of AreaAggregate.BySource.
const (
	communitySource = "sensor.community"
	officialSource  = "eea"
)

// sourceExpr reads the network off the sensor id. Migration 00012 constrains
// 'eea' and the 9e9 id range to mean the same thing, so no join is needed.
var sourceExpr = fmt.Sprintf(`CASE WHEN l.sensor_id >= %d THEN '%s' ELSE '%s' END`,
	OfficialSensorIDFloor, officialSource, communitySource)

// perAreaSourceCTE is the per-area median split by network. valueCol is l.value live and
// w.value windowed; extraJoin brings the window in.
func perAreaSourceCTE(valueCol, extraJoin string) string {
	return `
per_area_source AS (
    SELECT a.slug, ` + sourceExpr + ` AS source, l.metric,
           percentile_cont(0.5) WITHIN GROUP (ORDER BY ` + valueCol + `) AS avg_value,
           -- Stations, not devices: the same distinct-coordinate rule as coverageCTE.
           count(DISTINCT (ST_X(s.location::geometry), ST_Y(s.location::geometry))) AS stations
      FROM area a
      JOIN area_sensor asx ON asx.area_slug = a.slug
      JOIN latest l        ON l.sensor_id = asx.sensor_id
      JOIN sensor s        ON s.sensor_id = asx.sensor_id
` + extraJoin + `
     WHERE a.kind = ANY($3::text[])
     -- The expression, not the alias: sensor has its own source column.
     GROUP BY a.slug, ` + sourceExpr + `, l.metric
)`
}

// coverageSourceCTE is coverageCTE split by network, under the same
// distinct-coordinate rule.
var coverageSourceCTE = `
coverage_source AS (
    SELECT slug, source, count(*) AS stations
      FROM (SELECT DISTINCT a.slug, ` + sourceExpr + ` AS source,
                   ST_X(s.location::geometry) AS lon,
                   ST_Y(s.location::geometry) AS lat
              FROM area a
              JOIN area_sensor asx ON asx.area_slug = a.slug
              JOIN latest l        ON l.sensor_id = asx.sensor_id
              JOIN sensor s        ON s.sensor_id = asx.sensor_id
             WHERE a.kind = ANY($3::text[])) sites
     GROUP BY slug, source
)`

var areaAggregateSelect = `
SELECT a.slug, a.kind, a.name_bg, a.name_en,
       ST_X(a.centroid::geometry), ST_Y(a.centroid::geometry), a.default_zoom,
       COALESCE(c.stations, 0),
       COALESCE(
           (SELECT jsonb_object_agg(p.metric, round(p.avg_value::numeric, 2))
              FROM per_area p WHERE p.slug = a.slug),
           '{}'::jsonb),
       COALESCE(
           (SELECT jsonb_object_agg(cs.source, jsonb_build_object(
                       'n', cs.stations,
                       'values', COALESCE(
                           (SELECT jsonb_object_agg(ps.metric, round(ps.avg_value::numeric, 2))
                              FROM per_area_source ps
                             WHERE ps.slug = cs.slug AND ps.source = cs.source),
                           '{}'::jsonb)))
              FROM coverage_source cs WHERE cs.slug = a.slug),
           '{}'::jsonb),
       COALESCE(
           (SELECT CASE WHEN bool_or(p.source = '` + communitySource + `') THEN '` + HeadlineCommunity + `'
                        WHEN bool_or(p.source = '` + officialSource + `') THEN '` + HeadlineOfficial + `' END
              FROM per_area p WHERE p.slug = a.slug),
           ''),
       COALESCE(
           (SELECT jsonb_object_agg(p.metric, CASE p.source WHEN '` + communitySource + `' THEN '` + HeadlineCommunity + `'
                                                            ELSE '` + HeadlineOfficial + `' END)
              FROM per_area p WHERE p.slug = a.slug),
           '{}'::jsonb)
  FROM area a
  LEFT JOIN coverage c ON c.slug = a.slug
 WHERE a.kind = ANY($3::text[])
 ORDER BY a.slug`

var areaAggregateSQL = "WITH" + latestCTE(4) + "," +
	perAreaSourceCTE("l.value", "") + "," + perAreaCTE(5) + "," + coverageCTE + "," + coverageSourceCTE +
	areaAggregateSelect

// AreaAggregates returns one row per area of the requested kinds, including
// areas with no sensors at all. Areas below CoverageThreshold come back with
// Covered false and an empty Values map — the filtering happens here, once, so
// no handler can forget it.
//
// kinds is passed as a bound text[] parameter, never interpolated. A slug or
// kind reaching SQL as text is the legacy application's injection bug.
func (s *Store) AreaAggregates(ctx context.Context, kinds []string) ([]AreaAggregate, error) {
	official, community := s.cutoffs()

	rows, err := s.pool.Query(ctx, areaAggregateSQL, official, usableQuality, kinds, community, s.cfg.CoverageThreshold)
	if err != nil {
		return nil, fmt.Errorf("store: area aggregates: %w", err)
	}
	return s.scanAreaAggregates(rows)
}

// hasOfficialHeadline reports whether some metric took the official median
// (rule 2): that covers an area the citizen threshold alone would not.
func hasOfficialHeadline(headlines map[string]string) bool {
	for _, src := range headlines {
		if src == HeadlineOfficial {
			return true
		}
	}
	return false
}

// scanAreaAggregates reads the projection areaAggregateSelect produces. Shared
// with the windowed query (window.go) so the coverage rule is applied in one
// place: a handler that got the threshold from one path and not the other would
// publish a number for an area the other path refuses to speak about.
func (s *Store) scanAreaAggregates(rows pgx.Rows) ([]AreaAggregate, error) {
	defer rows.Close()

	var out []AreaAggregate
	for rows.Next() {
		var a AreaAggregate
		var values map[string]float64
		var bySource map[string]SourceAggregate
		var headline string
		var headlines map[string]string
		if err := rows.Scan(&a.Slug, &a.Kind, &a.NameBG, &a.NameEN,
			&a.CentroidLon, &a.CentroidLat, &a.DefaultZoom,
			&a.SensorCount, &values, &bySource, &headline, &headlines); err != nil {
			return nil, fmt.Errorf("store: scan area aggregate: %w", err)
		}
		a.Covered = a.SensorCount >= s.cfg.CoverageThreshold || hasOfficialHeadline(headlines)
		if a.Covered {
			a.Values = values
			a.BySource = bySource
			a.HeadlineSource = headline
			a.HeadlineSources = headlines
		} else {
			// Explicitly empty, not the scanned map. An uncovered area must
			// carry no number anywhere downstream — a handler that checked
			// Covered but serialised Values anyway would leak it.
			a.Values = map[string]float64{}
			a.BySource = map[string]SourceAggregate{}
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: area aggregates rows: %w", err)
	}
	return out, nil
}

type SensorReading struct {
	SensorID   int64
	SensorType string
	Lon        float64
	Lat        float64
	AreaSlugs  []string
	// Country is the ISO 3166-1 alpha-2 code of the boundary that admitted
	// this sensor at ingest. Empty for rows written before the column existed.
	Country string
	// Quality is the worst flag on the newest row of any metric; Values carry
	// the newest USABLE row, so a real value beside a rejecting flag is normal.
	Quality string
	Values  map[string]float64
	// Flags maps a metric to its newest row's flag when that flag is not usable
	// (see quality.Flag.Usable). Empty for a healthy sensor; Quality alone cannot
	// say which metric failed.
	Flags map[string]string
	// Faulty names the metrics this device is faulty for over the configured
	// window (see RefreshFaulty). Its values still appear in Values.
	Faulty []string
	// Measures names the metrics this device produced a fresh reading for, of
	// any quality — what the hardware measures, as opposed to Values, which is
	// what it currently has a USABLE reading for. The two differ exactly when a
	// reading was rejected by the quality filter, and telling them apart is
	// what lets a panel say "no reading right now" about a metric this device
	// does measure while saying nothing at all about one it does not.
	Measures []string
	// FirstSeen and LastSeen are this device's lifetime AS OUR INGEST SAW IT:
	// when we first wrote it down and when upstream last published it. Neither
	// is a registration date — sensor.community does not publish one, and the
	// panel must not call ours one. For an official station LastSeen is the time of
	// its newest fresh measurement.
	FirstSeen time.Time
	LastSeen  time.Time
	// Source is "sensor.community" or "eea"; the map layer control filters on
	// it and the sensor panel displays it.
	Source string
	// StationCode, StationName, StationType and StationArea are the EEA
	// classification, empty for a sensor.community device.
	StationCode string
	StationName string
	StationType string
	StationArea string
}

// Same split as the area CTEs above, and for the same reason: window.go asks
// this question over a window instead of over the latest reading, and only the
// value expression may differ. Identity, quality and the measures list are the
// live answer in both, so a marker does not change colour rules, or appear and
// disappear, depending on which window the reader picked.
// latest is the newest USABLE row per sensor and metric and feeds Values;
// measured is the newest row of any quality and feeds Measures and Quality.
func latestSensorsCTE(communityCutoff int) string {
	return fmt.Sprintf(`
latest AS (
    SELECT DISTINCT ON (r.sensor_id, r.metric)
           r.sensor_id, r.metric, r.value, r.time
      FROM reading r
     WHERE `+freshnessPredicate+`
       AND r.quality = ANY($2::quality_flag[])
     ORDER BY r.sensor_id, r.metric, r.time DESC
),
measured AS (
    SELECT DISTINCT ON (r.sensor_id, r.metric)
           r.sensor_id, r.metric, r.quality, r.time
      FROM reading r
     WHERE `+freshnessPredicate+`
     ORDER BY r.sensor_id, r.metric, r.time DESC
)`, OfficialSensorIDFloor, communityCutoff, OfficialSensorIDFloor, communityCutoff)
}

// sensorsSelect is the projection, parameterised by where the published number
// comes from: valueExpr is what gets rounded into the values object, and
// extraJoin lets the windowed variant bring its own averages alongside latest.
// Both are package literals — nothing a caller supplies reaches this.
func sensorsSelect(valueExpr, extraJoin string) string {
	return strings.NewReplacer(":value", valueExpr, ":join", extraJoin).
		Replace(latestSensorsProjection)
}

const latestSensorsProjection = `
SELECT s.sensor_id, s.sensor_type,
       ST_X(s.location::geometry), ST_Y(s.location::geometry),
       COALESCE(s.country_code, ''),
       COALESCE(
           (SELECT array_agg(asx.area_slug ORDER BY asx.area_slug)
              FROM area_sensor asx WHERE asx.sensor_id = s.sensor_id),
           ARRAY[]::text[]),
       -- The worst flag on any of this sensor's metrics, so one bad metric
       -- marks the sensor rather than being averaged away. The FILTER excludes
       -- 'ok' rows before max() runs, so any surviving non-ok flag wins; only
       -- if every metric is 'ok' does max() see nothing and COALESCE to 'ok'.
       COALESCE(max(m.quality::text) FILTER (WHERE m.quality <> 'ok'), 'ok'),
       -- The NOT NULL half of the filter matters only for the windowed variant,
       -- where a device with a live reading can still have no rollup row inside
       -- the window. jsonb_object_agg accepts a null value happily and would
       -- publish "P1": null, which is neither a reading nor an absence.
       jsonb_object_agg(l.metric, round((:value)::numeric, 2))
           FILTER (WHERE l.metric IS NOT NULL AND (:value) IS NOT NULL),
       -- From measured, unlike the values above: a metric whose latest reading
       -- was rejected for quality is still a metric this device measures.
       array_agg(DISTINCT m.metric::text),
       s.first_seen,
       -- The EEA collector stamps last_seen with its own clock, so an official station's is its measurement time.
       CASE WHEN s.source = 'eea' THEN COALESCE(max(l.time), max(m.time)) ELSE s.last_seen END,
       s.source, COALESCE(s.station_code, ''), COALESCE(s.station_name, ''),
       COALESCE(s.station_type, ''), COALESCE(s.station_area, ''),
       -- Per-metric unusable flags; the usable pair is the same list as usableQuality.
       jsonb_object_agg(m.metric, m.quality::text)
           FILTER (WHERE m.quality <> ALL($2::quality_flag[])),
       COALESCE(
           (SELECT array_agg(f.metric ORDER BY f.metric)
              FROM sensor_faulty f WHERE f.sensor_id = s.sensor_id),
           ARRAY[]::text[])
  FROM sensor s
  JOIN measured m ON m.sensor_id = s.sensor_id
  LEFT JOIN latest l ON l.sensor_id = m.sensor_id AND l.metric = m.metric
:join
 GROUP BY s.sensor_id, s.sensor_type, s.location, s.country_code,
          s.first_seen, s.last_seen, s.source, s.station_code,
          s.station_name, s.station_type, s.station_area
 ORDER BY s.sensor_id`

var latestSensorsSQL = "WITH" + latestSensorsCTE(3) + sensorsSelect("l.value", "")

// LatestSensors returns one row per sensor with a fresh reading, carrying every
// usable metric value. Grouping happens in SQL: the naive join returns one row
// per sensor-metric pair, and a caller assembling those in Go is one forgotten
// map lookup away from emitting one marker per metric where one belongs.
func (s *Store) LatestSensors(ctx context.Context) ([]SensorReading, error) {
	official, community := s.cutoffs()

	rows, err := s.pool.Query(ctx, latestSensorsSQL, official, usableQuality, community)
	if err != nil {
		return nil, fmt.Errorf("store: latest sensors: %w", err)
	}
	return scanSensorReadings(rows)
}

const officialStationsSQL = `
SELECT s.sensor_id, ST_X(s.location::geometry), ST_Y(s.location::geometry), s.station_code,
       COALESCE(
           (SELECT array_agg(asx.area_slug ORDER BY asx.area_slug)
              FROM area_sensor asx WHERE asx.sensor_id = s.sensor_id),
           ARRAY[]::text[])
  FROM sensor s
 WHERE s.source = 'eea' AND s.active AND COALESCE(s.station_code, '') <> ''
   AND s.last_seen > now() - interval '30 days'
 ORDER BY s.sensor_id`

// OfficialStations is the station registry: every active EEA station seen in the last 30 days, with its areas, fresh or not.
// Only SensorID, Source, StationCode, Lon, Lat and AreaSlugs are set.
func (s *Store) OfficialStations(ctx context.Context) ([]SensorReading, error) {
	rows, err := s.pool.Query(ctx, officialStationsSQL)
	if err != nil {
		return nil, fmt.Errorf("store: official stations: %w", err)
	}
	defer rows.Close()
	var out []SensorReading
	for rows.Next() {
		sr := SensorReading{Source: "eea"}
		if err := rows.Scan(&sr.SensorID, &sr.Lon, &sr.Lat, &sr.StationCode, &sr.AreaSlugs); err != nil {
			return nil, fmt.Errorf("store: scan official station: %w", err)
		}
		out = append(out, sr)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: official stations rows: %w", err)
	}
	return out, nil
}

// CommunityLastSeen is when any community sensor last reported, or the zero time when there is none.
// A timestamp ahead of our clock is a wrong sensor clock and is ignored.
func (s *Store) CommunityLastSeen(ctx context.Context) (time.Time, error) {
	var at *time.Time
	err := s.pool.QueryRow(ctx,
		`SELECT max(last_seen) FROM sensor WHERE source = 'sensor.community' AND last_seen <= now()`).Scan(&at)
	if err != nil {
		return time.Time{}, fmt.Errorf("store: community last seen: %w", err)
	}
	if at == nil {
		return time.Time{}, nil
	}
	return at.UTC(), nil
}

// scanSensorReadings reads the projection sensorsSelect produces, for both the
// live and the windowed query.
func scanSensorReadings(rows pgx.Rows) ([]SensorReading, error) {
	defer rows.Close()

	var out []SensorReading
	for rows.Next() {
		var sr SensorReading
		var values map[string]float64
		var flags map[string]string
		if err := rows.Scan(&sr.SensorID, &sr.SensorType, &sr.Lon, &sr.Lat,
			&sr.Country, &sr.AreaSlugs, &sr.Quality, &values, &sr.Measures,
			&sr.FirstSeen, &sr.LastSeen, &sr.Source, &sr.StationCode,
			&sr.StationName, &sr.StationType, &sr.StationArea, &flags, &sr.Faulty); err != nil {
			return nil, fmt.Errorf("store: scan sensor: %w", err)
		}
		if values == nil {
			values = map[string]float64{}
		}
		sr.Values = values
		if flags == nil {
			flags = map[string]string{}
		}
		sr.Flags = flags
		out = append(out, sr)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: latest sensors rows: %w", err)
	}
	return out, nil
}

type Point struct {
	Time  time.Time
	Value float64
}

// SensorDay lists the sensors behind one area's value on one day.
type SensorDay struct {
	Time time.Time
	IDs  []int64
}

// citizenMark tags the per-sensor subquery citizenFirst rewrites. A bare
// "(SELECT" would also match notFaulty's.
const citizenMark = "/*citizen-first*/"

// citizenFirst keeps a series on the headline's side per partition: citizen
// sensors when the window has at least the threshold of citizen stations, else
// official sensors when one is fresh now, else no rows. A partition with no
// citizen sensor keeps its official history. part is spliced.
func citizenFirst(q, part string, thresholdParam, metricParam, cutoffParam int) string {
	const selectMark, aliasMark = citizenMark + "(SELECT", ") per_sensor"
	if strings.Count(q, selectMark) != 1 || strings.Count(q, aliasMark) != 1 {
		panic("store: citizenFirst needs exactly one " + selectMark + " and one " + aliasMark + " in the query")
	}
	open := `(WITH ps AS MATERIALIZED (SELECT`
	// The side is decided once per sensor, not once per sensor and bucket.
	// has_official is the headline's freshness: a reading newer than the official
	// cutoff. OFFSET 0 keeps the EXISTS one index probe per official sensor; without
	// it the planner hashes every fresh reading of the metric.
	closing := fmt.Sprintf(`), side AS (
	SELECT d.part,
	       count(DISTINCT (ST_X(sn.location::geometry), ST_Y(sn.location::geometry)))
	           FILTER (WHERE d.sensor_id < %[1]d) AS cit_stations,
	       bool_or(d.sensor_id >= %[1]d AND EXISTS (
	           SELECT 1 FROM reading r
	            WHERE r.sensor_id = d.sensor_id AND r.metric = $%[4]d
	              AND r.time >= $%[5]d::timestamptz
	              AND r.quality = ANY(%[6]s::quality_flag[])
	              AND `+notFaulty+` OFFSET 0)) AS has_official
	  FROM (SELECT DISTINCT %[2]s AS part, sensor_id FROM ps) d
	  JOIN sensor sn ON sn.sensor_id = d.sensor_id
	 GROUP BY d.part)
	SELECT ps.* FROM ps JOIN side ON side.part = %[2]s
	 WHERE (ps.sensor_id < %[1]d AND side.cit_stations >= $%[3]d::int)
	    OR (ps.sensor_id >= %[1]d AND side.cit_stations < $%[3]d::int
	        AND (side.has_official OR side.cit_stations = 0))) per_sensor`,
		OfficialSensorIDFloor, part, thresholdParam, metricParam, cutoffParam, qualityLiteral())
	q = strings.Replace(q, selectMark, open, 1)
	return strings.Replace(q, aliasMark, closing, 1)
}

// qualityLiteral is usableQuality as an SQL array literal; the values are constants.
func qualityLiteral() string {
	return "ARRAY['" + strings.Join(usableQuality, "','") + "']"
}

// bucketExpr is time_bucket with the width supplied as a query parameter rather
// than a literal. make_interval takes the seconds because pgx has no unambiguous
// mapping from time.Duration to interval, and an interval built from seconds is
// fixed-width — which is what time_bucket needs for a stable origin.
const bucketExpr = `time_bucket(make_interval(secs => $%d::double precision), %s)`

func bucketed(col string, param int) string {
	return fmt.Sprintf(bucketExpr, param, col)
}

var (
	rawSeriesSQL = `
SELECT ` + bucketed("time", 5) + ` AS b, avg(value) FROM reading
 WHERE sensor_id = $1 AND metric = $2 AND time >= $3
   AND quality = ANY($4::quality_flag[])
   AND ($6::timestamptz IS NULL OR time < $6)
 GROUP BY b
 ORDER BY b`

	// Weighted by sample_count so re-bucketing hours equals what raw readings would average.
	hourlySeriesSQL = `
SELECT ` + bucketed("bucket", 4) + ` AS b,
       COALESCE(sum(avg_value * sample_count) / NULLIF(sum(sample_count), 0), avg(avg_value))
  FROM reading_hourly
 WHERE sensor_id = $1 AND metric = $2 AND bucket >= $3
   AND ($5::timestamptz IS NULL OR bucket < $5)
 GROUP BY b
 ORDER BY b`
)

// SensorSeries returns a time series for one sensor and metric. hourly selects
// reading_hourly instead of reading.
//
// The caller decides which table, because the rule is a property of the
// requested period, not of the data: raw readings are retained 30 days
// (migration 00003), so any window reaching further back must come from
// reading_hourly or it silently returns a truncated series that looks complete.
// bucket is the resolution, a separate decision from hourly: hourly picks the
// table, bucket picks how many points come back.
//
// until is the exclusive upper bound, nil for "up to the newest reading" — a
// pointer because pgx sends nil as NULL, while a zero time.Time is the year 1.
func (s *Store) SensorSeries(ctx context.Context, sensorID int64, metric string, since time.Time, until *time.Time, hourly bool, bucket time.Duration) ([]Point, error) {
	// A transaction only so statement_timeout can be scoped: set_config's local
	// flag is transaction-scoped, and this read must not inherit the pool-wide
	// 15s. Rolled back rather than committed — nothing is written, and a rollback
	// of a read-only transaction is the cheaper of the two.
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("store: begin sensor series: %w", err)
	}
	defer tx.Rollback(ctx)

	if err := db.SetLocalStatementTimeout(ctx, tx, db.StatementTimeoutValue(s.seriesTimeout)); err != nil {
		return nil, fmt.Errorf("store: sensor series timeout: %w", err)
	}

	var rows pgx.Rows
	if hourly {
		rows, err = tx.Query(ctx, hourlySeriesSQL, sensorID, metric, since, bucket.Seconds(), until)
	} else {
		rows, err = tx.Query(ctx, rawSeriesSQL, sensorID, metric, since, usableQuality, bucket.Seconds(), until)
	}
	if err != nil {
		return nil, fmt.Errorf("store: sensor series: %w", err)
	}
	defer rows.Close()

	var out []Point
	for rows.Next() {
		var p Point
		if err := rows.Scan(&p.Time, &p.Value); err != nil {
			return nil, fmt.Errorf("store: scan point: %w", err)
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: sensor series rows: %w", err)
	}
	return out, nil
}

// areaRawSeriesSQL takes the median across the area's sensors within each time
// bucket. Each sensor is averaged to one value inside the bucket first, so a
// device reporting six times a minute gets one vote and not six.
//
// The median rather than the mean because one failed device reading in the
// hundreds is a spike the reader would take for weather. See perAreaCTE.
//
// The bucket is what makes this an aggregate. Grouping on the raw timestamp
// instead collapses nothing: sensors report asynchronously at second
// resolution, so equality on r.time almost never matches two rows. The result
// is one point per sensor per report, in timestamp order, which renders as a
// sawtooth a reader interprets as rapid air-quality swings rather than as
// sensors disagreeing.
//
// area_sensor carries area_slug directly (migration 00004) — there is no
// numeric area.id to join through.
// One row per sensor per bucket. Written once and composed into both the median
// series and the band below it, so the two can never bucket differently or
// disagree about which readings count.
var areaRawPerSensorSQL = citizenFirst(citizenMark+`(SELECT `+bucketed("r.time", 5)+` AS b, r.sensor_id, avg(r.value) AS v
          FROM reading r
          JOIN area_sensor asx ON asx.sensor_id = r.sensor_id
          JOIN area a          ON a.slug = asx.area_slug
         WHERE a.slug   = $1
           AND r.metric = $2
           AND r.time  >= $3
           AND r.quality = ANY($4::quality_flag[])
           AND ($6::timestamptz IS NULL OR r.time < $6)
           AND `+notFaulty+`
         GROUP BY b, r.sensor_id) per_sensor`, "true", 7, 2, 8)

var areaRawSeriesSQL = `
SELECT b, percentile_cont(0.5) WITHIN GROUP (ORDER BY v)
  FROM ` + areaRawPerSensorSQL + `
 GROUP BY b
 ORDER BY b`

// areaRawBandSQL adds the two extremes to the same median. min and max are the
// lowest and highest SENSOR in the bucket, each already averaged to one value by
// the subquery, so a device reporting six times a minute cannot be both the
// lowest and the highest reading of its own bucket.
var areaRawBandSQL = `
SELECT b, min(v), percentile_cont(0.5) WITHIN GROUP (ORDER BY v), max(v)
  FROM ` + areaRawPerSensorSQL + `
 GROUP BY b
 ORDER BY b`

// areaHourlySeriesSQL is the same over the rollup. reading_hourly carries no
// quality column — the rollup is built from readings that already passed the
// filter, so re-filtering here would be impossible AND unnecessary.
// Per-sensor step is weighted by sample_count; the median across sensors stays
// unweighted, one vote per sensor.
var areaHourlyPerSensorSQL = citizenFirst(citizenMark+`(SELECT `+bucketed("h.bucket", 4)+` AS b, h.sensor_id, COALESCE(sum(h.avg_value * h.sample_count) / NULLIF(sum(h.sample_count), 0), avg(h.avg_value)) AS v
          FROM reading_hourly h
          JOIN area_sensor asx ON asx.sensor_id = h.sensor_id
          JOIN area a          ON a.slug = asx.area_slug
         WHERE a.slug   = $1
           AND h.metric = $2
           AND h.bucket >= $3
           AND ($5::timestamptz IS NULL OR h.bucket < $5)
         GROUP BY b, h.sensor_id) per_sensor`, "true", 6, 2, 7)

var areaHourlySeriesSQL = `
SELECT b, percentile_cont(0.5) WITHIN GROUP (ORDER BY v)
  FROM ` + areaHourlyPerSensorSQL + `
 GROUP BY b
 ORDER BY b`

var areaHourlyBandSQL = `
SELECT b, min(v), percentile_cont(0.5) WITHIN GROUP (ORDER BY v), max(v)
  FROM ` + areaHourlyPerSensorSQL + `
 GROUP BY b
 ORDER BY b`

// allAreaRawSeriesSQL is areaRawSeriesSQL for EVERY area in one round trip.
//
// The per-area query exists for the database-backed fall-through, where the
// caller has named one slug. This one exists for snapshot.Build, which needs all
// of them at once: looping the per-area query would issue one query per area per
// ingest cycle — hundreds once neighbourhood boundaries are imported — against
// the collector pool's four connections.
//
// Grouped by (slug, bucket), so a sensor belonging to two areas contributes to
// both medians, and sensors reporting within one bucket produce one point.
// Ordered by slug then bucket, so the scan below can rely on time order within
// each slug without sorting afterwards.
//
// It must bucket on the same rule as areaRawSeriesSQL. The snapshot is built
// from this query and the fall-through is served by that one; if they disagree
// the same chart changes shape depending on whether the cache was warm.
var allAreaRawSeriesSQL = `
SELECT slug, b, percentile_cont(0.5) WITHIN GROUP (ORDER BY v)
  FROM ` + citizenFirst(citizenMark+`(SELECT a.slug, `+bucketed("r.time", 4)+` AS b, r.sensor_id, avg(r.value) AS v
          FROM reading r
          JOIN area_sensor asx ON asx.sensor_id = r.sensor_id
          JOIN area a          ON a.slug = asx.area_slug
         WHERE r.metric = $1
           AND r.time  >= $2
           AND r.quality = ANY($3::quality_flag[])
           AND `+notFaulty+`
         GROUP BY a.slug, b, r.sensor_id) per_sensor`, "slug", 6, 1, 7) + `
 GROUP BY slug, b
 ORDER BY slug, b
 LIMIT $5`

// allAreaHourlySeriesSQL is the same over the rollup. reading_hourly carries no
// quality column: the rollup is built from readings that already passed the
// filter.
var allAreaHourlySeriesSQL = `
SELECT slug, b, percentile_cont(0.5) WITHIN GROUP (ORDER BY v)
  FROM ` + allAreaHourlyPerSensorSQL + `
 GROUP BY slug, b
 ORDER BY slug, b
 LIMIT $4`

// allAreaDailySeriesSQL adds the sensors behind each bucket from $7 on, and NULL before it.
var allAreaDailySeriesSQL = `
SELECT slug, b, percentile_cont(0.5) WITHIN GROUP (ORDER BY v),
       array_agg(sensor_id) FILTER (WHERE b >= $7::timestamptz)
  FROM ` + allAreaHourlyPerSensorSQL + `
 GROUP BY slug, b
 ORDER BY slug, b
 LIMIT $4`

var allAreaHourlyPerSensorSQL = citizenFirst(citizenMark+`(SELECT a.slug, `+bucketed("h.bucket", 3)+` AS b, h.sensor_id, COALESCE(sum(h.avg_value * h.sample_count) / NULLIF(sum(h.sample_count), 0), avg(h.avg_value)) AS v
          FROM reading_hourly h
          JOIN area_sensor asx ON asx.sensor_id = h.sensor_id
          JOIN area a          ON a.slug = asx.area_slug
         WHERE h.metric = $1
           AND h.bucket >= $2
         GROUP BY a.slug, b, h.sensor_id) per_sensor`, "slug", 5, 1, 6)

// AllAreaSeriesRowLimit caps AllAreaSeries's row count; see
// README.md#allareaseriess-row-limit.
const AllAreaSeriesRowLimit = 200_000

// AllAreaSeries returns the area-mean series for one metric, keyed by slug;
// an area with no data in the window is simply absent from the map.
//
// It keeps the pool's default statement_timeout. The tighter series timeout
// protects the public /series endpoint; only snapshot.Build calls this, and a
// cancelled read here costs the whole snapshot.
func (s *Store) AllAreaSeries(ctx context.Context, metric string, since time.Time, hourly bool, bucket time.Duration) (map[string][]Point, error) {
	series, _, err := s.allAreaSeries(ctx, metric, since, nil, hourly, bucket, 0)
	return series, err
}

// WHODaysTimeout bounds the once-a-day year-long daily read; it is longer than seriesTimeout because it runs rarely.
const WHODaysTimeout = 120 * time.Second

// AllAreaDailySeries is AllAreaSeries over the hourly rollup with WHODaysTimeout instead of the series timeout.
// The second map lists the sensors behind each bucket from sensorsSince on.
func (s *Store) AllAreaDailySeries(ctx context.Context, metric string, since, sensorsSince time.Time, bucket time.Duration) (map[string][]Point, map[string][]SensorDay, error) {
	return s.allAreaSeries(ctx, metric, since, &sensorsSince, true, bucket, WHODaysTimeout)
}

// allAreaSeries runs under the pool's default statement_timeout when timeout is 0. sensorsSince needs hourly.
func (s *Store) allAreaSeries(ctx context.Context, metric string, since time.Time, sensorsSince *time.Time, hourly bool, bucket, timeout time.Duration) (map[string][]Point, map[string][]SensorDay, error) {
	// A transaction only so statement_timeout can be scoped: set_config's local
	// flag is transaction-scoped. Rolled back rather than committed — nothing is
	// written, and a rollback of a read-only transaction is the cheaper of the two.
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("store: begin all area series: %w", err)
	}
	defer tx.Rollback(ctx)

	if timeout > 0 {
		if err := db.SetLocalStatementTimeout(ctx, tx, db.StatementTimeoutValue(timeout)); err != nil {
			return nil, nil, fmt.Errorf("store: all area series timeout: %w", err)
		}
	}

	var rows pgx.Rows
	switch {
	case sensorsSince != nil:
		rows, err = tx.Query(ctx, allAreaDailySeriesSQL, metric, since, bucket.Seconds(), AllAreaSeriesRowLimit, s.cfg.CoverageThreshold, s.officialCutoff(), *sensorsSince)
	case hourly:
		rows, err = tx.Query(ctx, allAreaHourlySeriesSQL, metric, since, bucket.Seconds(), AllAreaSeriesRowLimit, s.cfg.CoverageThreshold, s.officialCutoff())
	default:
		rows, err = tx.Query(ctx, allAreaRawSeriesSQL, metric, since, usableQuality, bucket.Seconds(), AllAreaSeriesRowLimit, s.cfg.CoverageThreshold, s.officialCutoff())
	}
	if err != nil {
		return nil, nil, fmt.Errorf("store: all area series for %q: %w", metric, err)
	}
	defer rows.Close()

	out := make(map[string][]Point)
	sensors := make(map[string][]SensorDay)
	var n int
	for rows.Next() {
		var (
			slug string
			p    Point
			ids  []int64
		)
		dest := []any{&slug, &p.Time, &p.Value}
		if sensorsSince != nil {
			dest = append(dest, &ids)
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, nil, fmt.Errorf("store: scan all area series: %w", err)
		}
		out[slug] = append(out[slug], p)
		if len(ids) > 0 {
			sensors[slug] = append(sensors[slug], SensorDay{p.Time, ids})
		}
		n++
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	warnAtAllAreaSeriesRowLimit(n, metric)
	return out, sensors, nil
}

// warnAtAllAreaSeriesRowLimit logs a possible silent truncation; see
// README.md#allareaseriess-row-limit.
func warnAtAllAreaSeriesRowLimit(n int, metric string) {
	if n != AllAreaSeriesRowLimit {
		return
	}
	slog.Warn("all area series hit its row limit; result may be truncated",
		"metric", metric, "limit", AllAreaSeriesRowLimit)
}

// AreaSeries returns the area-mean time series for one metric.
//
// hourly selects the rollup. The caller decides, because only the caller knows
// the requested window — and raw readings are retained for 30 days, so a longer
// window queried against `reading` returns a silently truncated series rather
// than an error.
//
// until is the exclusive upper bound, nil for unbounded — as in SensorSeries.
func (s *Store) AreaSeries(ctx context.Context, slug, metric string, since time.Time, until *time.Time, hourly bool, bucket time.Duration) ([]Point, error) {
	// A transaction only so statement_timeout can be scoped: set_config's local
	// flag is transaction-scoped, and this read must not inherit the pool-wide
	// 15s. Rolled back rather than committed — nothing is written, and a rollback
	// of a read-only transaction is the cheaper of the two.
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("store: begin area series: %w", err)
	}
	defer tx.Rollback(ctx)

	if err := db.SetLocalStatementTimeout(ctx, tx, db.StatementTimeoutValue(s.seriesTimeout)); err != nil {
		return nil, fmt.Errorf("store: area series timeout: %w", err)
	}

	var rows pgx.Rows
	if hourly {
		rows, err = tx.Query(ctx, areaHourlySeriesSQL, slug, metric, since, bucket.Seconds(), until, s.cfg.CoverageThreshold, s.officialCutoff())
	} else {
		rows, err = tx.Query(ctx, areaRawSeriesSQL, slug, metric, since, usableQuality, bucket.Seconds(), until, s.cfg.CoverageThreshold, s.officialCutoff())
	}
	if err != nil {
		return nil, fmt.Errorf("store: area series for %q: %w", slug, err)
	}
	defer rows.Close()

	var points []Point
	for rows.Next() {
		var p Point
		if err := rows.Scan(&p.Time, &p.Value); err != nil {
			return nil, fmt.Errorf("store: scan area series: %w", err)
		}
		points = append(points, p)
	}
	return points, rows.Err()
}

// AreaBand is one bucket's spread across an area's sensors. Median is the same
// number AreaSeries returns for that bucket; Low and High are the quietest and
// the dirtiest sensor around it.
type AreaBand struct {
	Time   time.Time
	Low    float64
	Median float64
	High   float64
}

// AreaSeriesBand is AreaSeries with the extremes kept. Same window, same
// bucketing, same sensors — it answers "and how far apart were they" for a
// reader comparing one sensor against its neighbours.
//
// A separate method rather than a flag on AreaSeries: the two return different
// shapes, and the callers that want a plain median line (the snapshot builder
// among them) must not pay for two more aggregates.
func (s *Store) AreaSeriesBand(ctx context.Context, slug, metric string, since time.Time, until *time.Time, hourly bool, bucket time.Duration) ([]AreaBand, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("store: begin area band: %w", err)
	}
	defer tx.Rollback(ctx)

	if err := db.SetLocalStatementTimeout(ctx, tx, db.StatementTimeoutValue(s.seriesTimeout)); err != nil {
		return nil, fmt.Errorf("store: area band timeout: %w", err)
	}

	var rows pgx.Rows
	if hourly {
		rows, err = tx.Query(ctx, areaHourlyBandSQL, slug, metric, since, bucket.Seconds(), until, s.cfg.CoverageThreshold, s.officialCutoff())
	} else {
		rows, err = tx.Query(ctx, areaRawBandSQL, slug, metric, since, usableQuality, bucket.Seconds(), until, s.cfg.CoverageThreshold, s.officialCutoff())
	}
	if err != nil {
		return nil, fmt.Errorf("store: area band for %q: %w", slug, err)
	}
	defer rows.Close()

	var bands []AreaBand
	for rows.Next() {
		var b AreaBand
		if err := rows.Scan(&b.Time, &b.Low, &b.Median, &b.High); err != nil {
			return nil, fmt.Errorf("store: scan area band: %w", err)
		}
		bands = append(bands, b)
	}
	return bands, rows.Err()
}

// CoverageThreshold exposes the configured coverage floor to callers outside
// this package (snapshot's day-range gating), so the 3-sensor rule lives in
// one place instead of a second copy of the config value.
func (s *Store) CoverageThreshold() int { return s.cfg.CoverageThreshold }

// areaParentsSQL picks, for each non-oblast area, the area one tier up whose
// geometry it overlaps the most. Largest overlap AREA, not centroid-in-polygon:
// 14 of the 27 city boundaries are whole municipalities and Sofia's districts
// are concave, so a child's centroid can land outside its natural parent while
// still overlapping it more than any other candidate.
//
// The tier map (neighbourhood -> city, city and town -> oblast) is fixed in SQL rather
// than read from a column, because the area table has no such column and the
// two-tier hierarchy is a property of how this site's areas are imported, not
// of the data.
const areaParentsSQL = `
WITH tier AS (
    SELECT a.slug, a.kind,
           CASE a.kind WHEN 'neighbourhood' THEN 'city' WHEN 'city' THEN 'oblast' WHEN 'town' THEN 'oblast' END AS parent_kind
      FROM area a
),
overlap AS (
    SELECT t.slug AS slug, p.slug AS parent_slug,
           row_number() OVER (
               PARTITION BY t.slug
               ORDER BY ST_Area(ST_Intersection(c.geom, p.geom)) DESC
           ) AS rn
      FROM tier t
      JOIN area c ON c.slug = t.slug
      JOIN area p ON p.kind = t.parent_kind
     WHERE t.parent_kind IS NOT NULL
)
SELECT slug, parent_slug FROM overlap WHERE rn = 1`

// parentOverride pins a child's parent after the overlap pass. Bankya has 0%
// overlap with Sofia city and only a sliver of the Pernik municipality, so
// largest-overlap picks Pernik.
var parentOverride = map[string]string{"bankya": "sofia"}

// AreaParents returns the parent slug of every area that has one (every
// 'city', 'town' and 'neighbourhood'); an oblast, or a child with no overlapping
// candidate at all, is simply absent from the map.
func (s *Store) AreaParents(ctx context.Context) (map[string]string, error) {
	rows, err := s.pool.Query(ctx, areaParentsSQL)
	if err != nil {
		return nil, fmt.Errorf("store: area parents: %w", err)
	}
	defer rows.Close()

	out := make(map[string]string)
	for rows.Next() {
		var slug, parent string
		if err := rows.Scan(&slug, &parent); err != nil {
			return nil, fmt.Errorf("store: scan area parent: %w", err)
		}
		if o, ok := parentOverride[slug]; ok {
			parent = o
		}
		out[slug] = parent
	}
	return out, rows.Err()
}

// AreaKm2 returns every area's size in square kilometres, measured on the
// spheroid. Boundaries change only on import, so the snapshot build asks once.
func (s *Store) AreaKm2(ctx context.Context) (map[string]float64, error) {
	rows, err := s.pool.Query(ctx, `SELECT slug, ST_Area(geom) / 1e6 FROM area WHERE geom IS NOT NULL`)
	if err != nil {
		return nil, fmt.Errorf("store: area km2: %w", err)
	}
	defer rows.Close()

	out := make(map[string]float64)
	for rows.Next() {
		var slug string
		var km2 float64
		if err := rows.Scan(&slug, &km2); err != nil {
			return nil, fmt.Errorf("store: scan area km2: %w", err)
		}
		out[slug] = km2
	}
	return out, rows.Err()
}

// allAreaRawSeriesCountSQL is allAreaRawSeriesSQL's companion: the number of
// distinct sensors behind each area's bucket, so a caller can refuse to draw a
// 24h extreme from a bucket that only ever had one or two sensors reporting
// overnight. Same bucketing, same filters, so the two can never disagree about
// which readings a bucket contains.
var allAreaRawSeriesCountSQL = `
SELECT slug, b, count(*)
  FROM ` + citizenFirst(citizenMark+`(SELECT a.slug, `+bucketed("r.time", 4)+` AS b, r.sensor_id
          FROM reading r
          JOIN area_sensor asx ON asx.sensor_id = r.sensor_id
          JOIN area a          ON a.slug = asx.area_slug
         WHERE r.metric = $1
           AND r.time  >= $2
           AND r.quality = ANY($3::quality_flag[])
           AND `+notFaulty+`
         GROUP BY a.slug, b, r.sensor_id) per_sensor`, "slug", 6, 1, 7) + `
 GROUP BY slug, b
 ORDER BY slug, b
 LIMIT $5`

var allAreaHourlySeriesCountSQL = `
SELECT slug, b, count(*)
  FROM ` + citizenFirst(citizenMark+`(SELECT a.slug, `+bucketed("h.bucket", 3)+` AS b, h.sensor_id
          FROM reading_hourly h
          JOIN area_sensor asx ON asx.sensor_id = h.sensor_id
          JOIN area a          ON a.slug = asx.area_slug
         WHERE h.metric = $1
           AND h.bucket >= $2
         GROUP BY a.slug, b, h.sensor_id) per_sensor`, "slug", 5, 1, 6) + `
 GROUP BY slug, b
 ORDER BY slug, b
 LIMIT $4`

// AllAreaSeriesCounts is AllAreaSeries's per-bucket station count, keyed by
// slug then bucket time — a map rather than a parallel slice, because a caller
// must look a count up by the exact bucket a point in AllAreaSeries's result
// carries, and two independent queries are not guaranteed to enumerate exactly
// the same set of buckets in the same order. The statement_timeout is the pool's,
// as in AllAreaSeries.
func (s *Store) AllAreaSeriesCounts(ctx context.Context, metric string, since time.Time, hourly bool, bucket time.Duration) (map[string]map[time.Time]int, error) {
	var (
		rows pgx.Rows
		err  error
	)
	if hourly {
		rows, err = s.pool.Query(ctx, allAreaHourlySeriesCountSQL, metric, since, bucket.Seconds(), AllAreaSeriesRowLimit, s.cfg.CoverageThreshold, s.officialCutoff())
	} else {
		rows, err = s.pool.Query(ctx, allAreaRawSeriesCountSQL, metric, since, usableQuality, bucket.Seconds(), AllAreaSeriesRowLimit, s.cfg.CoverageThreshold, s.officialCutoff())
	}
	if err != nil {
		return nil, fmt.Errorf("store: all area series counts for %q: %w", metric, err)
	}
	defer rows.Close()

	out := make(map[string]map[time.Time]int)
	for rows.Next() {
		var (
			slug string
			at   time.Time
			n    int
		)
		if err := rows.Scan(&slug, &at, &n); err != nil {
			return nil, fmt.Errorf("store: scan all area series count: %w", err)
		}
		if out[slug] == nil {
			out[slug] = make(map[time.Time]int)
		}
		out[slug][at] = n
	}
	return out, rows.Err()
}
