package eea_test

import (
	"maps"
	"testing"
	"time"
)

// newExpiredRereads puts the clock 90 days on: hours of the first 60 days are
// past raw retention, later ones are not.
func newExpiredRereads(t *testing.T) rereads {
	t.Helper()
	r := newRereads(t)
	r.c.SetClockForTesting(func() time.Time { return day2020.AddDate(0, 0, 90) })
	return r
}

const recentHour = 85 * 24

// wantRaw compares reading by file stamp, which is one hour past UTC.
func (r rereads) wantRaw(want map[int]float64) {
	r.t.Helper()
	rows, err := r.s.Pool().Query(r.ctx, `SELECT time, value FROM reading`)
	if err != nil {
		r.t.Fatal(err)
	}
	defer rows.Close()
	got := map[int]float64{}
	for rows.Next() {
		var at time.Time
		var v float64
		if err := rows.Scan(&at, &v); err != nil {
			r.t.Fatal(err)
		}
		got[int(at.Sub(day2020).Hours())+1] = v
	}
	if err := rows.Err(); err != nil {
		r.t.Fatal(err)
	}
	if !maps.Equal(got, want) {
		r.t.Errorf("reading by stamp = %v, want %v", got, want)
	}
}

func valuesByHour(values map[int]int64) func(obs) int64 {
	return func(o obs) int64 { return values[o.hour] }
}

func TestExpiredRowsReachOnlyTheHourlyTable(t *testing.T) {
	r := newExpiredRereads(t)
	file := parquetFileOf(t, valuesByHour(map[int]int64{1: 11, 2: 12, recentHour: 13}),
		obs{pointA, 1, 1}, obs{pointA, 2, 1}, obs{pointA, recentHour, 1})

	r.mustRun(file)
	r.wantRaw(map[int]float64{recentHour: 13})
	r.wantHourly(map[int]float64{1: 11, 2: 12, recentHour: 13})
	if r.st.Written != 3 {
		t.Errorf("first import wrote %d rows, want 3", r.st.Written)
	}

	r.mustRun(file)
	if r.st.Written != 0 {
		t.Errorf("identical import wrote %d rows, want 0", r.st.Written)
	}
}

func TestCorrectedExpiredRowsUpdateTheHourlyTable(t *testing.T) {
	r := newExpiredRereads(t)
	r.mustRun(parquetFileOf(t, valuesByHour(map[int]int64{1: 11, 2: 12, 3: 13}),
		obs{pointA, 1, 1}, obs{pointA, 2, 1}, obs{pointA, 3, 1}))

	// Hour 1 is corrected, hour 2 turns invalid, hour 3 is no longer in the file.
	r.mustRun(parquetFileOf(t, valuesByHour(map[int]int64{1: 50, 2: 12}),
		obs{pointA, 1, 1}, obs{pointA, 2, -1}))
	r.wantHourly(map[int]float64{1: 50, 3: 13})
	r.wantRaw(map[int]float64{})
}

// Policies drop whole day chunks after 30 or 32 days, so nothing within two
// days of the shorter limit may be written.
func TestRawRowsStayClearOfRetention(t *testing.T) {
	r := newExpiredRereads(t)
	first := (90 - 28) * 24 // the oldest UTC hour still stored raw
	r.mustRun(parquetFile(t, obs{pointA, first, 1}, obs{pointA, first + 1, 1}))
	r.wantRaw(map[int]float64{first + 1: 10})
	r.wantHourly(map[int]float64{first: 10, first + 1: 10})
}
