package store_test

import (
	"testing"
	"time"

	"kanarche.eu/internal/store"
)

func ptr(v float64) *float64 { return &v }

// airHours is n hours from start for one cell, with constant dust.
func airHours(lonC int, start time.Time, n int, pm10 func(i int) float64, dust *float64) []store.AirHour {
	out := make([]store.AirHour, n)
	for i := range out {
		out[i] = store.AirHour{LonC: lonC, LatC: 4260, ValidAt: start.Add(time.Duration(i) * time.Hour), PM10: pm10(i), Dust: dust}
	}
	return out
}

func flat(v float64) func(int) float64 { return func(int) float64 { return v } }

func airRun(at time.Time) store.AirForecastRun {
	return store.AirForecastRun{FetchedAt: at, Zone: "Europe/Sofia", ReachM: 25000, Country: "BG"}
}

// writeAir stores the hours and returns the newest run keyed by "slug day".
func writeAir(t *testing.T, ctx contextT, s *store.Store, hours []store.AirHour, at time.Time) map[string]store.AirForecast {
	t.Helper()
	if _, err := s.WriteAirForecast(ctx, hours, airRun(at)); err != nil {
		t.Fatalf("WriteAirForecast: %v", err)
	}
	rows, err := s.LatestAirForecast(ctx)
	if err != nil {
		t.Fatalf("LatestAirForecast: %v", err)
	}
	out := map[string]store.AirForecast{}
	for _, r := range rows {
		out[r.Slug+" "+r.Day] = r
	}
	return out
}

func TestLatestAirForecastEmpty(t *testing.T) {
	ctx, _, s := newStore(t)
	if rows, err := s.LatestAirForecast(ctx); err != nil || len(rows) != 0 {
		t.Errorf("LatestAirForecast on an empty table = %v, %v", rows, err)
	}
}

// A run stores the local today, +1 and +2, not the days around them.
func TestWriteAirForecastStoresThreeLocalDays(t *testing.T) {
	ctx, pool, s := newStore(t)
	seedAreaBuffer(t, ctx, pool, "town", "city", 23.4, 42.6, 3000)
	seedAreaBuffer(t, ctx, pool, "far", "city", 27.9, 43.2, 1000)
	// 00:00 UTC on 3 October to the end of 7 October; a value is its local day.
	start := time.Date(2026, 10, 3, 0, 0, 0, 0, time.UTC)
	sofia := time.FixedZone("EEST", 3*3600)
	hours := airHours(2340, start, 120, func(i int) float64 {
		return float64(start.Add(time.Duration(i) * time.Hour).In(sofia).Day())
	}, ptr(7))

	// 21:15 UTC on the 3rd is already the 4th in Sofia.
	at := time.Date(2026, 10, 3, 21, 15, 0, 0, time.UTC)
	got := writeAir(t, ctx, s, hours, at)
	if len(got) != 3 {
		t.Fatalf("got %+v, want three days for town only", got)
	}
	for day, mean := range map[string]float64{"2026-10-04": 4, "2026-10-05": 5, "2026-10-06": 6} {
		r := got["town "+day]
		if r.PM10 != mean || r.Hours != 24 || r.Dust == nil || *r.Dust != 7 || !r.FetchedAt.Equal(at) {
			t.Errorf("%s = %+v, want mean %v over 24 hours, dust 7", day, r, mean)
		}
	}
}

func TestWriteAirForecastCountsDSTDays(t *testing.T) {
	ctx, pool, s := newStore(t)
	seedAreaBuffer(t, ctx, pool, "town", "city", 23.4, 42.6, 3000)
	for _, tc := range []struct {
		midnight time.Time
		day      string
		hours    int
	}{
		{time.Date(2026, 3, 28, 22, 0, 0, 0, time.UTC), "2026-03-29", 23},
		{time.Date(2026, 10, 24, 21, 0, 0, 0, time.UTC), "2026-10-25", 25},
	} {
		// The hours next to the day are high, so one wrong hour moves the mean.
		hours := airHours(2340, tc.midnight.Add(-time.Hour), tc.hours+2, func(i int) float64 {
			if i == 0 || i == tc.hours+1 {
				return 1000
			}
			return 10
		}, ptr(1))
		got := writeAir(t, ctx, s, hours, tc.midnight.Add(9*time.Hour))
		if r := got["town "+tc.day]; r.Hours != tc.hours || r.PM10 != 10 {
			t.Errorf("%s = %+v, want 10 over %d hours", tc.day, r, tc.hours)
		}
	}
}

// Cells are averaged, but only those that cover the same number of hours.
func TestWriteAirForecastAveragesOnlyEquallyCoveredCells(t *testing.T) {
	ctx, pool, s := newStore(t)
	seedCountry(t, ctx, pool, "bulgaria", "BG", 23.1, 42.5, 23.7, 42.9)
	day0 := time.Date(2026, 10, 3, 21, 0, 0, 0, time.UTC)
	hours := airHours(2320, day0, 24, flat(10), ptr(1))
	hours = append(hours, airHours(2340, day0, 24, flat(20), ptr(3))...)
	hours = append(hours, airHours(2360, day0, 6, flat(900), ptr(900))...)

	got := writeAir(t, ctx, s, hours, day0.Add(12*time.Hour))
	if r := got["bulgaria 2026-10-04"]; r.PM10 != 15 || r.Hours != 24 || r.Dust == nil || *r.Dust != 2 {
		t.Errorf("got %+v, want pm10 15, dust 2, 24 hours", r)
	}
}

// Dust that misses an hour is not averaged under PM10's hour count.
func TestWriteAirForecastLeavesOutPartialDust(t *testing.T) {
	ctx, pool, s := newStore(t)
	seedAreaBuffer(t, ctx, pool, "town", "city", 23.4, 42.6, 3000)
	day0 := time.Date(2026, 10, 3, 21, 0, 0, 0, time.UTC)
	hours := airHours(2340, day0, 24, flat(10), ptr(5))
	hours[3].Dust = nil
	got := writeAir(t, ctx, s, hours, day0)
	if r := got["town 2026-10-04"]; r.PM10 != 10 || r.Hours != 24 || r.Dust != nil {
		t.Errorf("got %+v, want pm10 10 over 24 hours and no dust", r)
	}
}

// The same fetched_at replaces its rows; a later run is kept beside it.
func TestWriteAirForecastRepeatAndLaterRun(t *testing.T) {
	ctx, pool, s := newStore(t)
	seedAreaBuffer(t, ctx, pool, "town", "city", 23.4, 42.6, 3000)
	day0 := time.Date(2026, 10, 3, 21, 0, 0, 0, time.UTC)
	at := day0.Add(12 * time.Hour)
	count := func() (n int) {
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM air_forecast`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	writeAir(t, ctx, s, airHours(2340, day0, 24, flat(10), ptr(1)), at)
	got := writeAir(t, ctx, s, airHours(2340, day0, 20, flat(12), nil), at)
	if r := got["town 2026-10-04"]; count() != 1 || r.PM10 != 12 || r.Dust != nil || r.Hours != 20 {
		t.Errorf("after a repeat: %d rows, %+v; want 1 row with the second values", count(), r)
	}
	got = writeAir(t, ctx, s, airHours(2340, day0, 24, flat(30), ptr(1)), at.Add(3*time.Hour))
	if r := got["town 2026-10-04"]; count() != 2 || r.PM10 != 30 {
		t.Errorf("after a later run: %d rows, %+v; want 2 rows, newest 30", count(), r)
	}
}
