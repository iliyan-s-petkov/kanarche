package store

import (
	"fmt"
	"strings"
	"testing"
)

// The series queries, for the external tests that compare or explain them.
var (
	UsableQualityForTesting               = usableQuality
	AllAreaRawSeriesSQLForTesting         = allAreaRawSeriesSQL
	AllAreaRawSeriesCountSQLForTesting    = allAreaRawSeriesCountSQL
	AllAreaHourlySeriesSQLForTesting      = allAreaHourlySeriesSQL
	AllAreaHourlySeriesCountSQLForTesting = allAreaHourlySeriesCountSQL
	AreaRawSeriesSQLForTesting            = areaRawSeriesSQL
	AreaRawBandSQLForTesting              = areaRawBandSQL
	AreaHourlySeriesSQLForTesting         = areaHourlySeriesSQL
	AreaHourlyBandSQLForTesting           = areaHourlyBandSQL
)

// windowCitizenFirst is citizenFirst as it was before the side was decided once
// per sensor. It is the reference the rewrite must match row for row.
func windowCitizenFirst(q, part string, thresholdParam, metricParam, cutoffParam int) string {
	open := fmt.Sprintf(`(SELECT * FROM (SELECT x.*,
	       max(x.crank) OVER (PARTITION BY %[2]s) AS cit_stations,
	       bool_or(x.sensor_id >= %[1]d AND EXISTS (
	           SELECT 1 FROM reading r
	            WHERE r.sensor_id = x.sensor_id AND r.metric = $%[3]d
	              AND r.time >= $%[4]d::timestamptz
	              AND r.quality = ANY(%[5]s::quality_flag[])
	              AND `+notFaulty+`)) OVER (PARTITION BY %[2]s) AS has_official
	  FROM (SELECT ps.*,
	               CASE WHEN ps.sensor_id < %[1]d THEN dense_rank() OVER (
	                   PARTITION BY %[2]s, (ps.sensor_id < %[1]d)
	                   ORDER BY ST_X(sn.location::geometry), ST_Y(sn.location::geometry)) END AS crank
	          FROM (SELECT`, OfficialSensorIDFloor, part, metricParam, cutoffParam, qualityLiteral())
	closing := fmt.Sprintf(`) ps JOIN sensor sn ON sn.sensor_id = ps.sensor_id) x) hf
	 WHERE (hf.sensor_id < %[1]d AND hf.cit_stations >= $%[2]d::int)
	    OR (hf.sensor_id >= %[1]d AND COALESCE(hf.cit_stations, 0) < $%[2]d::int
	        AND (hf.has_official OR hf.cit_stations IS NULL))) per_sensor`, OfficialSensorIDFloor, thresholdParam)
	q = strings.Replace(q, citizenMark+"(SELECT", open, 1)
	return strings.Replace(q, ") per_sensor", closing, 1)
}

// AsWindowQueryForTesting swaps the splice in a finished query for the reference one.
func AsWindowQueryForTesting(t *testing.T, q, part string, thresholdParam, metricParam, cutoffParam int) string {
	t.Helper()
	const inner = "SELECT @inner@"
	pre, post, _ := strings.Cut(citizenFirst(citizenMark+"("+inner+") per_sensor", part, thresholdParam, metricParam, cutoffParam), inner)
	head, rest, okPre := strings.Cut(q, pre)
	body, tail, okPost := strings.Cut(rest, post)
	if !okPre || !okPost {
		t.Fatal("the query does not contain the citizenFirst splice")
	}
	return head + windowCitizenFirst(citizenMark+"("+body+") per_sensor", part, thresholdParam, metricParam, cutoffParam) + tail
}
