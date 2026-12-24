package eea

import (
	"bytes"
	"context"
	"log/slog"
	"math"
	"os"
	"time"

	"kanarche.eu/internal/config"
	"kanarche.eu/internal/ingest"
	"kanarche.eu/internal/quality"
	"kanarche.eu/internal/store"
)

// writeChunkSize bounds pgx.Batch size. A cycle can carry ~2M readings
// once history backfills; one unbounded batch would be all-or-nothing.
const writeChunkSize = 2000

// rawWriteWindow is how far back raw rows are written. It stops four days short
// of retention, or the import would restore rows that the job has just dropped.
const rawWriteWindow = (ingest.RawRetentionHours - 4*24) * time.Hour

// StalenessWarnThreshold equals store.official_freshness_window; older EEA rows drop out of the snapshot.
const StalenessWarnThreshold = 13 * time.Hour

// fileFetchTTL bounds how long a URL's entry is kept in lastFileFetch once
// the collector stops seeing it. The upstream file list rotates (dated file
// names, rotated SAS tokens), so without a bound the map grows by one entry
// per URL ever seen and never shrinks.
const fileFetchTTL = 48 * time.Hour

// fileFetchState is what the collector remembers about one URL between
// cycles: lastModified is the upstream's own answer, sent back as
// If-Modified-Since; seenAt is this host's clock, used only to decide when
// the entry is stale enough to prune. An entry means the file's last read was
// stored in full, so storeRows needs only the hours that changed since.
type fileFetchState struct {
	lastModified time.Time
	seenAt       time.Time
}

// Stats is one cycle's outcome. Each discard reason gets its own counter so a
// zero-reading cycle can be diagnosed from the log line alone.
type Stats struct {
	Files            int
	Unmodified       int
	Rows             int
	Written          int
	Unplaceable      int
	Invalid          int
	OutOfRange       int
	UnknownPollutant int
	UntrustedURL     int
	Misplaced        int
	NewestRow        time.Time
}

type Collector struct {
	cfg    config.EEA
	client *Client
	store  *store.Store
	scorer *quality.Scorer
	clock  func() time.Time

	metadata      Metadata
	metadataAt    time.Time
	lastFileFetch map[string]fileFetchState

	newestSeen    time.Time
	lastStaleWarn time.Time
}

// SetClockForTesting overrides the clock used to prune lastFileFetch and to
// stamp LastSeen on station upserts.
func (c *Collector) SetClockForTesting(clock func() time.Time) { c.clock = clock }

// NewCollector takes the scorer rather than building one so the official layer
// is plausibility-checked by the same quality.Scorer the community ingest and
// the backfill use; scorer.InRange rejects a metric with no quality.ranges
// entry, so every canonical metric must be ranged in airbg.yaml.
func NewCollector(cfg config.EEA, s *store.Store, scorer *quality.Scorer) *Collector {
	return &Collector{
		cfg:           cfg,
		client:        New(cfg),
		store:         s,
		scorer:        scorer,
		clock:         time.Now,
		lastFileFetch: map[string]fileFetchState{},
	}
}

func (c *Collector) loadMetadata(ctx context.Context) error {
	now := c.clock().UTC()
	if c.metadata != nil && now.Sub(c.metadataAt) < c.cfg.MetadataInterval {
		return nil
	}

	md, err := c.client.FetchMetadata(ctx)
	if err != nil {
		if c.metadata != nil {
			// Station coordinates are static, so a stale copy is preferable to
			// an empty official layer.
			slog.Warn("eea metadata refresh failed, keeping the cached copy", "error", scrubURLError(err))
			return nil
		}
		if cached, readErr := os.ReadFile(metadataCachePath(c.cfg.MetadataCache)); readErr == nil {
			md, err = ParseMetadata(bytes.NewReader(cached), c.cfg.Countries)
			if err != nil {
				return err
			}
			c.metadata, c.metadataAt = md, now
			return nil
		}
		return err
	}

	c.metadata, c.metadataAt = md, now
	return nil
}

