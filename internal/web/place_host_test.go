package web_test

import (
	"strings"
	"testing"
	"time"
)

// The sensor card is the kit's .place-host slot: a card under the map, in the
// flow. It used to be styled as an overlay positioned "within #area-map", but
// its container is a SIBLING of the map shell, so with no positioned ancestor
// the card resolved against the initial containing block and opened in the
// viewport's top-right corner, over the header. The class is what earns it the
// slot's spacing, so it is worth pinning.
func TestSensorPanelCarriesThePlaceHostClass(t *testing.T) {
	rr := renderer(t, rankingSnapshot())
	body := fetch(t, rr, "/en/area/high").Body.String()

	if !strings.Contains(body, `<div class="place-host" data-island="panel"`) {
		t.Error("the sensor panel's container is not the kit's place-host slot")
	}
}

// Order is the fix, not decoration: a card that describes the marker the reader
// just clicked has to come after the map, and after the freshness line, which
// is now an overlay inside the map shell and says how old the map itself is.
func TestSensorPanelComesAfterTheMapAndItsFreshnessOverlay(t *testing.T) {
	rr := renderer(t, rankingSnapshot())
	body := fetch(t, rr, "/en/area/high").Body.String()

	mapAt := strings.Index(body, `id="area-map"`)
	panelAt := strings.Index(body, `class="place-host"`)
	freshAt := strings.Index(body, `data-island="freshness"`)

	if mapAt < 0 || panelAt < 0 || freshAt < 0 {
		t.Fatalf("the area page is missing one of its parts: map=%d panel=%d freshness=%d", mapAt, panelAt, freshAt)
	}
	if !(mapAt < freshAt && freshAt < panelAt) {
		t.Errorf("the freshness overlay is not on the map above the panel: map=%d freshness=%d panel=%d", mapAt, freshAt, panelAt)
	}
}

// Desktop reads top-down: the readings, then where (map), then which sensor (the
// card), then how much over time (the chart), then the sensors. The card sits
// right above the chart: with a sensor open the chart renders nothing and the
// card is the view, so the two stay adjacent.
func TestPanelsComeBeforeTheMapAndTheChartAfterIt(t *testing.T) {
	rr := renderer(t, rankingSnapshot())
	body := fetch(t, rr, "/en/area/high").Body.String()

	summaryAt := strings.Index(body, `class="area-summary `)
	mapAt := strings.Index(body, `id="area-map"`)
	panelAt := strings.Index(body, `class="place-host"`)
	chartAt := strings.Index(body, `id="chart"`)

	if mapAt < 0 || panelAt < 0 || chartAt < 0 || summaryAt < 0 {
		t.Fatalf("the area page is missing one of its parts: summary=%d map=%d panel=%d chart=%d", summaryAt, mapAt, panelAt, chartAt)
	}
	if !(summaryAt < mapAt && mapAt < panelAt && panelAt < chartAt) {
		t.Errorf("the area page order is wrong: summary=%d map=%d panel=%d chart=%d", summaryAt, mapAt, panelAt, chartAt)
	}
}

// Every section on the page is a labelled section with an H2, and the sensors
// section holds the two lists as H3 summaries.
func TestAreaSectionsAreLabelledWithHeadings(t *testing.T) {
	rr := renderer(t, cardsSnapshot())
	body := fetch(t, rr, "/en/area/pleven").Body.String()

	for _, want := range []string{
		`<section class="aq-panel aq-pm" aria-labelledby="aq-pm-h">`,
		`<h2 id="aq-pm-h"`,
		`<section class="area-chart" aria-labelledby="chart-heading">`,
		`<section class="area-sensors-sec" aria-labelledby="sensors-h">`,
		`<h2 id="sensors-h">Sensors</h2>`,
		`<h2 id="area-map-h"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the area page lacks %q", want)
		}
	}
	sec := body[strings.Index(body, `id="sensors-h"`):]
	if !strings.Contains(sec, `data-nearby`) || !strings.Contains(sec, `data-area-sensors`) {
		t.Error("the sensors section does not hold both lists")
	}
}

// PR #21: an official station can show a real value while its flag is
// source_invalid. The panel needs the label to render it, not blank text.
func TestSensorPanelCarriesTheSourceInvalidFlagLabel(t *testing.T) {
	rr := renderer(t, rankingSnapshot())
	body := fetch(t, rr, "/en/area/high").Body.String()

	if !strings.Contains(body, `data-t-flag-source-invalid="The newest reading was rejected by its source. This is the last accepted one."`) {
		t.Error("the area page is missing the source_invalid flag label")
	}
}

// The no-coverage notice does NOT travel with the chart. It says why the page
// has no numbers, so it belongs beside the summary it explains — printed at
// the foot it would arrive after the reader has already given up.
func TestNoCoverageNoticeStaysAboveTheMap(t *testing.T) {
	rr := renderer(t, fixture(t))
	body := fetch(t, rr, "/en/area/vidin").Body.String()

	noticeAt := strings.Index(body, `class="notice"`)
	mapAt := strings.Index(body, `id="area-map"`)
	if noticeAt < 0 {
		t.Fatal("the uncovered area lost its no-coverage notice")
	}
	if mapAt >= 0 && noticeAt > mapAt {
		t.Errorf("the no-coverage notice sank below the map: notice=%d map=%d", noticeAt, mapAt)
	}
}

// The lower half reads chart, limits, days over the guideline, sensors, facts, year,
// questions, and the links to other areas come last.
func TestAreaSectionOrder(t *testing.T) {
	snap := whoDaysFixture(t, whoDays(100, 12))
	snap.GeneratedAt = time.Now()
	for slug, meta := range snap.KnownSlugs {
		meta.Day24Mean = map[string]float64{"P2": 18.26, "P1": 31.04}
		meta.Values = map[string]float64{"P2": 18, "P1": 31}
		snap.KnownSlugs[slug] = meta
	}
	body := fetch(t, renderer(t, snap), "/area/plovdiv").Body.String()
	last := -1
	for _, part := range []string{`id="area-health-h"`, `class="aq-side"`, `id="area-map-h"`, `id="area-map"`, `class="area-chart"`, `class="aq-norms"`, `class="aq-share"`, `class="area-sensors-sec"`,
		`class="area-facts"`, `class="area-season"`, `class="faq"`, `class="faq__more"`, `class="area-links"`} {
		at := strings.Index(body, part)
		if at < last || at < 0 {
			t.Errorf("%s is missing or out of order: %d after %d", part, at, last)
		}
		last = at
	}
}
