package snapshot

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"kanarche.eu/internal/store"
)

const (
	// hourProfileDays is how many full Sofia days the profile covers, ending yesterday.
	hourProfileDays = 14
	// minHourProfileDays is the fewest days that make a profile, and the fewest each hour of the window needs.
	minHourProfileDays = 10
	// minHoursPerDay is the fewest hours with data a day needs to count.
	minHoursPerDay = 18

	// The cleanest window is this many hours in a row, inside [windowFrom, windowTo).
	windowHours = 3
	windowFrom  = 6
	windowTo    = 22
	// maxWindowShare is the highest share of the day mean a window may have.
	maxWindowShare = 0.90
	// shareEpsilon keeps float rounding from deciding ties and the limit above.
	shareEpsilon = 1e-9
)

// HourProfile is the usual day of PM10 in one area, by hour in Europe/Sofia.
// Each day's hourly medians are divided by that day's mean and then averaged, so a gap
// on polluted days does not look like clean air. The result is scaled back to µg/m³ by DayMean.
type HourProfile struct {
	// Hours is indexed by local hour. An entry counts only when HasHour is set.
	Hours   [24]float64
	HasHour [24]bool
	// DayMean is the mean of the daily means of the Days counted.
	DayMean float64
	Days    int
	// The cleanest hours run from WindowStart:00 to WindowEnd:00, set only with HasWindow.
	HasWindow              bool
	WindowStart, WindowEnd int
}

// hourProfileSince is the local midnight that starts the window.
func hourProfileSince(now time.Time) time.Time {
	y, m, d := now.In(sofiaZone()).Date()
	return time.Date(y, m, d-hourProfileDays, 0, 0, 0, 0, sofiaZone())
}

// summariseHourProfile reduces an hourly series to its HourProfile, or nil with too few days.
func summariseHourProfile(points []store.Point, now time.Time) *HourProfile {
	type mean struct {
		sum float64
		n   int
	}
	type day struct {
		all   mean
		hours [24]mean
	}
	since := hourProfileSince(now)
	loc := since.Location()
	y, m, d := now.In(loc).Date()
	today := time.Date(y, m, d, 0, 0, 0, 0, loc)

	days := map[int]*day{} // keyed by day of the year, unique within two weeks
	for _, p := range points {
		if p.Time.Before(since) || !p.Time.Before(today) {
			continue
		}
		t := p.Time.In(loc)
		a := days[t.YearDay()]
		if a == nil {
			a = &day{}
			days[t.YearDay()] = a
		}
		a.all.sum += p.Value
		a.all.n++
		// The hour repeated in autumn lands here twice and is averaged below.
		a.hours[t.Hour()].sum += p.Value
		a.hours[t.Hour()].n++
	}

	out := &HourProfile{}
	var shares [24]mean
	for _, a := range days {
		// A day of zeros has no shape to average.
		if a.all.n < minHoursPerDay || a.all.sum <= 0 {
			continue
		}
		dayMean := a.all.sum / float64(a.all.n)
		out.Days++
		out.DayMean += dayMean
		for h, v := range a.hours {
			if v.n > 0 {
				shares[h].sum += v.sum / float64(v.n) / dayMean
				shares[h].n++
			}
		}
	}
	if out.Days < minHourProfileDays {
		return nil
	}
	out.DayMean /= float64(out.Days)

	var share [24]float64
	for h, s := range shares {
		if s.n > 0 {
			share[h] = s.sum / float64(s.n)
			out.HasHour[h] = true
			out.Hours[h] = share[h] * out.DayMean
		}
	}
	best := maxWindowShare + 2*shareEpsilon
	for h := windowFrom; h+windowHours <= windowTo; h++ {
		// An hour seen on only a few days says little about the usual day.
		if min(shares[h].n, shares[h+1].n, shares[h+2].n) < minHourProfileDays {
			continue
		}
		// Lower by more than rounding, so the earlier of equal windows stays.
		if s := (share[h] + share[h+1] + share[h+2]) / windowHours; s < best-shareEpsilon {
			best = s
			out.HasWindow, out.WindowStart, out.WindowEnd = true, h, h+windowHours
		}
	}
	return out
}

// hourProfileCache is whoDaysCache for the hour profile. It is separate so that one failed
// query does not repeat the other, and it turns over at midnight in Sofia.
type hourProfileCache struct {
	mu       sync.Mutex
	since    time.Time // window start of the cached result
	bySlug   map[string]HourProfile
	lastFail time.Time
	running  bool
	wg       sync.WaitGroup
}

type hourSeriesFetch func(ctx context.Context, since time.Time) (map[string][]store.Point, error)

// apply copies the cached result into the covered areas of snap and starts a refresh when it is from an earlier day.
func (c *hourProfileCache) apply(ctx context.Context, snap *Snapshot, now time.Time, fetch hourSeriesFetch) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.running && c.since.Before(hourProfileSince(now)) && (c.lastFail.IsZero() || now.Sub(c.lastFail) >= whoDaysRetry) {
		c.running = true
		c.wg.Add(1)
		go c.refresh(context.WithoutCancel(ctx), now, fetch)
	}
	for slug, meta := range snap.KnownSlugs {
		if p, ok := c.bySlug[slug]; ok && meta.Covered {
			meta.HourProfile = &p
			snap.KnownSlugs[slug] = meta
		}
	}
}

func (c *hourProfileCache) refresh(ctx context.Context, now time.Time, fetch hourSeriesFetch) {
	defer c.wg.Done()
	ctx, cancel := context.WithTimeout(ctx, whoDaysFetchTimeout)
	defer cancel()
	start := time.Now()
	since := hourProfileSince(now)
	series, err := fetch(ctx, since)

	c.mu.Lock()
	defer c.mu.Unlock()
	c.running = false
	if err != nil {
		c.lastFail = now
		slog.Warn("snapshot: hour profile unavailable", "error", err)
		return
	}
	by := make(map[string]HourProfile, len(series))
	for slug, pts := range series {
		if p := summariseHourProfile(pts, now); p != nil {
			by[slug] = *p
		}
	}
	c.bySlug, c.since, c.lastFail = by, since, time.Time{}
	slog.Info("snapshot: hour profile refreshed", "areas", len(by), "duration", time.Since(start))
}

// buildHourProfiles sets AreaMeta.HourProfile from the daily cache; the query itself runs off the build path.
// The hourly rollup already leaves faulty sensors out, and the series query areas with too few stations.
func buildHourProfiles(ctx context.Context, s *store.Store, h *Holder, snap *Snapshot, now time.Time) {
	h.hours.apply(ctx, snap, now, func(ctx context.Context, since time.Time) (map[string][]store.Point, error) {
		// This read has the long timeout: two weeks of hours can pass the pool's 15 s. No sensor lists are needed.
		series, _, err := s.AllAreaDailySeries(ctx, "P1", since, now, time.Hour)
		return series, err
	})
}
