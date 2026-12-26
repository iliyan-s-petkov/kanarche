package snapshot

import (
	"cmp"
	"slices"

	"kanarche.eu/internal/store"
	"kanarche.eu/internal/upstream"
)

// SensorLocation is where one sensor is and which area page owns it.
//
// It exists for the deep link: /en/#sensor=11338 carries the id in a fragment,
// which never reaches the server, so a page opened on that URL has nothing but
// an id and would otherwise draw the whole country. The only values here are the
// station's current ones, for comparing a sensor outside the loaded area.
type SensorLocation struct {
	SensorID int64   `json:"id"`
	Lon      float64 `json:"lon"`
	Lat      float64 `json:"lat"`
	// Slug is the smallest known area containing the sensor, or empty when
	// none of its areas are in this snapshot.
	Slug string `json:"slug"`
	// Station is shared by every member of one station.
	Station *LocatedStation `json:"station,omitempty"`
}

// LocatedStation is what a chart needs to draw this sensor's station next to another one.
type LocatedStation struct {
	ID      int64              `json:"id"`             // lowest member id, the station id the client uses
	Name    string             `json:"name,omitempty"` // station_name of an official station
	Values  map[string]float64 `json:"values"`         // metric to current usable value
	Sources map[string]int64   `json:"sources"`        // metric to the device that measures it
}

// locatedStations answers each sensor id with its station. Per metric the first
// member by id with a non-faulty value wins, else the first that measures it.
func locatedStations(sensors []store.SensorReading) map[int64]*LocatedStation {
	sorted := slices.Clone(sensors)
	slices.SortFunc(sorted, func(a, b store.SensorReading) int { return cmp.Compare(a.SensorID, b.SensorID) })
	ids := stationIDs(sorted)
	metrics := upstream.CanonicalMetrics()

	byStation := make(map[int64]*LocatedStation, len(sorted))
	out := make(map[int64]*LocatedStation, len(sorted))
	for i, sr := range sorted {
		st := byStation[ids[i]]
		if st == nil {
			st = &LocatedStation{ID: ids[i], Values: map[string]float64{}, Sources: map[string]int64{}}
			byStation[ids[i]] = st
		}
		out[sr.SensorID] = st
		st.Name = cmp.Or(st.Name, sr.StationName)
		for _, m := range measuresOf(sr, metrics) {
			if _, done := st.Values[m]; done {
				continue
			}
			if v, ok := sr.Values[m]; ok && !slices.Contains(sr.Faulty, m) {
				st.Values[m], st.Sources[m] = v, sr.SensorID
			} else if _, named := st.Sources[m]; !named {
				st.Sources[m] = sr.SensorID
			}
		}
	}
	return out
}

// areaKindRank ranks an area kind by how tightly it wraps a sensor: a sensor
// sits in an oblast and usually in a city and a neighbourhood too, and the deep
// link wants the smallest, because that is the page whose sensor list holds it.
var areaKindRank = map[string]int{"oblast": 1, "city": 2, "town": 2, "neighbourhood": 3}

func sensorLocationsFrom(sensors []store.SensorReading, known map[string]AreaMeta) map[int64]SensorLocation {
	out := make(map[int64]SensorLocation, len(sensors))
	stations := locatedStations(sensors)
	for _, sr := range sensors {
		loc := SensorLocation{SensorID: sr.SensorID, Lon: sr.Lon, Lat: sr.Lat, Station: stations[sr.SensorID]}
		best := 0
		for _, slug := range sr.AreaSlugs {
			meta, ok := known[slug]
			if !ok {
				continue
			}
			if rank := areaKindRank[meta.Kind]; rank > best {
				best, loc.Slug = rank, slug
			}
		}
		out[sr.SensorID] = loc
	}
	return out
}
