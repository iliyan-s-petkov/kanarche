package snapshot

import (
	"time"

	"kanarche.eu/internal/meteoalarm"
)

type weatherWarningText struct {
	Headline    string `json:"headline"`
	Description string `json:"description"`
}

type weatherWarning struct {
	Level   int                `json:"level"`
	Areas   []string           `json:"areas"`
	Sent    time.Time          `json:"sent"`
	Onset   time.Time          `json:"onset"`
	Expires time.Time          `json:"expires"`
	BG      weatherWarningText `json:"bg"`
	EN      weatherWarningText `json:"en"`
}

type weatherWarningsPayload struct {
	Warnings []weatherWarning `json:"warnings"`
}

func (p weatherWarningsPayload) withoutGeneratedAt() any { return p }

var _ canonicalisable = weatherWarningsPayload{}

// WeatherWarningsBody encodes GET /api/v1/weather-warnings.
func WeatherWarningsBody(warnings []meteoalarm.Warning) (Body, error) {
	p := weatherWarningsPayload{Warnings: make([]weatherWarning, 0, len(warnings))}
	for _, w := range warnings {
		p.Warnings = append(p.Warnings, weatherWarning{
			Level: w.Level, Areas: w.Slugs,
			Sent: w.Sent.UTC(), Onset: w.Onset.UTC(), Expires: w.Expires.UTC(),
			BG: weatherWarningText(w.BG), EN: weatherWarningText(w.EN),
		})
	}
	return encode(p)
}
