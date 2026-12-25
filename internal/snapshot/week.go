package snapshot

import (
	"time"

	"kanarche.eu/internal/store"
)

// minWeekDays is the fewest days with data a week needs before its mean is used.
const minWeekDays = 6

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
	// PrevMean is the mean of the 7 days before First, set only when HasPrev.
	PrevMean float64
	HasPrev  bool
}

// summariseWeek reduces a daily series to its Week, or nil with fewer than minWeekDays days.
func summariseWeek(points []store.Point, now time.Time) *Week {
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
	if prevDays >= minWeekDays {
		out.PrevMean, out.HasPrev = prevSum/float64(prevDays), true
	}
	return out
}
