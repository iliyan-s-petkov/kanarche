package snapshot

import (
	"context"
	"errors"
	"testing"

	"kanarche.eu/internal/store"
)

func TestAirForecastByAreaAndFailedRead(t *testing.T) {
	empty := func() *Snapshot {
		return &Snapshot{KnownSlugs: map[string]AreaMeta{"sofia": {Slug: "sofia"}, "varna": {Slug: "varna"}}}
	}
	ok := func(context.Context) ([]store.AirForecast, error) {
		return []store.AirForecast{{Slug: "sofia", Day: "2026-12-28"}, {Slug: "sofia", Day: "2026-12-29"}, {Slug: "gone"}}, nil
	}
	first := empty()
	buildAirForecast(context.Background(), ok, nil, first)
	if n := len(first.KnownSlugs["sofia"].AirForecast); n != 2 || first.KnownSlugs["varna"].AirForecast != nil || len(first.KnownSlugs) != 2 {
		t.Fatalf("sofia has %d days, areas %+v", n, first.KnownSlugs)
	}

	fail := func(context.Context) ([]store.AirForecast, error) { return nil, errors.New("down") }
	next := empty()
	buildAirForecast(context.Background(), fail, first, next)
	if n := len(next.KnownSlugs["sofia"].AirForecast); n != 2 {
		t.Errorf("after a failed read sofia has %d days, want the 2 of the previous snapshot", n)
	}
	buildAirForecast(context.Background(), fail, nil, empty()) // the first build has no previous snapshot
}
