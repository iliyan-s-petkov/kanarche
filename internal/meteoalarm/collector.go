package meteoalarm

import (
	"context"
	"log/slog"
	"time"

	"kanarche.eu/internal/config"
)

// Collector refreshes the cache from the feed.
type Collector struct {
	cfg    config.MeteoAlarm
	client *Client
	cache  *Cache
	clock  func() time.Time
}

func NewCollector(cfg config.MeteoAlarm, cache *Cache) *Collector {
	return &Collector{cfg: cfg, client: New(cfg), cache: cache, clock: time.Now}
}

func (c *Collector) SetClockForTesting(clock func() time.Time) { c.clock = clock }

// Cycle fetches once and returns how long to wait before the next one. A
// failure keeps the cached data.
func (c *Collector) Cycle(ctx context.Context) time.Duration {
	now := c.clock()
	warnings, err := c.client.Fetch(ctx, now)
	if err != nil {
		slog.Error("meteoalarm cycle failed", "error", err)
		return c.cfg.RetryInterval
	}
	c.cache.Store(warnings, now)
	slog.Info("meteoalarm cycle complete", "warnings", len(warnings))
	return c.cfg.PollInterval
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
