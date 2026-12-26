package snapshot

import (
	"reflect"
	"testing"

	"kanarche.eu/internal/store"
)

func TestSensorLocationsPickTheSmallestArea(t *testing.T) {
	known := map[string]AreaMeta{
		"sofia":          {Slug: "sofia", Kind: "oblast"},
		"sofia-city":     {Slug: "sofia-city", Kind: "city"},
		"lozenets":       {Slug: "lozenets", Kind: "neighbourhood"},
		"plovdiv-oblast": {Slug: "plovdiv-oblast", Kind: "oblast"},
	}
	locs := sensorLocationsFrom([]store.SensorReading{
		// Neither first nor last in the slice, so neither "take the first" nor
		// "take the last" can pass this by accident: the slugs arrive
		// alphabetically ordered, which says nothing about how big an area is.
		{SensorID: 11338, Lon: 23.31, Lat: 42.69, AreaSlugs: []string{"sofia", "lozenets", "sofia-city"}},
		{SensorID: 22, Lon: 24.75, Lat: 42.14, AreaSlugs: []string{"plovdiv-oblast"}},
	}, known)

	got, ok := locs[11338]
	if !ok {
		t.Fatalf("sensor 11338 missing from %v", locs)
	}
	if got.Slug != "lozenets" {
		t.Errorf("slug = %q, want lozenets", got.Slug)
	}
	if got.Lon != 23.31 || got.Lat != 42.69 {
		t.Errorf("position = %v,%v, want 23.31,42.69", got.Lon, got.Lat)
	}
	if locs[22].Slug != "plovdiv-oblast" {
		t.Errorf("slug for the single-area sensor = %q, want plovdiv-oblast", locs[22].Slug)
	}
}

// A sensor whose areas are all unknown to the snapshot still resolves, without
// a slug: the deep link can fly to the point, and adopting a slug no endpoint
// would serve is worse than adopting none.
func TestSensorLocationsKeepASensorWithNoKnownArea(t *testing.T) {
	locs := sensorLocationsFrom([]store.SensorReading{
		{SensorID: 7, Lon: 25.0, Lat: 43.0, AreaSlugs: []string{"gone"}},
		{SensorID: 8, Lon: 25.1, Lat: 43.1},
	}, map[string]AreaMeta{"sofia": {Slug: "sofia", Kind: "oblast"}})

	for _, id := range []int64{7, 8} {
		got, ok := locs[id]
		if !ok {
			t.Fatalf("sensor %d missing", id)
		}
		if got.Slug != "" {
			t.Errorf("sensor %d slug = %q, want empty", id, got.Slug)
		}
		if got.SensorID != id {
			t.Errorf("id = %d, want %d", got.SensorID, id)
		}
	}
}

func TestSensorLocationsRoundCoordinatesToThreeDecimals(t *testing.T) {
	sensors := []store.SensorReading{{SensorID: 7, Lon: 23.321867, Lat: 42.697712}}
	roundSensorPositions(sensors)
	locs := sensorLocationsFrom(sensors, nil)
	if got := locs[7]; got.Lat != 42.698 || got.Lon != 23.322 {
		t.Errorf("position = %v,%v, want 42.698,23.322", got.Lat, got.Lon)
	}
}

// One address with a particulate box and a climate box is one station to a chart.
func TestSensorLocationsNameTheStation(t *testing.T) {
	locs := sensorLocationsFrom([]store.SensorReading{
		{SensorID: 12, Lon: 23.3, Lat: 42.7, Measures: []string{"P2", "temperature"}, Values: map[string]float64{"temperature": 21}},
		{SensorID: 11, Lon: 23.3, Lat: 42.7, Values: map[string]float64{"P2": 7}},
		{SensorID: 13, Lon: 23.4, Lat: 42.7, Values: map[string]float64{"P2": 900}, Faulty: []string{"P2"}},
		{SensorID: 14, Lon: 23.4, Lat: 42.7, Measures: []string{"P2"}},
		{SensorID: 15, Lon: 23.3, Lat: 42.7, Source: "eea", StationName: "Hipodruma", Values: map[string]float64{"NO2": 30}},
	}, nil)

	want := &LocatedStation{ID: 11,
		Values:  map[string]float64{"P2": 7, "temperature": 21},
		Sources: map[string]int64{"P2": 11, "temperature": 12}}
	if got := locs[12].Station; !reflect.DeepEqual(got, want) {
		t.Errorf("station of 12 = %+v, want %+v", got, want)
	}
	if locs[11].Station != locs[12].Station {
		t.Error("members of one station do not share it")
	}
	// Faulty everywhere it is read: named as measured, no value.
	want = &LocatedStation{ID: 13, Values: map[string]float64{}, Sources: map[string]int64{"P2": 13}}
	if got := locs[14].Station; !reflect.DeepEqual(got, want) {
		t.Errorf("station of 14 = %+v, want %+v", got, want)
	}
	if got := locs[15].Station; got.ID != 15 || got.Name != "Hipodruma" {
		t.Errorf("official station = %+v, want id 15 named Hipodruma", got)
	}
}

// A faulty first member must not hide a healthy second one.
func TestSensorLocationsTakeTheFirstUsableMember(t *testing.T) {
	locs := sensorLocationsFrom([]store.SensorReading{
		{SensorID: 1, Values: map[string]float64{"P2": 900}, Faulty: []string{"P2"}},
		{SensorID: 2, Values: map[string]float64{"P2": 8}},
		{SensorID: 3, Values: map[string]float64{"P2": 9}},
	}, nil)
	st := locs[1].Station
	if st.Values["P2"] != 8 || st.Sources["P2"] != 2 {
		t.Errorf("P2 = %v from %d, want 8 from 2", st.Values["P2"], st.Sources["P2"])
	}
}