// RunOnce fetches, decodes and stores one pass over the configured countries.
func (c *Collector) RunOnce(ctx context.Context) (Stats, error) {
	var st Stats

	if err := c.loadMetadata(ctx); err != nil {
		return st, scrubURLError(err)
	}

	urls, rejected, err := c.client.FileURLs(ctx)
	if err != nil {
		return st, scrubURLError(err)
	}
	st.UntrustedURL = rejected
	if rejected > 0 {
		slog.Warn("eea file urls: rejected off-host URLs", "count", rejected)
	}

	// One file at a time: a cycle decodes over a million rows, so no row slice
	// may outlive its file.
	ids := map[string]int64{} // stations already upserted this cycle
	unplaceable := map[string]bool{}

	now := c.clock().UTC()
	// Deferred so both also run when a store write fails.
	defer func() {
		// Prune URLs the collector has not seen in the current file list for a
		// while: the upstream list rotates (dated names, rotated SAS tokens), so
		// without this the map grows by one entry per URL ever seen.
		for u, state := range c.lastFileFetch {
			if now.Sub(state.seenAt) > fileFetchTTL {
				delete(c.lastFileFetch, u)
			}
		}
		c.warnIfStale(st.NewestRow, now)
	}()

	for _, u := range urls {
		st.Files++
		prev, seen := c.lastFileFetch[u]
		body, modified, lastModified, err := c.client.FetchFile(ctx, u, prev.lastModified)
		if err != nil {
			slog.Warn("eea file fetch failed", "file", urlWithoutQuery(u), "error", scrubURLError(err))
			continue
		}
		if !modified {
			st.Unmodified++
			// Unchanged file: bump seenAt only, so pruning leaves it alone.
			next := prev
			next.seenAt = now
			c.lastFileFetch[u] = next
			continue
		}
		// No Last-Modified header: keep the prior value, so next cycle just
		// refetches this file in full instead of corrupting the cache.
		next := fileFetchState{lastModified: prev.lastModified, seenAt: now}
		if !lastModified.IsZero() {
			next.lastModified = lastModified
		}
		// Until the rows are stored the file counts as not read, so a failure
		// is followed by a full fetch that recomputes every hour.
		delete(c.lastFileFetch, u)

		decoded, err := DecodeRows(bytes.NewReader(body), int64(len(body)))
		if err != nil {
			slog.Warn("eea file decode failed", "file", urlWithoutQuery(u), "error", scrubURLError(err))
			continue
		}
		if err := c.storeRows(ctx, decoded, ids, unplaceable, !seen, &st); err != nil {
			return st, err
		}
		c.lastFileFetch[u] = next
	}

	return st, nil
}

// storeRows stores one file's rows. ids and unplaceable span the whole cycle.
// firstRead recomputes every hourly row of the file, not only the changed ones.
// Rows older than rawWriteWindow go to reading_hourly only.
func (c *Collector) storeRows(ctx context.Context, rows []Row, ids map[string]int64, unplaceable map[string]bool, firstRead bool, st *Stats) error {
	st.Rows += len(rows)

	stations := map[string]Station{} // this file's stations not yet upserted
	usable := make([]Row, 0, len(rows))
	for _, r := range rows {
		// Tracked over every decoded row, placeable or not: this is how fresh
		// upstream's own data is, independent of whether this host can place
		// or store any of it.
		if r.Start.After(st.NewestRow) {
			st.NewestRow = r.Start
		}
		station, ok := c.metadata.Lookup(r.Samplingpoint)
		if !ok {
			if !unplaceable[r.Samplingpoint] {
				unplaceable[r.Samplingpoint] = true
				st.Unplaceable++
				slog.Warn("eea sampling point has no coordinates in the metadata file", "sampling_point", r.Samplingpoint)
			}
			continue
		}
		if _, ok := MetricFor(r.Pollutant); !ok {
			st.UnknownPollutant++
			continue
		}
		if _, ok := ids[r.Samplingpoint]; !ok {
			stations[r.Samplingpoint] = station
		}
		usable = append(usable, r)
	}

	upserts := make([]store.StationUpsert, 0, len(stations))
	for sp, s := range stations {
		// The metadata file has no human-readable name column; the Bulgarian
		// name comes from a separate committed join table. See README.md.
		s = applyBGStationName(s)
		upserts = append(upserts, store.StationUpsert{
			SourceRef: sp,
			Code:      s.Code,
			Name:      s.Name,
			Type:      s.Type,
			Area:      s.Area,
			Lon:       s.Lon,
			Lat:       s.Lat,
			LastSeen:  c.clock().UTC(),
		})
	}
	added, err := c.store.UpsertStations(ctx, upserts)
	if err != nil {
		return err
	}
	for sp, id := range added {
		ids[sp] = id
	}

	readings := make([]store.StationReading, 0, len(usable))
	for _, r := range usable {
		metric, _ := MetricFor(r.Pollutant)
		value, err := NormaliseValue(metric, r.Value, r.Unit)
		if err != nil {
			slog.Warn("eea reading has an unusable unit", "sampling_point", r.Samplingpoint, "error", err)
			continue
		}
		// Validity > 0 is EEA's own usable flag: provenance, not plausibility.
		// It is tested first and can only make a row worse — a row the agency
		// flags invalid stays invalid whatever the scorer says — and an
		// agency-valid row still has to pass quality.Scorer.InRange, so a
		// scale misdecode or an upstream unit change cannot be averaged in as
		// "ok". Anything but "ok" is excluded by store.usableQuality, so the
		// hour reads as a gap.
		flag := string(quality.FlagOK)
		switch {
		case r.Validity <= 0:
			flag = "source_invalid"
			st.Invalid++
		case math.IsNaN(value) || math.IsInf(value, 0) || !c.scorer.InRange(metric, value):
			flag = string(quality.FlagOutOfRange)
			st.OutOfRange++
		}
		readings = append(readings, store.StationReading{
			SensorID:  ids[r.Samplingpoint],
			Metric:    metric,
			Value:     value,
			Timestamp: r.Start.UTC(),
			Quality:   flag,
		})
	}

	cutoff := store.TruncateHour(c.clock().Add(-rawWriteWindow))
	var recent, expired []store.StationReading
	for _, r := range readings {
		if r.Timestamp.Before(cutoff) {
			expired = append(expired, r)
		} else {
			recent = append(recent, r)
		}
	}

	// Chunked so one file's readings never queue into a single all-or-nothing
	// pgx.Batch. Each chunk is its own round trip: a failure part-way through
	// leaves earlier chunks durably written rather than rolling the file back.
	for start := 0; start < len(recent); start += writeChunkSize {
		end := start + writeChunkSize
		if end > len(recent) {
			end = len(recent)
		}
		n, err := c.store.WriteStationReadings(ctx, recent[start:end], firstRead)
		st.Written += int(n)
		if err != nil {
			return err
		}
	}

	n, err := c.store.WriteStationHours(ctx, expired)
	st.Written += int(n)
	if err != nil {
		return err
	}

	n, err = c.store.DeleteMisplacedReadings(ctx, misplaced(readings))
	st.Misplaced += int(n)
	return err
}

