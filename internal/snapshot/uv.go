package snapshot

import (
	"slices"
	"sort"
)

const (
	uvAttributionText = "UV index forecast by Open-Meteo.com, CC BY 4.0"
	uvAttributionURL  = "https://open-meteo.com/"
)

// UVArea is one province of GET /api/v1/uv: today's rounded peak and its level.
type UVArea struct {
	Slug  string `json:"slug"`
	Value int    `json:"value"`
	Level int    `json:"level"`
}

type uvMapPayload struct {
	Date        string            `json:"date"`
	Forecast    bool              `json:"forecast"`
	Areas       []UVArea          `json:"areas"`
	Attribution pollenAttribution `json:"attribution"`
}

func (p uvMapPayload) withoutGeneratedAt() any { return p }

var _ canonicalisable = uvMapPayload{}

// ProvinceSlugs are the areas /api/v1/boundaries draws, sorted.
func (s *Snapshot) ProvinceSlugs() []string {
	var out []string
	for slug, m := range s.KnownSlugs {
		if slices.Contains(countryKinds, m.Kind) {
			out = append(out, slug)
		}
	}
	sort.Strings(out)
	return out
}

// UVMapBody encodes GET /api/v1/uv. The UV cache is not part of the snapshot, so the api package supplies the values.
func UVMapBody(date string, areas []UVArea) (Body, error) {
	return encode(uvMapPayload{
		Date: date, Forecast: true, Areas: areas,
		Attribution: pollenAttribution{Text: uvAttributionText, URL: uvAttributionURL},
	})
}
