package web_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"kanarche.eu/internal/httpx"
)

// extractSensorCardHost pulls the .place-host div out of a rendered page's
// body: the sensor card's whole host block, data-t-* vocabulary included.
func extractSensorCardHost(t *testing.T, body string) string {
	t.Helper()
	start := strings.Index(body, `<div class="place-host`)
	if start < 0 {
		t.Fatal("the page has no place-host div")
	}
	end := strings.Index(body[start:], "></div>")
	if end < 0 {
		t.Fatal("the place-host div is never closed")
	}
	return body[start : start+end+len("></div>")]
}

// sensorCardHostGolden pins the sensor card's host block, byte for byte, on
// each of the three pages that mount it (home, area, embed). It was captured
// from the three copy-pasted blocks before they were folded into the
// "sensorCardHost" partial in base.gohtml (see internal/web/render.go's
// PanelHostClass) — a refactor that changes what any one of these pages
// renders is the refactor gone wrong, not this test gone stale.
//
// Mutation check: dropping one data-t-* attribute from the partial fails all
// three cases below with the same one assertion, proving the golden actually
// pins the block rather than merely running past it.
// The home map's host carries place-host--docked: from 1024px app.css hides it while the map's panel is mounted.
func TestSensorCardHostIsByteIdenticalAcrossPages(t *testing.T) {
	rr := renderer(t, rankingSnapshot())
	cfg := testConfig(t)
	framed := httpx.SecurityHeaders(rr.Routes(), cfg.Listen.CSP, cfg.Listen.PermissionsPolicy)

	cases := []struct {
		name   string
		path   string
		mux    http.Handler
		golden string
	}{
		{"index", "/en/", rr.Routes(), indexHostGolden},
		{"area", "/en/area/high", rr.Routes(), areaHostGolden},
		{"embed", "/en/embed", framed, embedHostGolden},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			c.mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, c.path, nil))
			got := extractSensorCardHost(t, rec.Body.String())
			if got != c.golden {
				t.Errorf("%s sensor card host changed:\ngot:  %s\nwant: %s", c.name, got, c.golden)
			}
		})
	}
}

const starredGolden = `data-starred="{&#34;home&#34;:&#34;/en/&#34;,&#34;t&#34;:{&#34;added&#34;:&#34;Added to favourites: {name}.&#34;,&#34;empty&#34;:&#34;You have no favourite sensors.&#34;,&#34;first&#34;:&#34;The map opens here&#34;,&#34;full&#34;:&#34;You can have up to 10 favourite sensors. Remove one to add a new one.&#34;,&#34;moved&#34;:&#34;{name}: place {n} of {total}.&#34;,&#34;name&#34;:&#34;Name&#34;,&#34;name_hint&#34;:&#34;Up to 30 characters. You can leave the field empty.&#34;,&#34;note&#34;:&#34;The map opens on the first sensor in the list. The list is kept only in this browser.&#34;,&#34;remove&#34;:&#34;Remove \&#34;{name}\&#34; from favourites&#34;,&#34;removed&#34;:&#34;Removed from favourites: {name}.&#34;,&#34;rename&#34;:&#34;Rename \&#34;{name}\&#34;&#34;,&#34;save&#34;:&#34;Save&#34;,&#34;title&#34;:&#34;Favourites&#34;,&#34;unsaved&#34;:&#34;The browser did not allow the list to be saved. You will see it while the page is open.&#34;,&#34;up&#34;:&#34;Move \&#34;{name}\&#34; up&#34;}}"`

