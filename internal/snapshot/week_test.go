package snapshot

import (
	"context"
	"math"
	"testing"
	"time"

	"kanarche.eu/internal/store"
)

// weekPoints is one point per value, day by day from 2026-01-<from>. A negative value is a day without data.
func weekPoints(from int, vals ...float64) []store.Point {
	var out []store.Point
	for i, v := range vals {
		if v >= 0 {
			out = append(out, dayPoint(from+i, v))
		}
	}
	return out
}

// whoNow is 2026-01-20, so the week is 13 to 19 January and the previous one 6 to 12 January.
func TestSummariseWeek(t *testing.T) {
	pts := joinPoints(
		weekPoints(5, 900), // before both weeks
		weekPoints(6, 10, 10, 10, 10, 10, 10, 17),
		weekPoints(13, 15, 15.01, 20, -1, 30, 5, 4.99),
		weekPoints(20, 900), // the partial current day
	)
	got := summariseWeek(pts, whoNow)
	if got == nil {
		t.Fatal("got nil summary")
	}
	if want := dayPoint(13, 0).Time; !got.First.Equal(want) {
		t.Errorf("First = %v, want %v", got.First, want)
	}
	// 15.0 is not over the guideline, 15.01 is.
	if got.Days != 6 || got.DaysOver != 3 || math.Abs(got.Mean-15) > 1e-9 {
		t.Errorf("Days %d DaysOver %d Mean %v, want 6, 3, 15", got.Days, got.DaysOver, got.Mean)
	}
	if !got.HasPrev || math.Abs(got.PrevMean-11) > 1e-9 {
		t.Errorf("previous week = %v %v, want 11", got.HasPrev, got.PrevMean)
	}
	if got.Has != [7]bool{true, true, true, false, true, true, true} || got.Daily[0] != 15 || got.Daily[6] != 4.99 {
		t.Errorf("Daily %v Has %v", got.Daily, got.Has)
	}
}

func TestSummariseWeekNeedsSixDays(t *testing.T) {
	full := weekPoints(6, 1, 1, 1, 1, 1, 1, 1)
	if got := summariseWeek(joinPoints(full, weekPoints(13, 9, 9, 9, 9, 9)), whoNow); got != nil {
		t.Errorf("5 days gave %+v, want nil", *got)
	}
	got := summariseWeek(joinPoints(weekPoints(6, 1, 1, 1, 1, 1), weekPoints(13, 9, 9, 9, 9, 9, 9)), whoNow)
	if got == nil || got.HasPrev {
		t.Errorf("6 days after a 5 day week = %+v, want a summary without a previous week", got)
	}
}

type weekFetch struct{}

func (weekFetch) fetch(context.Context, time.Time) (map[string][]store.Point, error) {
	return map[string][]store.Point{"sofia": weekPoints(13, 9, 9, 9, 9, 9, 9, 9)}, nil
}

// The week rides the same daily query and keeps its own dates while a later refresh is pending.
func TestWHOCacheCarriesWeek(t *testing.T) {
	var c whoDaysCache
	c.apply(context.Background(), whoSnap(), whoNow, weekFetch{}.fetch)
	c.wg.Wait()
	snap := whoSnap()
	c.apply(context.Background(), snap, whoNow.Add(24*time.Hour), weekFetch{}.fetch)
	c.wg.Wait()
	got := snap.KnownSlugs["sofia"].Week
	if got == nil || got.Mean != 9 || !got.First.Equal(dayPoint(13, 0).Time) {
		t.Fatalf("Week = %+v", got)
	}
}
