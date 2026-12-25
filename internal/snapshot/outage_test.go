package snapshot

import (
	"strings"
	"testing"
	"time"

	"kanarche.eu/internal/store"
)

func TestCommunitySilent(t *testing.T) {
	official := store.SensorReading{Source: "eea"}
	for name, tc := range map[string]struct {
		sensors []store.SensorReading
		want    bool
	}{
		"official only":  {[]store.SensorReading{official}, true},
		"no sensors":     {nil, true},
		"both":           {[]store.SensorReading{official, {Source: "sensor.community"}}, false},
		"unnamed source": {[]store.SensorReading{{}}, false},
	} {
		if got := communitySilent(tc.sensors); got != tc.want {
			t.Errorf("%s: communitySilent = %v, want %v", name, got, tc.want)
		}
	}
}

// The grid, its viewport clip and the point tier are three builders; the reader must see the notice in all of them.
func TestOutageIsInEveryHexBody(t *testing.T) {
	since := time.Date(2026, 12, 25, 2, 5, 49, 0, time.UTC)
	const field = `"community_down_since":"2026-12-25T02:05:49Z"`
	box := BBox{W: 23, S: 42, E: 24, N: 43}
	sensors := []store.SensorReading{{SensorID: 1, Source: "eea", Lon: 23.32, Lat: 42.69, Values: map[string]float64{"P2": 9}}}

	bodies := func(at time.Time) map[string]string {
		s := &Snapshot{GeneratedAt: since, bodies: &bodyCache{}, communityDownSince: at}
		if err := buildHexes(s, sensors, since); err != nil {
			t.Fatal(err)
		}
		clipped, err := s.HexBody(HexResolutionKM, box, true)
		if err != nil {
			t.Fatal(err)
		}
		point, err := s.PointBody(box)
		if err != nil {
			t.Fatal(err)
		}
		return map[string]string{"national": string(s.Hexes.JSON), "clipped": string(clipped.JSON), "point": string(point.JSON)}
	}

	for name, body := range bodies(since) {
		if !strings.Contains(body, field) {
			t.Errorf("%s body lacks %s: %s", name, field, body)
		}
	}
	for name, body := range bodies(time.Time{}) {
		if strings.Contains(body, "community_down_since") {
			t.Errorf("%s body names an outage while there is none: %s", name, body)
		}
	}
}

// A 24h or 7d window still holds the community sensors, so "only official stations" is false there.
func TestWindowDoesNotInheritTheOutage(t *testing.T) {
	live := &Snapshot{communityDownSince: time.Now()}
	if got := live.windowShell().communityDownSince; !got.IsZero() {
		t.Errorf("window communityDownSince = %v, want zero", got)
	}
}