const indexHostGolden = `<div class="place-host place-host--docked" data-island="panel"
     data-metrics="C6H6,CO,NO2,NOX,O3,P1,P2,SO2,humidity,noise_LA_max,noise_LAeq,pressure,temperature"
     data-metric-labels="Benzene,Carbon monoxide,Nitrogen dioxide,Nitrogen oxides,Ozone,PM10,PM2.5,Sulphur dioxide,Humidity,Noise (max),Noise (LAeq),Pressure,Temperature"
     data-metric="P2"
     data-period="24h"
     data-line-colour="#2563eb"
     data-compare-colour="#8a3ffc"
     data-t-title="Sensor"
     data-t-close="Close"
     data-t-fav-save="Add to favourites"
     data-t-fav-remove="Remove from favourites"
     data-t-no-value="no reading"
     data-t-aqi="AQI (EU)"
     data-t-who-badge="{ratio}× WHO over 24 h"
     data-t-flag-clamped="The sensor is saturated. Readings are capped at its maximum."
     data-t-flag-out-of-range="This reading is out of the expected range."
     data-t-flag-stuck="This reading has not changed in a while."
     data-t-flag-spatial-outlier="This reading disagrees with nearby sensors."
     data-t-flag-source-invalid="The newest reading was rejected by its source. This is the last accepted one."
     data-t-chart-time="Time"
     data-t-chart-empty="Not enough data for the selected period"
     data-t-chart-text-summary="{metric}, {period}: latest {latest}, lowest {min}, highest {max}."
     data-t-chart-text-none="{metric}, {period}: no readings."
     data-t-chart-text-caption-by-hour="Hourly averages for {metric}, {period}"
     data-t-chart-text-caption-by-day="Daily averages for {metric}, {period}"
     data-t-chart-csv="Download CSV"
     data-t-chart-unavailable="Map data is unavailable right now"
     data-periods="1h,24h,7d,30d,1y"
     data-period-labels="1 hour,24 hours,7 days,30 days,1 year"
     data-period-short-labels="1h,24h,7d,30d,1y"
     data-t-more="More actions"
     data-t-share="Share"
     data-t-embed="Embed"
     data-t-share-done="Link copied"
     data-t-embed-done="Embed code copied"
     data-t-copy-failed="Could not copy"
     data-t-chart-metric-legend="Metric"
     data-t-chart-period-legend="Period"
     data-series-colours="#0f9d58,#d97706,#dc2626,#0891b2,#a16207"
     data-compare-colours="#2563eb,#d97706,#0891b2,#a21caf"
     data-t-chart-reset="Reset chart"
     data-t-period-custom="Custom range"
     data-t-period-from="From"
     data-t-period-to="To"
     data-t-period-now="Now"
     data-t-chart-range-invalid="Choose a start and an end, with the start earlier."
     data-t-nearby-legend="Nearby sensors"
     data-t-nearby-off="off"
     data-t-nearby-single-only="Available while one metric is shown"
     data-t-nearby-low="Nearby lowest"
     data-t-nearby-median="Nearby median"
     data-t-nearby-high="Nearby highest"
     data-t-compare="Compare"
     data-t-compare-add="Add a sensor"
     data-t-compare-nearest="Nearest sensors"
     data-t-compare-end="End comparison"
     data-t-compare-hint="Choose up to 3 sensors from the map or from the list."
     data-t-compare-remove="Remove sensor {id}"
     data-t-compare-full="You can compare up to 4 sensors."
     data-t-compare-no-data="No data for this period"
     data-t-compare-km="{n} km"
     data-t-details="About this station"
     data-t-detail-devices="Devices"
     data-t-detail-hardware="Hardware"
     data-t-detail-since="In our data since"
     data-t-detail-updated="Last reading"
     data-t-detail-coords="Coordinates (rounded)"
     data-t-network="Network"
     data-t-station-code="EoI code"
     data-t-station-type="Station type"
     data-t-station-area="Area type"
     data-t-band-good="good"
     data-t-band-fair="fair"
     data-t-band-moderate="moderate"
     data-t-band-poor="poor"
     data-t-band-very-poor="very poor"
     data-t-band-extremely-poor="extremely poor" ` + starredGolden + `></div>`

