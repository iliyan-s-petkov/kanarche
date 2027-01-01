package web_test

import (
	"strings"
	"testing"
	"time"

	"kanarche.eu/internal/snapshot"
)

func cardsSnapshot() *snapshot.Snapshot {
	return &snapshot.Snapshot{
		GeneratedAt: time.Now(),
		KnownSlugs: map[string]snapshot.AreaMeta{
			"pleven": {Slug: "pleven", Kind: "oblast", NameBG: "Плевен", NameEN: "Pleven", Covered: true, SensorCount: 10,
				Values: map[string]float64{"P2": 19.6, "P1": 29.6, "C6H6": 1.4, "CO": 2190, "temperature": 11.6, "humidity": 100, "pressure": 1003.5}},
		},
	}
}

func TestHomeCardsHaveNoRing(t *testing.T) {
	body := fetch(t, renderer(t, rankingSnapshot()), "/").Body.String()
	if strings.Contains(body, `class="gauge`) {
		t.Error("the home strip still draws a ring")
	}
	if !strings.Contains(body, `class="readout__bar"`) {
		t.Error("the home PM cards lost their band bar")
	}
}
