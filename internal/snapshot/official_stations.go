package snapshot

import (
	"maps"
	"slices"
	"sort"
	"time"

	"kanarche.eu/internal/store"
	"kanarche.eu/internal/upstream/eea"
)

// StationReading is the latest value of each pollutant of one official station, each with its measurement time.
// A station with no fresh reading has no Values and no times.
type StationReading struct {
	Values map[string]float64
	Times  map[string]time.Time
	// siteIDs names, per metric, the site of the device that measured it: the id a panel opens by.
	siteIDs map[string]int64
	// LastSeen is the newest measurement time among tableMetrics, what the area table prints.
	LastSeen time.Time
	// LastReading is the newest usable reading of any pollutant, up to stationHistoryWindow old. Zero when there is none.
	LastReading time.Time
	// Day24Mean is the mean of the last 24 hourly values per dayMeanMetrics metric.
	// A metric is absent when fewer than minHourlyMeanPoints hours have a value.
	Day24Mean map[string]float64
	// Hours are the hourly values per pollutant over stationHoursWindow, oldest first.
	Hours map[string][]store.Point
	// Last is the newest hour of each pollutant within stationHistoryWindow and the device that measured it.
	Last map[string]store.OfficialLast
	// Faulty marks the metrics whose value comes from a device that is faulty now.
	Faulty map[string]bool
	// Near are the closest citizen sensors with a PM10 value, nearest first.
	Near []NearSensor
}

// tableMetrics are the metrics an area page tabulates for an official station.
var tableMetrics = []string{"P2", "P1", "NO2", "O3"}

// stationMetrics are every pollutant GET /api/v1/stations publishes.
var stationMetrics = append(slices.Clone(tableMetrics), "SO2", "CO", "C6H6", "NOX")

// stationReadingsFrom keys every registry station by its EoI code, then fills it from the fresh readings.
// The registry only names the station: its LastSeen is not used, so a station with no fresh reading has a zero time.
// An official device is one sampling point, so one pollutant: its LastSeen is that value's measurement time.
// A station has several devices: a metric comes from the one that measured it last.
func stationReadingsFrom(registry, fresh []store.SensorReading) map[string]StationReading {
	out := map[string]StationReading{}
	for _, sr := range registry {
		if sr.Source == "eea" && sr.StationCode != "" {
			out[sr.StationCode] = StationReading{}
		}
	}
	sites := stationIDs(fresh)
	for i, sr := range fresh {
		if sr.Source != "eea" || sr.StationCode == "" {
			continue
		}
		r := out[sr.StationCode]
		if r.Values == nil {
			r.Values, r.Times = map[string]float64{}, map[string]time.Time{}
			r.Faulty, r.siteIDs = map[string]bool{}, map[string]int64{}
		}
		for _, m := range stationMetrics {
			v, ok := sr.Values[m]
			if !ok || !sr.LastSeen.After(r.Times[m]) {
				continue
			}
			r.Values[m], r.Times[m], r.siteIDs[m] = v, sr.LastSeen, sites[i]
			r.Faulty[m] = slices.Contains(sr.Faulty, m)
			if slices.Contains(tableMetrics, m) && sr.LastSeen.After(r.LastSeen) {
				r.LastSeen = sr.LastSeen
			}
		}
		out[sr.StationCode] = r
	}
	return out
}

type stationsPayload struct {
	GeneratedAt time.Time      `json:"generated_at"`
	Stations    []stationEntry `json:"stations"`
}

func (p stationsPayload) withoutGeneratedAt() any {
	p.GeneratedAt = time.Time{}
	return p
}

var _ canonicalisable = stationsPayload{}

type stationEntry struct {
	Code   string                  `json:"code"`
	Name   string                  `json:"name"`
	Lat    float64                 `json:"lat"`
	Lon    float64                 `json:"lon"`
	Values map[string]stationValue `json:"values"`
}

type stationValue struct {
	Value float64   `json:"value"`
	Time  time.Time `json:"time"`
	// SensorID is the site id the map opens the station's panel by.
	SensorID int64 `json:"sensor_id"`
}

// stationsPayloadFrom lists every registry station by code, fresh or not. Faulty metrics are left out,
// as they are from the hexagons.
func stationsPayloadFrom(now time.Time, registry, fresh []store.SensorReading) stationsPayload {
	positions := officialStationsFrom(registry)
	readings := stationReadingsFrom(registry, withoutFaulty(fresh))
	out := stationsPayload{GeneratedAt: now, Stations: make([]stationEntry, 0, len(positions))}
	for _, code := range slices.Sorted(maps.Keys(positions)) {
		info, _ := eea.LookupStationInfo(code)
		e := stationEntry{Code: code, Name: info.Name, Lat: positions[code].Lat, Lon: positions[code].Lon, Values: map[string]stationValue{}}
		for m, v := range readings[code].Values {
			e.Values[m] = stationValue{Value: v, Time: readings[code].Times[m].UTC(), SensorID: readings[code].siteIDs[m]}
		}
		out.Stations = append(out.Stations, e)
	}
	return out
}

// OfficialStation is where one ИАОС station stands, keyed by its EoI code. The name and classification live
// in the committed table in the eea package; the position is what the snapshot adds.
type OfficialStation struct {
	Code     string
	Lon, Lat float64
}

// officialStationsFrom lists every EEA station among the sensors by its EoI code.
func officialStationsFrom(sensors []store.SensorReading) map[string]OfficialStation {
	out := map[string]OfficialStation{}
	for _, sr := range sensors {
		if sr.Source != "eea" || sr.StationCode == "" {
			continue
		}
		out[sr.StationCode] = OfficialStation{Code: sr.StationCode, Lon: sr.Lon, Lat: sr.Lat}
	}
	return out
}

// stationCodesByArea lists the EEA station codes inside each area, sorted. The area link comes from the
// database's point-in-polygon test, so a station is inside every area that contains it.
func stationCodesByArea(sensors []store.SensorReading) map[string][]string {
	seen := map[string]map[string]bool{}
	for _, sr := range sensors {
		if sr.Source != "eea" || sr.StationCode == "" {
			continue
		}
		for _, slug := range sr.AreaSlugs {
			if seen[slug] == nil {
				seen[slug] = map[string]bool{}
			}
			seen[slug][sr.StationCode] = true
		}
	}
	out := make(map[string][]string, len(seen))
	for slug, codes := range seen {
		list := make([]string, 0, len(codes))
		for c := range codes {
			list = append(list, c)
		}
		sort.Strings(list)
		out[slug] = list
	}
	return out
}
