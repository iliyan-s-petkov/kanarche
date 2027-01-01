package snapshot

import (
	"testing"

	"kanarche.eu/internal/store"
)

// Only healthy citizen sensors with a PM10 value count, the nearest three, and none beyond the limit.
func TestNearCitizenSensors(t *testing.T) {
	at := OfficialStation{Code: "BG0050A", Lat: 42.70, Lon: 23.30}
	sensor := func(id int64, lat float64, change func(*store.SensorReading)) store.SensorReading {
		sr := store.SensorReading{SensorID: id, Lat: lat, Lon: 23.30, Source: "sensor.community", Quality: "ok",
			Values: map[string]float64{"P1": float64(id)}}
		if change != nil {
			change(&sr)
		}
		return sr
	}
	got := nearCitizenSensors(at, []store.SensorReading{
		sensor(4, 42.735, nil),
		sensor(3, 42.73, nil),
		sensor(1, 42.71, nil),
		sensor(2, 42.72, nil),
		sensor(10, 42.701, func(sr *store.SensorReading) { sr.Source = "eea" }),
		sensor(11, 42.701, func(sr *store.SensorReading) { sr.Quality = "spatial_outlier" }),
		sensor(12, 42.701, func(sr *store.SensorReading) { sr.Faulty = []string{"P1"} }),
		sensor(13, 42.701, func(sr *store.SensorReading) { sr.Values = map[string]float64{"P2": 3} }),
	})
	if len(got) != 3 || got[0].SensorID != 1 || got[1].SensorID != 2 || got[2].SensorID != 3 {
		t.Fatalf("near = %+v, want sensors 1, 2, 3", got)
	}
	if got[0].P1 != 1 || got[0].Km < 1.1 || got[0].Km > 1.13 {
		t.Errorf("nearest = %+v, want PM10 1 at about 1.11 km", got[0])
	}
	if far := nearCitizenSensors(at, []store.SensorReading{sensor(1, 42.76, nil)}); len(far) != 0 {
		t.Errorf("6.7 km away = %+v, want none", far)
	}
}
