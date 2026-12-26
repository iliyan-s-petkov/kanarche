package meteoalarm

import (
	"sort"
	"sync"
	"time"
)

// Text is one language of a warning, exactly as NIMH wrote it.
type Text struct{ Headline, Description string }

type Warning struct {
	Level                int      // 2 yellow, 3 orange, 4 red
	Slugs                []string // sorted
	Sent, Onset, Expires time.Time
	BG, EN               Text
}

// Cache is the last successful fetch. A nil Cache holds nothing.
type Cache struct {
	staleAfter time.Duration

	mu       sync.RWMutex
	warnings []Warning
	fetched  time.Time
}

func NewCache(staleAfter time.Duration) *Cache { return &Cache{staleAfter: staleAfter} }

// Store replaces the data and sorts w. The caller must not change w afterwards.
func (c *Cache) Store(w []Warning, fetched time.Time) {
	sort.SliceStable(w, func(i, j int) bool {
		if w[i].Level != w[j].Level {
			return w[i].Level > w[j].Level
		}
		return w[i].Onset.Before(w[j].Onset)
	})
	c.mu.Lock()
	defer c.mu.Unlock()
	c.warnings, c.fetched = w, fetched
}

// Current is false when nothing was fetched or the last fetch is older than stale_after.
// The slice holds unexpired warnings, highest level first, then earliest onset. It can be empty.
func (c *Cache) Current(now time.Time) ([]Warning, bool) {
	if c == nil {
		return nil, false
	}
	c.mu.RLock()
	all, fetched := c.warnings, c.fetched
	c.mu.RUnlock()
	if now.Sub(fetched) > c.staleAfter {
		return nil, false
	}
	var out []Warning
	for _, w := range all {
		if w.Expires.After(now) {
			out = append(out, w)
		}
	}
	return out, true
}
