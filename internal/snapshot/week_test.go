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

// sensorDays lists ids as reporting on n days in a row from 2026-01-<from>.
func sensorDays(from, n int, ids ...int64) []store.SensorDay {
	var out []store.SensorDay
	for i := range n {
		out = append(out, store.SensorDay{Time: dayPoint(from+i, 0).Time, IDs: ids})
	}
	return out
}

// sameSensorDays has the same sensors on every day of both weeks.
var sameSensorDays = sensorDays(6, 14, 1, 2, 3)

// whoNow is 2026-01-20, so the week is 13 to 19 January and the previous one 6 to 12 January.
func TestSummariseWeek(t *testing.T) {
	pts := joinPoints(
		weekPoints(5, 900), // before both weeks
		weekPoints(6, 10, 10, 10, 10, 10, 10, 17),
		weekPoints(13, 15, 15.01, 20, -1, 30, 5, 4.99),
		weekPoints(20, 900), // the partial current day
	)
	got := summariseWeek(pts, sameSensorDays, whoNow)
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
	if got := summariseWeek(joinPoints(full, weekPoints(13, 9, 9, 9, 9, 9)), sameSensorDays, whoNow); got != nil {
		t.Errorf("5 days gave %+v, want nil", *got)
	}
	got := summariseWeek(joinPoints(weekPoints(6, 1, 1, 1, 1, 1), weekPoints(13, 9, 9, 9, 9, 9, 9)), sameSensorDays, whoNow)
	if got == nil || got.HasPrev {
		t.Errorf("6 days after a 5 day week = %+v, want a summary without a previous week", got)
	}
}

type weekFetch struct{}

func (weekFetch) fetch(context.Context, time.Time) (map[string][]store.Point, map[string][]store.SensorDay, error) {
	return map[string][]store.Point{"sofia": joinPoints(weekPoints(6, 5, 5, 5, 5, 5, 5, 5), weekPoints(13, 9, 9, 9, 9, 9, 9, 9))},
		map[string][]store.SensorDay{"sofia": sameSensorDays}, nil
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
	if got == nil || got.Mean != 9 || !got.HasPrev || got.PrevMean != 5 || !got.First.Equal(dayPoint(13, 0).Time) {
		t.Fatalf("Week = %+v", got)
	}
}

// The previous week counts only when at least 75% of the sensors of either week are in both.
func TestSummariseWeekNeedsTheSameSensors(t *testing.T) {
	pts := joinPoints(weekPoints(6, 5, 5, 5, 5, 5, 5, 5), weekPoints(13, 9, 9, 9, 9, 9, 9, 9))
	for _, c := range []struct {
		name string
		days []store.SensorDay
		want bool
	}{
		{"same", sameSensorDays, true},
		{"none listed", nil, false},
		{"3 of 4", append(sensorDays(6, 7, 1, 2, 3, 4), sensorDays(13, 7, 1, 2, 3)...), true},
		{"2 of 3", append(sensorDays(6, 7, 1, 2, 3), sensorDays(13, 7, 1, 2)...), false},
		{"added 1 to 2", append(sensorDays(6, 7, 1, 2), sensorDays(13, 7, 1, 2, 3)...), false},
		{"one of 4 swapped", append(sensorDays(6, 7, 1, 2, 3, 4), sensorDays(13, 7, 1, 2, 3, 5)...), false},
		// Sensors 1 and 2 are in both weeks. Sensor 3 is in the second week only on 4 days.
		{"3 days is not in the week", append(sameDays(1, 2), sensorDays(13, 3, 3)...), true},
		{"4 days is in the week", append(sameDays(1, 2), sensorDays(13, 4, 3)...), false},
		{"days outside both weeks", append(sameDays(1, 2), append(sensorDays(1, 5, 3), sensorDays(20, 5, 4)...)...), true},
	} {
		got := summariseWeek(pts, c.days, whoNow)
		if got == nil || got.Mean != 9 {
			t.Fatalf("%s: week = %+v", c.name, got)
		}
		if got.HasPrev != c.want || (!c.want && got.PrevMean != 0) {
			t.Errorf("%s: HasPrev %v PrevMean %v, want HasPrev %v", c.name, got.HasPrev, got.PrevMean, c.want)
		}
	}
}

func sameDays(ids ...int64) []store.SensorDay { return sensorDays(6, 14, ids...) }

func TestWeekTrend(t *testing.T) {
	for _, c := range []struct {
		prev, mean float64
		want       string
	}{
		{3, 4, TrendStable}, // 33% but only 1 µg/m³
		{4, 6, TrendWorse},
		{4, 5.99, TrendStable}, // unrounded: prints as +2,0 but is under the limit
		{6, 4, TrendBetter},
		{6, 4.01, TrendStable},
		{40, 50, TrendWorse},
		{40, 49.9, TrendStable},
		{40, 30, TrendBetter},
		{40, 30.1, TrendStable},
		{0, 2, TrendWorse},
		{0, 0, TrendStable},
	} {
		if got := (&Week{Mean: c.mean, PrevMean: c.prev, HasPrev: true}).Trend(); got != c.want {
			t.Errorf("%v to %v = %q, want %q", c.prev, c.mean, got, c.want)
		}
	}
	if got := (&Week{Mean: 50}).Trend(); got != "" {
		t.Errorf("no previous week = %q, want none", got)
	}
	if got := (*Week)(nil).Trend(); got != "" {
		t.Errorf("no week = %q, want none", got)
	}
}