const areaHostGolden = `<div class="place-host" data-island="panel"
     data-metrics="C6H6,CO,NO2,NOX,O3,P1,P2,SO2,humidity,noise_LA_max,noise_LAeq,pressure,temperature"
     data-metric-labels="Benzene,Carbon monoxide,Nitrogen dioxide,Nitrogen oxides,Ozone,PM10,PM2.5,Sulphur dioxide,Humidity,Noise (max),Noise (LAeq),Pressure,Temperature"
     data-metric="P2"
     data-period="24h"
     data-line-colour="#2563eb"
     data-compare-colour="#8a3ffc"
     data-t-title="Sensor"
     data-t-close="Close"
     data-t-fav-save="Add to favourites"
     data-t-fav-remove="Remove from favourites"
     data-t-no-value="no reading"
     data-t-aqi="AQI (EU)"
     data-t-who-badge="{ratio}× WHO over 24 h"
     data-t-flag-clamped="The sensor is saturated. Readings are capped at its maximum."
     data-t-flag-out-of-range="This reading is out of the expected range."
     data-t-flag-stuck="This reading has not changed in a while."
     data-t-flag-spatial-outlier="This reading disagrees with nearby sensors."
     data-t-flag-source-invalid="The newest reading was rejected by its source. This is the last accepted one."
     data-t-chart-time="Time"
     data-t-chart-empty="Not enough data for the selected period"
     data-t-chart-text-summary="{metric}, {period}: latest {latest}, lowest {min}, highest {max}."
     data-t-chart-text-none="{metric}, {period}: no readings."
     data-t-chart-text-caption-by-hour="Hourly averages for {metric}, {period}"
     data-t-chart-text-caption-by-day="Daily averages for {metric}, {period}"
     data-t-chart-csv="Download CSV"
     data-t-chart-unavailable="Map data is unavailable right now"
     data-periods="1h,24h,7d,30d,1y"
     data-period-labels="1 hour,24 hours,7 days,30 days,1 year"
     data-period-short-labels="1h,24h,7d,30d,1y"
     data-t-more="More actions"
     data-t-share="Share"
     data-t-embed="Embed"
     data-t-share-done="Link copied"
     data-t-embed-done="Embed code copied"
     data-t-copy-failed="Could not copy"
     data-t-chart-metric-legend="Metric"
     data-t-chart-period-legend="Period"
     data-series-colours="#0f9d58,#d97706,#dc2626,#0891b2,#a16207"
     data-compare-colours="#2563eb,#d97706,#0891b2,#a21caf"
     data-t-chart-reset="Reset chart"
     data-t-period-custom="Custom range"
     data-t-period-from="From"
     data-t-period-to="To"
     data-t-period-now="Now"
     data-t-chart-range-invalid="Choose a start and an end, with the start earlier."
     data-t-nearby-legend="Nearby sensors"
     data-t-nearby-off="off"
     data-t-nearby-single-only="Available while one metric is shown"
     data-t-nearby-low="Nearby lowest"
     data-t-nearby-median="Nearby median"
     data-t-nearby-high="Nearby highest"
     data-t-compare="Compare"
     data-t-compare-add="Add a sensor"
     data-t-compare-nearest="Nearest sensors"
     data-t-compare-end="End comparison"
     data-t-compare-hint="Choose up to 3 sensors from the map or from the list."
     data-t-compare-remove="Remove sensor {id}"
     data-t-compare-full="You can compare up to 4 sensors."
     data-t-compare-no-data="No data for this period"
     data-t-compare-km="{n} km"
     data-t-details="About this station"
     data-t-detail-devices="Devices"
     data-t-detail-hardware="Hardware"
     data-t-detail-since="In our data since"
     data-t-detail-updated="Last reading"
     data-t-detail-coords="Coordinates (rounded)"
     data-t-network="Network"
     data-t-station-code="EoI code"
     data-t-station-type="Station type"
     data-t-station-area="Area type"
     data-t-band-good="good"
     data-t-band-fair="fair"
     data-t-band-moderate="moderate"
     data-t-band-poor="poor"
     data-t-band-very-poor="very poor"
     data-t-band-extremely-poor="extremely poor" ` + starredGolden + `></div>`

