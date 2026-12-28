package snapshot

import (
	"time"

	"kanarche.eu/internal/fires"
)

type fire struct {
	Lat        float64   `json:"lat"`
	Lon        float64   `json:"lon"`
	Detected   time.Time `json:"detected"`
	Satellite  string    `json:"satellite"`
	Confidence string    `json:"confidence"`
	FRP        float64   `json:"frp"`
	Static     bool      `json:"static"`
}

type firesPayload struct {
	Satellites []string `json:"satellites"`
	Fires      []fire   `json:"fires"`
}

func (p firesPayload) withoutGeneratedAt() any { return p }

var _ canonicalisable = firesPayload{}

// FiresBody encodes GET /api/v1/fires.
func FiresBody(satellites []string, found []fires.Fire) (Body, error) {
	p := firesPayload{Satellites: satellites, Fires: make([]fire, 0, len(found))}
	for _, f := range found {
		p.Fires = append(p.Fires, fire(f))
	}
	return encode(p)
}
