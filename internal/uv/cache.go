package uv

import (
	"math"
	"sync"
	"time"
)

// Day is one complete local day, hours in order.
type Day struct {
	Hours []Hour
	// Peak is the unrounded maximum, PeakHour the first local hour that has it.
	Peak     float64
	PeakHour int
}

// Forecast is what a page shows for one area.
type Forecast struct {
	Today Day
	// Tomorrow is nil when that day is not complete.
	Tomorrow *Day
	// Now is the value of the current hour.
	Now float64
}

// Level is 0 (low) to 4 (extreme), taken from the rounded value.
func Level(v float64) int {
	switch n := math.Round(v); {
	case n <= 2:
		return 0
	case n <= 5:
		return 1
	case n <= 7:
		return 2
	case n <= 10:
		return 3
	}
	return 4
}

// Cache is the last successful fetch. A nil Cache holds nothing.
type Cache struct {
	staleAfter time.Duration
	loc        *time.Location

	mu      sync.RWMutex
	hours   map[string][]Hour
	fetched time.Time
}

func NewCache(staleAfter time.Duration) *Cache {
	loc, err := time.LoadLocation("Europe/Sofia")
	if err != nil {
		loc = time.UTC
	}
	return &Cache{staleAfter: staleAfter, loc: loc}
}

// Store replaces the data. The caller must not change hours afterwards.
func (c *Cache) Store(hours map[string][]Hour, fetched time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.hours, c.fetched = hours, fetched
}

// Forecast is false unless the data is fresh and covers the whole of today.
func (c *Cache) Forecast(slug string, now time.Time) (Forecast, bool) {
	if c == nil {
		return Forecast{}, false
	}
	c.mu.RLock()
	hours, fetched := c.hours[slug], c.fetched
	c.mu.RUnlock()
	if now.Sub(fetched) > c.staleAfter {
		return Forecast{}, false
	}
	local := now.In(c.loc)
	midnight := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, c.loc)
	today, ok := c.day(hours, midnight)
	if !ok {
		return Forecast{}, false
	}
	f := Forecast{Today: today}
	for _, h := range today.Hours {
		if !h.At.After(now) {
			f.Now = h.Value
		}
	}
	if d, ok := c.day(hours, midnight.AddDate(0, 0, 1)); ok {
		f.Tomorrow = &d
	}
	return f, true
}

// day collects the local day starting at midnight, 23, 24 or 25 hours long.
func (c *Cache) day(hours []Hour, midnight time.Time) (Day, bool) {
	next := midnight.AddDate(0, 0, 1)
	var d Day
	for _, h := range hours {
		if h.At.Before(midnight) || !h.At.Before(next) {
			continue
		}
		h.At = h.At.In(c.loc)
		if len(d.Hours) == 0 || h.Value > d.Peak {
			d.Peak, d.PeakHour = h.Value, h.At.Hour()
		}
		d.Hours = append(d.Hours, h)
	}
	return d, len(d.Hours) == int(next.Sub(midnight)/time.Hour)
}
