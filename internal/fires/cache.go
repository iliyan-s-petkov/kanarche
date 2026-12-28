package fires

import (
	"maps"
	"slices"
	"sync"
	"time"
)

// window is the age of the oldest detection served.
const window = 24 * time.Hour

// Fire is one satellite pixel with a heat signal.
type Fire struct {
	Lat, Lon   float64
	Detected   time.Time // overpass, UTC
	Satellite  string
	Confidence string // nominal or high
	FRP        float64
	Static     bool // at a repeating, probably industrial, source
}

type file struct {
	fires    []Fire
	modified time.Time // Last-Modified of the download
}

// Cache is the last good file of each satellite. A nil Cache holds nothing.
type Cache struct {
	staleAfter time.Duration

	mu    sync.RWMutex
	files map[string]file
}

func NewCache(staleAfter time.Duration) *Cache {
	return &Cache{staleAfter: staleAfter, files: map[string]file{}}
}

// Store replaces one satellite's data. The caller must not change f afterwards.
func (c *Cache) Store(satellite string, f []Fire, modified time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.files[satellite] = file{fires: f, modified: modified}
}

// modified is the Last-Modified of the data held, zero without any.
func (c *Cache) modified(satellite string) time.Time {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.files[satellite].modified
}

// Current returns the detections of the last 24 hours and the satellites whose
// file is not older than stale_after. It is false when there is no such
// satellite: the state is unknown, which is not the same as no fires.
func (c *Cache) Current(now time.Time) ([]Fire, []string, bool) {
	if c == nil {
		return nil, nil, false
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	var out []Fire
	var satellites []string
	for _, name := range slices.Sorted(maps.Keys(c.files)) {
		f := c.files[name]
		if now.Sub(f.modified) > c.staleAfter {
			continue
		}
		satellites = append(satellites, name)
		for _, fire := range f.fires {
			if now.Sub(fire.Detected) <= window {
				out = append(out, fire)
			}
		}
	}
	return out, satellites, len(satellites) > 0
}
