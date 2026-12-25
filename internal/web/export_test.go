package web

import "time"

// BigCitySlugs lets the external tests use the production city list.
var BigCitySlugs = bigCitySlugs

// SetUVClockForTesting pins the clock the UV pages read.
func (rr *Renderer) SetUVClockForTesting(now func() time.Time) { rr.uvNow = now }
