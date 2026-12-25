package uv

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"kanarche.eu/internal/config"
	"kanarche.eu/internal/snapshot"
)

// Collector refreshes the cache for every area the snapshot knows.
type Collector struct {
	cfg    config.UV
	client *Client
	cache  *Cache
	holder *snapshot.Holder
	clock  func() time.Time
}

func NewCollector(cfg config.UV, cache *Cache, holder *snapshot.Holder) *Collector {
	return &Collector{cfg: cfg, client: New(cfg), cache: cache, holder: holder, clock: time.Now}
}

func (c *Collector) SetClockForTesting(clock func() time.Time) { c.clock = clock }

func (c *Collector) points() []Point {
	snap := c.holder.Load()
	if snap == nil {
		return nil
	}
	var out []Point
	for slug, m := range snap.KnownSlugs {
		if m.Kind != "country" {
			out = append(out, Point{Slug: slug, Lat: m.CentroidLat, Lon: m.CentroidLon})
		}
	}
	return out
}

func (c *Collector) fetch(ctx context.Context) (int, error) {
	points := c.points()
	if len(points) == 0 {
		return 0, errors.New("uv: no areas yet")
	}
	hours, err := c.client.Fetch(ctx, points)
	if err != nil {
		return 0, err
	}
	c.cache.Store(hours, c.clock())
	return len(hours), nil
}

// Cycle fetches once and returns how long to wait before the next one. A
// failure keeps the cached data.
func (c *Collector) Cycle(ctx context.Context) time.Duration {
	n, err := c.fetch(ctx)
	if err != nil {
		slog.Error("uv cycle failed", "error", err)
		return c.cfg.RetryInterval
	}
	slog.Info("uv cycle complete", "areas", n)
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
