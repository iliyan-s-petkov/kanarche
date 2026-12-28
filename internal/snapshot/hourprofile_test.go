package snapshot

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"kanarche.eu/internal/store"
)

// hourNow is a winter noon in Sofia, so the window is 6 to 19 January.
var hourNow = time.Date(2026, 1, 20, 10, 0, 0, 0, time.UTC)

// hourSeries has one point per real hour of the n local days before now's day, with today's hours so far.
// value returns false to leave an hour out.
func hourSeries(now time.Time, n int, value func(daysAgo, hour int) (float64, bool)) []store.Point {
	local := now.In(sofiaZone())
	var pts []store.Point
	for d := n; d >= 0; d-- {
		from := time.Date(local.Year(), local.Month(), local.Day()-d, 0, 0, 0, 0, local.Location())
		to := time.Date(local.Year(), local.Month(), local.Day()-d+1, 0, 0, 0, 0, local.Location())
		for t := from; t.Before(to) && t.Before(now); t = t.Add(time.Hour) {
			if v, ok := value(d, t.In(local.Location()).Hour()); ok {
				pts = append(pts, store.Point{Time: t.UTC(), Value: v})
			}
		}
	}
	return pts
}

// dip is base everywhere and low in the listed hours.
func dip(base, low float64, hours ...int) func(int, int) (float64, bool) {
	return func(_, h int) (float64, bool) {
		for _, x := range hours {
			if h == x {
				return low, true
			}
		}
		return base, true
	}
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

func wantWindow(t *testing.T, p *HourProfile, start int) {
	t.Helper()
	if p == nil || !p.HasWindow || p.WindowStart != start || p.WindowEnd != start+3 {
		t.Fatalf("profile = %+v, want window %d to %d", p, start, start+3)
	}
}

func TestHourProfileFindsTheCleanestWindow(t *testing.T) {
	p := summariseHourProfile(hourSeries(hourNow, 20, dip(24, 12, 13, 14, 15)), hourNow)
	wantWindow(t, p, 13)
	if p.Days != 14 || !near(p.DayMean, 22.5) || !near(p.Hours[13], 12) || !near(p.Hours[0], 24) {
		t.Fatalf("profile = %+v", p)
	}
	for h, ok := range p.HasHour {
		if !ok {
			t.Errorf("hour %d missing", h)
		}
	}
}

// Today and days before the window hold extreme values that would show in the mean.
// It is 23:00 in Sofia, so today has enough hours to count if it were not left out.
func TestHourProfileUsesFourteenFullLocalDays(t *testing.T) {
	now := hourNow.Add(11 * time.Hour)
	p := summariseHourProfile(hourSeries(now, 20, func(d, _ int) (float64, bool) {
		if d == 0 || d > 14 {
			return 900, true
		}
		return 10, true
	}), now)
	if p == nil || p.Days != 14 || !near(p.DayMean, 10) {
		t.Fatalf("profile = %+v, want 14 days with mean 10", p)
	}
	if p.HasWindow {
		t.Errorf("flat profile has a window: %+v", p)
	}
}

// 23:30 UTC on the 19th is already the 20th in Sofia, so the 19th is a full day.
func TestHourProfileDayIsLocal(t *testing.T) {
	now := time.Date(2026, 1, 19, 23, 30, 0, 0, time.UTC)
	since := hourProfileSince(now)
	if want := time.Date(2026, 1, 5, 22, 0, 0, 0, time.UTC); !since.Equal(want) {
		t.Fatalf("since = %v, want %v", since.UTC(), want)
	}
	p := summariseHourProfile(hourSeries(now, 14, dip(24, 12, 6, 7, 8)), now)
	wantWindow(t, p, 6)
	if p.Days != 14 {
		t.Errorf("days = %d, want 14", p.Days)
	}
}

func TestHourProfileDayNeedsEighteenHours(t *testing.T) {
	for _, tc := range []struct{ hours, days int }{{17, 13}, {18, 14}} {
		p := summariseHourProfile(hourSeries(hourNow, 14, func(d, h int) (float64, bool) {
			return 10, d != 3 || h < tc.hours
		}), hourNow)
		if p == nil || p.Days != tc.days {
			t.Errorf("%d hours: profile = %+v, want %d days", tc.hours, p, tc.days)
		}
	}
}

func TestHourProfileNeedsTenDays(t *testing.T) {
	series := func(days int) []store.Point {
		return hourSeries(hourNow, 14, func(d, _ int) (float64, bool) { return 10, d <= days })
	}
	if p := summariseHourProfile(series(9), hourNow); p != nil {
		t.Errorf("9 days gave %+v", p)
	}
	if p := summariseHourProfile(series(10), hourNow); p == nil || p.Days != 10 {
		t.Errorf("10 days gave %+v", p)
	}
	if p := summariseHourProfile(nil, hourNow); p != nil {
		t.Errorf("no data gave %+v", p)
	}
}

// With the dip at x and the rest at 1, the window is x / ((21 + 3x) / 24) of the day mean.
func TestHourProfileWindowThreshold(t *testing.T) {
	at := 0.90 * 21 / (24 - 3*0.90)
	if p := summariseHourProfile(hourSeries(hourNow, 14, dip(1, at, 10, 11, 12)), hourNow); p == nil || !p.HasWindow {
		t.Errorf("window at 0.90 is missing: %+v", p)
	}
	if p := summariseHourProfile(hourSeries(hourNow, 14, dip(1, at+0.001, 10, 11, 12)), hourNow); p == nil || p.HasWindow {
		t.Errorf("window above 0.90 is given: %+v", p)
	}
}

func TestHourProfileWindowStaysInsideTheDay(t *testing.T) {
	// The night is cleanest, but only 06:00 to 22:00 counts.
	night := dip(24, 1, 0, 1, 2, 3, 4, 5, 22, 23)
	p := summariseHourProfile(hourSeries(hourNow, 14, night), hourNow)
	if p == nil || p.HasWindow {
		t.Errorf("night gave a window: %+v", p)
	}
	wantWindow(t, summariseHourProfile(hourSeries(hourNow, 14, dip(24, 12, 6, 7, 8, 5)), hourNow), 6)
	wantWindow(t, summariseHourProfile(hourSeries(hourNow, 14, dip(24, 12, 20, 21, 22)), hourNow), 19)
}

// Uneven day levels make the two sums differ in the last bits, which must not decide a tie.
func TestHourProfileTieTakesTheEarlierWindow(t *testing.T) {
	p := summariseHourProfile(hourSeries(hourNow, 14, func(d, h int) (float64, bool) {
		level := 10 + float64(d)/3
		switch h {
		case 9, 18:
			return level * 0.1, true
		case 10, 17:
			return level * 0.2, true
		case 11, 16:
			return level * 0.3, true
		}
		return level, true
	}), hourNow)
	wantWindow(t, p, 9)
}

func TestHourProfileMissingHour(t *testing.T) {
	low := dip(24, 12, 13, 14, 15, 16)
	p := summariseHourProfile(hourSeries(hourNow, 14, func(d, h int) (float64, bool) {
		v, _ := low(d, h)
		return v, h != 14
	}), hourNow)
	if p == nil || p.HasHour[14] || p.Hours[14] != 0 || !p.HasHour[13] {
		t.Fatalf("profile = %+v, want only hour 14 missing", p)
	}
	// 13 to 16 has a gap, so the best whole window is one of those with two low hours.
	wantWindow(t, p, 15)
}

// A low hour measured on nine days only cannot be part of the window; on ten it can.
func TestHourProfileWindowHourNeedsTenDays(t *testing.T) {
	low := dip(24, 12, 13, 14, 15)
	with := func(n int) *HourProfile {
		return summariseHourProfile(hourSeries(hourNow, 14, func(d, h int) (float64, bool) {
			v, _ := low(d, h)
			return v, h != 14 || d <= n
		}), hourNow)
	}
	if p := with(9); p == nil || !p.HasHour[14] || (p.HasWindow && p.WindowStart <= 14 && p.WindowEnd > 14) {
		t.Fatalf("nine days: profile = %+v, want hour 14 kept and outside the window", p)
	}
	wantWindow(t, with(10), 13)
}

// An hour missing only on the polluted days must not look clean.
func TestHourProfileGapOnPollutedDaysIsNotClean(t *testing.T) {
	p := summariseHourProfile(hourSeries(hourNow, 14, func(d, h int) (float64, bool) {
		if d > 7 {
			return 10, true
		}
		return 100, h < 10 || h > 12
	}), hourNow)
	if p == nil || p.HasWindow || !near(p.Hours[11], p.DayMean) {
		t.Fatalf("profile = %+v, want a flat profile", p)
	}
}

// A day of zeros has no shape and must not divide by zero.
func TestHourProfileSkipsZeroDays(t *testing.T) {
	p := summariseHourProfile(hourSeries(hourNow, 14, func(d, _ int) (float64, bool) {
		if d == 2 {
			return 0, true
		}
		return 10, true
	}), hourNow)
	if p == nil || p.Days != 13 || !near(p.DayMean, 10) {
		t.Fatalf("profile = %+v, want 13 days with mean 10", p)
	}
}

// 29 March 2026 has no 03:00 in Sofia and 25 October 2026 has it twice.
func TestHourProfileClockChange(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change time.Time
		hours  int
	}{
		{"spring", time.Date(2026, 3, 29, 12, 0, 0, 0, sofiaZone()), 23},
		{"autumn", time.Date(2026, 10, 25, 12, 0, 0, 0, sofiaZone()), 25},
	} {
		t.Run(tc.name, func(t *testing.T) {
			now := tc.change.AddDate(0, 0, 5)
			pts := hourSeries(now, 14, dip(24, 12, 13, 14, 15))
			var n int
			for _, p := range pts {
				if p.Time.In(sofiaZone()).YearDay() == tc.change.YearDay() {
					n++
				}
			}
			if n != tc.hours {
				t.Fatalf("change day has %d hours, want %d", n, tc.hours)
			}
			p := summariseHourProfile(pts, now)
			wantWindow(t, p, 13)
			if p.Days != 14 || !p.HasHour[3] {
				t.Errorf("profile = %+v", p)
			}
		})
	}
}

