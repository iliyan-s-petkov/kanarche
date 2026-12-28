package store

import (
	"context"
	"time"
)

// AirHour is one cell's modelled PM10 and dust at one hour, in µg/m3. Dust is
// nil when the model gave none.
type AirHour struct {
	LonC, LatC int
	ValidAt    time.Time
	PM10       float64
	Dust       *float64
}

// AirForecastRun describes the model run WriteAirForecast stores.
type AirForecastRun struct {
	FetchedAt time.Time
	// Zone names the IANA zone days are cut in.
	Zone string
	// ReachM and Country are as in PollenDailyQuery.
	ReachM  float64
	Country string
}

// AirForecast is one area's forecast daily means, as fetched at FetchedAt.
type AirForecast struct {
	Slug string
	// Day is the local date, YYYY-MM-DD.
	Day       string
	FetchedAt time.Time
	PM10      float64
	Dust      *float64
	// Hours is how many hourly values the means cover.
	Hours int
}

// WriteAirForecast stores each area's daily means for the local day of the run
// and the two after it. An area takes the mean of its cells; a cell with fewer
// hours than the area's best is left out, so Hours holds for every cell used.
// Dust is stored only when it covers the same hours as PM10.
func (s *Store) WriteAirForecast(ctx context.Context, hours []AirHour, run AirForecastRun) (int64, error) {
	lon := make([]int32, len(hours))
	lat := make([]int32, len(hours))
	validAt := make([]time.Time, len(hours))
	pm10 := make([]float64, len(hours))
	dust := make([]*float64, len(hours))
	for i, h := range hours {
		lon[i], lat[i], validAt[i], pm10[i], dust[i] = int32(h.LonC), int32(h.LatC), h.ValidAt, h.PM10, h.Dust
	}
	tag, err := s.pool.Exec(ctx,
		`WITH hourly AS (
		   SELECT * FROM unnest($3::int[], $4::int[], $5::timestamptz[], $6::float8[], $7::float8[])
		       AS u(lon_c, lat_c, valid_at, pm10, dust)
		 ), cells AS (
		   SELECT DISTINCT lon_c, lat_c,
		          ST_SetSRID(ST_MakePoint(lon_c / 100.0, lat_c / 100.0), 4326)::geography AS g
		     FROM hourly
		 ), `+areaCellsCTE+`, daily AS (
		   SELECT lon_c, lat_c, (valid_at AT TIME ZONE $8::text)::date AS day,
		          avg(pm10) AS pm10, CASE WHEN count(dust) = count(*) THEN avg(dust) END AS dust,
		          count(*) AS hours
		     FROM hourly
		    GROUP BY 1, 2, 3
		 ), ranked AS (
		   SELECT m.slug, d.day, d.pm10, d.dust, d.hours,
		          max(d.hours) OVER (PARTITION BY m.slug, d.day) AS best
		     FROM mapping m
		     JOIN daily d ON d.lon_c = m.lon_c AND d.lat_c = m.lat_c
		    WHERE d.day - ($9::timestamptz AT TIME ZONE $8::text)::date BETWEEN 0 AND 2
		 )
		 INSERT INTO air_forecast (area_slug, target_date, fetched_at, pm10_mean, dust_mean, hours)
		 SELECT slug, day, $9::timestamptz, avg(pm10),
		        CASE WHEN count(dust) = count(*) THEN avg(dust) END, best
		   FROM ranked
		  WHERE hours = best
		  GROUP BY slug, day, best
		 ON CONFLICT (area_slug, target_date, fetched_at) DO UPDATE
		   SET pm10_mean = EXCLUDED.pm10_mean, dust_mean = EXCLUDED.dust_mean, hours = EXCLUDED.hours`,
		run.ReachM, run.Country, lon, lat, validAt, pm10, dust, run.Zone, run.FetchedAt)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// LatestAirForecast returns the newest stored run, by area and day. The caller
// decides from FetchedAt and Hours whether it is good enough to use.
func (s *Store) LatestAirForecast(ctx context.Context) ([]AirForecast, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT area_slug, to_char(target_date, 'YYYY-MM-DD'), fetched_at, pm10_mean, dust_mean, hours
		   FROM air_forecast
		  WHERE fetched_at = (SELECT max(fetched_at) FROM air_forecast)
		  ORDER BY area_slug, target_date`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AirForecast
	for rows.Next() {
		var f AirForecast
		if err := rows.Scan(&f.Slug, &f.Day, &f.FetchedAt, &f.PM10, &f.Dust, &f.Hours); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}
