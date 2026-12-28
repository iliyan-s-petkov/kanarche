package fires

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"time"

	"kanarche.eu/internal/config"
)

// Collector refreshes the cache from the satellite files.
type Collector struct {
	cfg   config.Fires
	http  *http.Client
	cache *Cache
}

func NewCollector(cfg config.Fires, cache *Cache) *Collector {
	return &Collector{cfg: cfg, http: &http.Client{Timeout: cfg.RequestTimeout}, cache: cache}
}

// Cycle fetches every satellite once and returns how long to wait before the
// next cycle. A satellite that fails keeps its cached data.
func (c *Collector) Cycle(ctx context.Context) time.Duration {
	wait := c.cfg.PollInterval
	for _, name := range slices.Sorted(maps.Keys(c.cfg.URLs)) {
		found, modified, err := c.fetch(ctx, name, c.cache.modified(name))
		switch {
		case errors.Is(err, errNotModified):
		case err != nil:
			slog.Error("fires cycle failed", "satellite", name, "error", err)
			wait = c.cfg.RetryInterval
		default:
			c.cache.Store(name, found, modified)
			slog.Info("fires cycle complete", "satellite", name, "fires", len(found))
		}
	}
	return wait
}

// Loop runs until ctx is done.
func (c *Collector) Loop(ctx context.Context) {
	for {
		t := time.NewTimer(c.Cycle(ctx))
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
	}
}
