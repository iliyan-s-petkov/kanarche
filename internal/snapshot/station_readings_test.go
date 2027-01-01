package snapshot

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"kanarche.eu/internal/config"
	"kanarche.eu/internal/store"
	"kanarche.eu/internal/upstream/eea"
)

// A fresh station carries its latest values and last time. A stale one has no values and no time: the
// registry's last_seen is an ingest stamp, so it must not show as a measurement time.
func TestBuildSensorsKeepsOfficialReadingsPerStation(t *testing.T) {
	now := time.Date(2026, 11, 19, 13, 0, 0, 0, time.UTC)
	seen := now.Add(-10 * time.Minute)
	old := now.Add(-5 * 24 * time.Hour)
	h := NewHolder(config.Series{DefaultMetric: "P2", DefaultWindow: time.Hour}, config.Wind{})
	snap := &Snapshot{
		KnownSlugs:  map[string]AreaMeta{"sofia": {Slug: "sofia", Covered: true, SensorCount: 1}},
		AreaSensors: map[string]Body{},
		AreaSeries:  map[string]Body{},
	}
	live := officialSensor(1001, "BG0050A", 23.31, 42.68, "sofia")
	live.Values = map[string]float64{"P2": 12, "P1": 20, "NO2": 31}
	live.LastSeen = seen
	staleReg := officialSensor(1002, "BG0052A", 23.40, 42.66, "sofia")
	staleReg.LastSeen = old
	registry := []store.SensorReading{officialSensor(1001, "BG0050A", 23.31, 42.68, "sofia"), staleReg}

	if _, err := buildSensors(snap, h, []store.SensorReading{live}, registry, nil, nil, 0, nil, now); err != nil {
		t.Fatal(err)
	}
	got := snap.StationReadings["BG0050A"]
	if got.Values["P2"] != 12 || got.Values["NO2"] != 31 || !got.LastSeen.Equal(seen) {
		t.Errorf("fresh station = %+v, want P2 12, NO2 31, seen %v", got, seen)
	}
	if _, has := got.Values["O3"]; has {
		t.Errorf("fresh station invented an O3 value: %+v", got)
	}
	stale, ok := snap.StationReadings["BG0052A"]
	if !ok || len(stale.Values) != 0 || !stale.LastSeen.IsZero() {
		t.Errorf("stale station = %+v (present %v), want no values and no time", stale, ok)
	}
}

// A station the registry knows but no fresh reading covers gets an entry with no values and a zero time,
// even when the registry row carries a last_seen.
func TestStationReadingsFromRegistryOnlyStationHasNoTime(t *testing.T) {
	regSeen := time.Date(2026, 11, 19, 17, 19, 0, 0, time.UTC)
	reg := officialSensor(1, "BG0052A", 23.4, 42.66)
	reg.LastSeen = regSeen
	got, ok := stationReadingsFrom([]store.SensorReading{reg}, nil)["BG0052A"]
	if !ok {
		t.Fatalf("registry-only station has no entry")
	}
	if len(got.Values) != 0 || !got.LastSeen.IsZero() {
		t.Errorf("registry-only station = %+v, want no values and no time", got)
	}
}

// Two devices of one station: each metric comes from the device that measured it last, with that time.
func TestStationReadingsFromMergesDevicesOfOneStation(t *testing.T) {
	t1 := time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC)
	t2 := t1.Add(time.Hour)
	a := officialSensor(1, "BG0050A", 23.3, 42.6)
	a.Values, a.LastSeen = map[string]float64{"P2": 5}, t1
	b := officialSensor(2, "BG0050A", 23.3, 42.6)
	b.Values, b.LastSeen = map[string]float64{"P2": 9, "O3": 70}, t2
	got := stationReadingsFrom(nil, []store.SensorReading{a, b})["BG0050A"]
	if got.Values["P2"] != 9 || got.Values["O3"] != 70 || !got.Times["P2"].Equal(t2) || !got.LastSeen.Equal(t2) {
		t.Errorf("merged = %+v", got)
	}
	got = stationReadingsFrom(nil, []store.SensorReading{b, a})["BG0050A"]
	if got.Values["P2"] != 9 || !got.Times["P2"].Equal(t2) {
		t.Errorf("reversed order = %+v", got)
	}
}