// The repeated hour is one vote for its day, so 03:00 stays the mean of 14 days.
func TestHourProfileRepeatedHourCountsOnce(t *testing.T) {
	now := time.Date(2026, 10, 30, 12, 0, 0, 0, sofiaZone())
	p := summariseHourProfile(hourSeries(now, 14, func(d, h int) (float64, bool) {
		if d == 5 && h == 3 {
			return 34, true
		}
		return 10, true
	}), now)
	// The change day has mean (23*10 + 2*34) / 25 = 11.92.
	dayMean := (13*10 + 11.92) / 14
	if want := (13 + 34/11.92) / 14 * dayMean; p == nil || !near(p.Hours[3], want) {
		t.Fatalf("profile = %+v, want hour 3 at %v", p, want)
	}
}

func hourSnap(covered bool) *Snapshot {
	return &Snapshot{KnownSlugs: map[string]AreaMeta{"sofia": {Covered: covered}}}
}

func TestHourProfileCacheOneQueryPerLocalDay(t *testing.T) {
	var c hourProfileCache
	var calls int
	fetch := func(context.Context, time.Time) (map[string][]store.Point, error) {
		calls++
		return map[string][]store.Point{"sofia": hourSeries(hourNow, 14, dip(24, 12, 13, 14, 15))}, nil
	}
	apply := func(snap *Snapshot, now time.Time) *HourProfile {
		c.apply(context.Background(), snap, now, fetch)
		c.wg.Wait()
		return snap.KnownSlugs["sofia"].HourProfile
	}
	apply(hourSnap(true), hourNow)
	wantWindow(t, apply(hourSnap(true), hourNow.Add(time.Minute)), 13)
	if got := apply(hourSnap(false), hourNow.Add(2*time.Minute)); got != nil {
		t.Errorf("uncovered area has %+v", got)
	}
	// 21:59 UTC is still the same Sofia day, 22:00 UTC is the next.
	midnight := time.Date(2026, 1, 20, 22, 0, 0, 0, time.UTC)
	apply(hourSnap(true), midnight.Add(-time.Minute))
	if calls != 1 {
		t.Fatalf("same day ran %d queries, want 1", calls)
	}
	apply(hourSnap(true), midnight)
	if calls != 2 {
		t.Fatalf("new local day ran %d queries in total, want 2", calls)
	}
}

func TestHourProfileCacheFailureBacksOff(t *testing.T) {
	var c hourProfileCache
	var calls int
	fetch := func(context.Context, time.Time) (map[string][]store.Point, error) {
		calls++
		return nil, errors.New("statement timeout")
	}
	for _, step := range []struct {
		after time.Duration
		want  int
	}{{0, 1}, {29 * time.Minute, 1}, {30 * time.Minute, 2}} {
		c.apply(context.Background(), hourSnap(true), hourNow.Add(step.after), fetch)
		c.wg.Wait()
		if calls != step.want {
			t.Errorf("after %v: %d queries, want %d", step.after, calls, step.want)
		}
	}
}

func TestHourProfileCacheNeverBlocksTheBuild(t *testing.T) {
	var c hourProfileCache
	block := make(chan struct{})
	fetch := func(context.Context, time.Time) (map[string][]store.Point, error) {
		<-block
		return nil, nil
	}
	done := make(chan struct{})
	go func() {
		c.apply(context.Background(), hourSnap(true), hourNow, fetch)
		c.apply(context.Background(), hourSnap(true), hourNow.Add(time.Second), fetch)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Error("apply blocked on a running refresh")
	}
	close(block)
	c.wg.Wait()
}