// misplaced lists where older versions, which read the stamps as UTC, left a
// copy of a reading one hour late with no newer reading to overwrite it.
func misplaced(readings []store.StationReading) []store.StationReading {
	type key struct {
		sensorID int64
		metric   string
		at       int64
	}
	have := make(map[key]bool, len(readings))
	for _, r := range readings {
		have[key{r.SensorID, r.Metric, r.Timestamp.Unix()}] = true
	}
	var out []store.StationReading
	for _, r := range readings {
		r.Timestamp = r.Timestamp.Add(stampOffset)
		if !have[key{r.SensorID, r.Metric, r.Timestamp.Unix()}] {
			out = append(out, r)
		}
	}
	return out
}

// staleWarnInterval is the shortest gap between two "eea data stale" warnings.
const staleWarnInterval = time.Hour

// warnIfStale remembers the newest row time seen so far, so a cycle that decoded nothing (every file
// unmodified) still judges staleness. It warns at most once per staleWarnInterval.
func (c *Collector) warnIfStale(newest, now time.Time) {
	if newest.After(c.newestSeen) {
		c.newestSeen = newest
	}
	age, stale := staleness(c.newestSeen, now, StalenessWarnThreshold)
	if !stale {
		return
	}
	if !c.lastStaleWarn.IsZero() && now.Sub(c.lastStaleWarn) < staleWarnInterval {
		return
	}
	c.lastStaleWarn = now
	slog.Warn("eea data stale", "age", age.Round(time.Minute).String(), "newest_row", c.newestSeen, "threshold", StalenessWarnThreshold.String())
}

// staleness reports how far behind now newest is, and whether that exceeds
// threshold. newest is zero when a cycle decoded no rows at all — that case
// is reported by the rows/unmodified counters instead, not as staleness.
func staleness(newest, now time.Time, threshold time.Duration) (time.Duration, bool) {
	if newest.IsZero() {
		return 0, false
	}
	age := now.Sub(newest)
	return age, age > threshold
}

// Loop runs RunOnce on the configured interval until ctx is done. A failed
// cycle is logged and the loop continues; the layer falls back to the last
// stored readings.
func (c *Collector) Loop(ctx context.Context) {
	run := func() {
		s, err := c.RunOnce(ctx)
		if err != nil {
			slog.Error("eea cycle failed", "error", scrubURLError(err))
			return
		}
		slog.Info("eea cycle complete",
			"files", s.Files, "unmodified", s.Unmodified, "rows", s.Rows,
			"written", s.Written, "unplaceable", s.Unplaceable,
			"invalid", s.Invalid, "out_of_range", s.OutOfRange,
			"unknown_pollutant", s.UnknownPollutant,
			"untrusted_url", s.UntrustedURL, "misplaced", s.Misplaced)
	}

	run()
	t := time.NewTicker(c.cfg.PollInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			run()
		}
	}
}
