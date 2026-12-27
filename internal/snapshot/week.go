package snapshot

import (
	"math"
	"time"

	"kanarche.eu/internal/store"
)

// minWeekDays is the fewest days with data a week needs before its mean is used.
const minWeekDays = 6

// minSensorDays is the fewest days of a week a sensor reports on to belong to that week.
const minSensorDays = 4

// A smaller change than either limit is stable.
const (
	minTrendChange = 2.0  // µg/m³
	minTrendShare  = 0.25 // of the previous week's mean
)

// The values of Week.Trend.
const (
	TrendBetter = "better"
	TrendStable = "stable"
	TrendWorse  = "worse"
)

// Week is the last 7 full UTC days of daily PM2.5 means for one area, from the same daily series as WHODays.
type Week struct {
	// First is the first of the 7 days.
	First time.Time
	Daily [7]float64
	// Has marks the days with data. Daily is 0 for the others.
	Has  [7]bool
	Days int
	// DaysOver counts days strictly above WHODayPM25.
	DaysOver int
	Mean     float64
	// PrevMean is the mean of the 7 days before First, set only when HasPrev:
	// enough days with data, from mostly the same sensors.
	PrevMean float64
	HasPrev  bool
}

// Trend compares the two weeks, unrounded. It is empty without a previous week.
func (w *Week) Trend() string {
	if w == nil || !w.HasPrev {
		return ""
	}
	change := w.Mean - w.PrevMean
	switch size := math.Abs(change); {
	case size < minTrendChange || size < minTrendShare*w.PrevMean:
		return TrendStable
	case change > 0:
		return TrendWorse
	}
	return TrendBetter
}

// sameSensors reports whether at least 75% of the sensors in either week are in both.
func sameSensors(days []store.SensorDay, first time.Time) bool {
	const day = 24 * time.Hour
	start := first.Add(-7 * day)
	seen := make(map[int64][2]int)
	for _, d := range days {
		if d.Time.Before(start) || !d.Time.Before(first.Add(7*day)) {
			continue
		}
		week := 0
		if !d.Time.Before(first) {
			week = 1
		}
		for _, id := range d.IDs {
			n := seen[id]
			n[week]++
			seen[id] = n
		}
	}
	var both, either int
	for _, n := range seen {
		prev, last := n[0] >= minSensorDays, n[1] >= minSensorDays
		if prev || last {
			either++
		}
		if prev && last {
			both++
		}
	}
	return either > 0 && 4*both >= 3*either
}

// summariseWeek reduces a daily series to its Week, or nil with fewer than minWeekDays days.
func summariseWeek(points []store.Point, sensors []store.SensorDay, now time.Time) *Week {
	const day = 24 * time.Hour
	first := now.UTC().Truncate(day).Add(-7 * day)
	out := &Week{First: first}
	var sum, prevSum float64
	var prevDays int
	for _, p := range points {
		switch i := int(p.Time.Sub(first.Add(-7*day)) / day); {
		case p.Time.Before(first.Add(-7*day)) || i >= 14:
		case i < 7:
			prevSum += p.Value
			prevDays++
		default:
			out.Daily[i-7], out.Has[i-7] = p.Value, true
			sum += p.Value
			out.Days++
			if p.Value > WHODayPM25 {
				out.DaysOver++
			}
		}
	}
	if out.Days < minWeekDays {
		return nil
	}
	out.Mean = sum / float64(out.Days)
	if prevDays >= minWeekDays && sameSensors(sensors, first) {
		out.PrevMean, out.HasPrev = prevSum/float64(prevDays), true
	}
	return out
}
