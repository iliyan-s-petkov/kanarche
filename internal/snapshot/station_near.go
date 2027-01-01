package snapshot

import (
	"cmp"
	"math"
	"slices"

	"kanarche.eu/internal/store"
)

const (
	nearSensorCount = 3
	// nearSensorKm keeps a sensor in another town off a station page.
	nearSensorKm = 5.0
)

// NearSensor is a citizen sensor close to an official station.
type NearSensor struct {
	SensorID int64
	P1       float64
	Km       float64
}

// nearCitizenSensors are the closest healthy citizen sensors with a PM10 value, nearest first.
func nearCitizenSensors(at OfficialStation, sensors []store.SensorReading) []NearSensor {
	const kmPerDegree = 111.195
	perLon := kmPerDegree * math.Cos(at.Lat*math.Pi/180)
	var out []NearSensor
	for _, sr := range sensors {
		p1, ok := sr.Values["P1"]
		if !ok || sr.Source == "eea" || sr.Quality != "ok" || slices.Contains(sr.Faulty, "P1") {
			continue
		}
		// A flat projection is exact enough over a few kilometres.
		km := math.Hypot((sr.Lat-at.Lat)*kmPerDegree, (sr.Lon-at.Lon)*perLon)
		if km <= nearSensorKm {
			out = append(out, NearSensor{SensorID: sr.SensorID, P1: p1, Km: km})
		}
	}
	slices.SortFunc(out, func(a, b NearSensor) int {
		return cmp.Or(cmp.Compare(a.Km, b.Km), cmp.Compare(a.SensorID, b.SensorID))
	})
	return out[:min(len(out), nearSensorCount)]
}