const embedHostGolden = `<div class="place-host embed__panel" data-island="panel"
     data-metrics="C6H6,CO,NO2,NOX,O3,P1,P2,SO2,humidity,noise_LA_max,noise_LAeq,pressure,temperature"
     data-metric-labels="Benzene,Carbon monoxide,Nitrogen dioxide,Nitrogen oxides,Ozone,PM10,PM2.5,Sulphur dioxide,Humidity,Noise (max),Noise (LAeq),Pressure,Temperature"
     data-metric="P2"
     data-period="24h"
     data-line-colour="#2563eb"
     data-compare-colour="#8a3ffc"
     data-t-title="Sensor"
     data-t-close="Close"
     data-t-fav-save="Add to favourites"
     data-t-fav-remove="Remove from favourites"
     data-t-no-value="no reading"
     data-t-aqi="AQI (EU)"
     data-t-who-badge="{ratio}× WHO over 24 h"
     data-t-flag-clamped="The sensor is saturated. Readings are capped at its maximum."
     data-t-flag-out-of-range="This reading is out of the expected range."
     data-t-flag-stuck="This reading has not changed in a while."
     data-t-flag-spatial-outlier="This reading disagrees with nearby sensors."
     data-t-flag-source-invalid="The newest reading was rejected by its source. This is the last accepted one."
     data-t-chart-time="Time"
     data-t-chart-empty="Not enough data for the selected period"
     data-t-chart-text-summary="{metric}, {period}: latest {latest}, lowest {min}, highest {max}."
     data-t-chart-text-none="{metric}, {period}: no readings."
     data-t-chart-text-caption-by-hour="Hourly averages for {metric}, {period}"
     data-t-chart-text-caption-by-day="Daily averages for {metric}, {period}"
     data-t-chart-csv="Download CSV"
     data-t-chart-unavailable="Map data is unavailable right now"
     data-periods="1h,24h,7d,30d,1y"
     data-period-labels="1 hour,24 hours,7 days,30 days,1 year"
     data-period-short-labels="1h,24h,7d,30d,1y"
     data-t-more="More actions"
     data-t-share="Share"
     data-t-embed="Embed"
     data-t-share-done="Link copied"
     data-t-embed-done="Embed code copied"
     data-t-copy-failed="Could not copy"
     data-t-chart-metric-legend="Metric"
     data-t-chart-period-legend="Period"
     data-series-colours="#0f9d58,#d97706,#dc2626,#0891b2,#a16207"
     data-compare-colours="#2563eb,#d97706,#0891b2,#a21caf"
     data-t-chart-reset="Reset chart"
     data-t-period-custom="Custom range"
     data-t-period-from="From"
     data-t-period-to="To"
     data-t-period-now="Now"
     data-t-chart-range-invalid="Choose a start and an end, with the start earlier."
     data-t-nearby-legend="Nearby sensors"
     data-t-nearby-off="off"
     data-t-nearby-single-only="Available while one metric is shown"
     data-t-nearby-low="Nearby lowest"
     data-t-nearby-median="Nearby median"
     data-t-nearby-high="Nearby highest"
     data-t-compare="Compare"
     data-t-compare-add="Add a sensor"
     data-t-compare-nearest="Nearest sensors"
     data-t-compare-end="End comparison"
     data-t-compare-hint="Choose up to 3 sensors from the map or from the list."
     data-t-compare-remove="Remove sensor {id}"
     data-t-compare-full="You can compare up to 4 sensors."
     data-t-compare-no-data="No data for this period"
     data-t-compare-km="{n} km"
     data-t-details="About this station"
     data-t-detail-devices="Devices"
     data-t-detail-hardware="Hardware"
     data-t-detail-since="In our data since"
     data-t-detail-updated="Last reading"
     data-t-detail-coords="Coordinates (rounded)"
     data-t-network="Network"
     data-t-station-code="EoI code"
     data-t-station-type="Station type"
     data-t-station-area="Area type"
     data-t-band-good="good"
     data-t-band-fair="fair"
     data-t-band-moderate="moderate"
     data-t-band-poor="poor"
     data-t-band-very-poor="very poor"
     data-t-band-extremely-poor="extremely poor"></div>`