// A newer gas reading must not move the time of the area table, which has no column for it.
func TestStationReadingsFromTableTimeIgnoresUntabulatedMetrics(t *testing.T) {
	t1 := time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC)
	a := officialSensor(1, "BG0050A", 23.3, 42.6)
	a.Values, a.LastSeen = map[string]float64{"P2": 5}, t1
	b := officialSensor(2, "BG0050A", 23.3, 42.6)
	b.Values, b.LastSeen = map[string]float64{"SO2": 9}, t1.Add(time.Hour)
	got := stationReadingsFrom(nil, []store.SensorReading{a, b})["BG0050A"]
	if !got.LastSeen.Equal(t1) || got.Values["SO2"] != 9 {
		t.Errorf("got %+v, want LastSeen %v and SO2 9", got, t1)
	}
}

// One entry per station, ordered by code: a stale station keeps its entry with no values, a faulty
// metric is left out, and each value carries its own time.
// sensor_id is the site id the map opens a panel by, so both devices of a station carry the lowest one.
func TestStationsPayload(t *testing.T) {
	now := time.Date(2026, 11, 19, 13, 0, 0, 0, time.UTC)
	no2At, so2At := now.Add(-time.Hour), now.Add(-3*time.Hour)
	registry := []store.SensorReading{
		officialSensor(3, "BG0052A", 23.4, 42.66),
		officialSensor(1, "BG0050A", 23.31, 42.68),
		officialSensor(2, "BG0050A", 23.31, 42.68),
	}
	no2 := officialSensor(1, "BG0050A", 23.31, 42.68)
	no2.Values, no2.LastSeen = map[string]float64{"NO2": 31}, no2At
	so2 := officialSensor(2, "BG0050A", 23.31, 42.68)
	so2.Values, so2.LastSeen = map[string]float64{"SO2": 5, "CO": 1}, so2At
	so2.Faulty = []string{"CO"}

	body, err := encode(stationsPayloadFrom(now, registry, []store.SensorReading{no2, so2}))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"generated_at":"2026-11-19T13:00:00Z","stations":[` +
		`{"code":"BG0050A","name":"NAME","lat":42.68,"lon":23.31,"values":{` +
		`"NO2":{"value":31,"time":"2026-11-19T12:00:00Z","sensor_id":1},"SO2":{"value":5,"time":"2026-11-19T10:00:00Z","sensor_id":1}}},` +
		`{"code":"BG0052A","name":"NAME2","lat":42.66,"lon":23.4,"values":{}}]}`
	info, ok := eea.LookupStationInfo("BG0050A")
	info2, ok2 := eea.LookupStationInfo("BG0052A")
	if !ok || !ok2 {
		t.Fatal("test codes are not in the committed station table")
	}
	want = strings.Replace(strings.Replace(want, `"NAME"`, strconv.Quote(info.Name), 1), `"NAME2"`, strconv.Quote(info2.Name), 1)
	if got := string(body.JSON); got != want {
		t.Errorf("body =\n%s\nwant\n%s", got, want)
	}
}

// Faulty follows the device the value comes from.
func TestStationReadingsMarkTheFaultyDevice(t *testing.T) {
	old := store.SensorReading{Source: "eea", StationCode: "BG0050A", LastSeen: time.Unix(1000, 0), Values: map[string]float64{"P1": 1}, Faulty: []string{"P1"}}
	newer := store.SensorReading{Source: "eea", StationCode: "BG0050A", LastSeen: time.Unix(2000, 0), Values: map[string]float64{"P1": 2}}
	if r := stationReadingsFrom(nil, []store.SensorReading{old, newer})["BG0050A"]; r.Faulty["P1"] {
		t.Error("a healthy newer value is marked faulty")
	}
	old.LastSeen = time.Unix(3000, 0)
	for _, fresh := range [][]store.SensorReading{{old, newer}, {newer, old}} {
		if r := stationReadingsFrom(nil, fresh)["BG0050A"]; !r.Faulty["P1"] || r.Values["P1"] != 1 {
			t.Errorf("reading = %+v, want the faulty device's value marked", r)
		}
	}
}
