package web

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"kanarche.eu/internal/api"
	"kanarche.eu/internal/store"
)

var needleRe = regexp.MustCompile(`class="aq-needle" d="M([\d.-]+) 0V24"`)

func scalePage(t *testing.T, lang string) PageData {
	t.Helper()
	return PageData{Lang: lang, DefaultMetric: "P2", cat: loadCat(t)}
}

func TestScaleSVGNeedlePosition(t *testing.T) {
	p := scalePage(t, "bg")
	for _, c := range []struct {
		value float64
		x     string
	}{
		{-3, "4.0"},    // below the scale stays on it
		{0, "4.0"},     // clear of the left edge
		{2.5, "50.0"},  // middle of the first segment
		{4.5, "90.0"},  // still the first segment
		{5, "100.0"},   // an edge value sits on the edge
		{6.8, "118.0"}, // linear inside a segment
		{140, "500.0"}, // last printed edge
		{165, "550.0"}, // the open band is as wide as the one before it
		{900, "596.0"}, // above the scale stays on it
	} {
		got := needleRe.FindStringSubmatch(string(p.scaleHTML("P2", c.value, true)))
		if got == nil || got[1] != c.x {
			t.Errorf("needle for %v = %v, want x=%s", c.value, got, c.x)
		}
	}
}

func TestScaleSVGUsesThePublishedBands(t *testing.T) {
	p := scalePage(t, "en")
	for _, metric := range []string{"P2", "P1"} {
		got := string(p.scaleHTML(metric, 1, true))
		for _, s := range api.Scales() {
			if s.Metric != metric || s.Name != "eaqi" {
				continue
			}
			if n := strings.Count(got, `width="96.0"`); n != len(s.Bands) {
				t.Errorf("%s: %d equal segments, want %d", metric, n, len(s.Bands))
			}
			for _, b := range s.Bands {
				if !strings.Contains(got, `fill="`+b.Colour+`"`) || !strings.Contains(got, `>`+p.T("band."+bandLabelKeys[b.Label])+`</li>`) {
					t.Errorf("%s: band %s lacks its colour or name in %s", metric, b.Label, got)
				}
				if b.Upper != nil && !strings.Contains(got, `<li><span>`+edgeText(*b.Upper)+`</span></li>`) {
					t.Errorf("%s: edge %v is not printed", metric, *b.Upper)
				}
			}
		}
	}
	if got := p.scaleHTML("temperature", 20, true); got != "" {
		t.Errorf("a metric without index bands drew %s", got)
	}
}

func TestScaleSVGTextAlternative(t *testing.T) {
	got := string(scalePage(t, "bg").scaleHTML("P2", 6.8, true))
	for _, want := range []string{`role="img" aria-label="ФПЧ2.5 6,8 микрограма на кубичен метър, задоволително"`, `<li class="is-on">задоволително</li>`} {
		if !strings.Contains(got, want) {
			t.Errorf("scale lacks %q: %s", want, got)
		}
	}
	bare := string(scalePage(t, "bg").scaleHTML("P2", 6.8, false))
	if strings.Contains(bare, "aq-needle") || strings.Contains(bare, "is-on") || strings.Contains(bare, "aria-label") {
		t.Errorf("a scale without a needle still states a value: %s", bare)
	}
	if !strings.Contains(bare, `aria-hidden="true" focusable="false"`) {
		t.Errorf("a scale without a needle is not hidden from screen readers: %s", bare)
	}
}

var dayEnd = time.Date(2026, 12, 28, 14, 0, 0, 0, time.UTC)

// dayPoints is one value per five minutes, the last one at dayEnd.
func dayPoints(values ...float64) []store.Point {
	out := make([]store.Point, len(values))
	for i, v := range values {
		out[i] = store.Point{Time: dayEnd.Add(time.Duration(i-len(values)+1) * 5 * time.Minute), Value: v}
	}
	return out
}

func linePath(t *testing.T, svg string) string {
	t.Helper()
	m := regexp.MustCompile(`class="aq-line" d="([^"]*)"`).FindStringSubmatch(svg)
	if m == nil {
		t.Fatalf("no line in %s", svg)
	}
	return m[1]
}

func TestDaySVGLabelsHighestAndLowest(t *testing.T) {
	p := scalePage(t, "bg")
	got := string(p.daySVG("P2", dayPoints(10, 20.4, 5.9, 8), dayEnd, true, `a "b"`))
	for _, want := range []string{
		`role="img" aria-label="a &#34;b&#34;"`,
		`>20,4 <tspan class="aq-when">13:50</tspan>`,
		`>5,9 <tspan class="aq-when">13:55</tspan>`,
		`class="aq-now-pt" cx="330.0"`,
		`text-anchor="end">Сега</text>`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("chart lacks %q: %s", want, got)
		}
	}
	if path := linePath(t, got); strings.Count(path, "M") != 1 || strings.Count(path, "L") != 3 {
		t.Errorf("four steady points are not one line: %s", path)
	}
}

// The strip of band colours is left of the axis start at 38, so no label may start there.
func TestDaySVGFirstPointLabelClearsTheStrip(t *testing.T) {
	pts := dayPoints(6, 9, 12)
	pts[0].Time = dayEnd.Add(-24 * time.Hour)
	if got := string(scalePage(t, "bg").daySVG("P2", pts, dayEnd, true, "x")); !strings.Contains(got, `<text class="aq-val" x="40.0"`) {
		t.Errorf("first label is not at x=40: %s", got)
	}
}

func TestDaySVGBreaksAtAGap(t *testing.T) {
	p := scalePage(t, "bg")
	pts := dayPoints(10, 11, 12, 13, 14, 15, 16)
	pts = append(pts[:2:2], pts[3], pts[5], pts[6]) // buckets 2 and 4 are missing
	path := linePath(t, string(p.daySVG("P2", pts, dayEnd, true, "")))
	if strings.Count(path, "M") != 3 || strings.Count(path, "L") != 2 {
		t.Errorf("the line does not break at the gaps: %s", path)
	}
	if strings.Count(path, "h0") != 1 {
		t.Errorf("the lone point has no visible stroke: %s", path)
	}
}

func TestDaySVGDegenerateSeries(t *testing.T) {
	p := scalePage(t, "bg")
	if got := p.daySVG("P2", nil, dayEnd, true, "x"); got != "" {
		t.Errorf("no points drew %s", got)
	}
	for name, pts := range map[string][]store.Point{
		"one point": dayPoints(7), "all equal": dayPoints(7, 7, 7), "all zero": dayPoints(0, 0, 0), "above the scale": dayPoints(400, 900),
	} {
		got := string(p.daySVG("P2", pts, dayEnd, true, "x"))
		if strings.Contains(got, "NaN") || strings.Contains(got, "Inf") {
			t.Errorf("%s: bad number in %s", name, got)
		}
		want := 1 // equal values need one label
		if name == "above the scale" {
			want = 2
		}
		if n := strings.Count(got, `class="aq-val"`); n != want {
			t.Errorf("%s: %d value labels, want %d", name, n, want)
		}
		for _, m := range regexp.MustCompile(`(?: y| cy)="([\d.-]+)"`).FindAllStringSubmatch(got, -1) {
			if strings.HasPrefix(m[1], "-") {
				t.Errorf("%s: drawn above the chart: %s", name, m[0])
			}
		}
	}
}

func TestDaySVGStaleHasNoNow(t *testing.T) {
	p := scalePage(t, "bg")
	stale := string(p.daySVG("P2", dayPoints(7, 9), dayEnd, false, "x"))
	if strings.Contains(stale, "Сега") || strings.Contains(stale, "aq-now-pt") {
		t.Errorf("a stale chart marks a current value: %s", stale)
	}
	if !strings.Contains(stale, `class="aq-line"`) {
		t.Error("a stale chart lost its line")
	}
	// The axis ends now, so an old last point is not drawn as the current one.
	old := string(p.daySVG("P2", dayPoints(7, 9), dayEnd.Add(2*time.Hour), true, "x"))
	if strings.Contains(old, "aq-now-pt") || !strings.Contains(old, "Сега") {
		t.Errorf("a two hour old point is marked as current: %s", old)
	}
}

func TestDaySVGHourTicksAreLocal(t *testing.T) {
	p := scalePage(t, "bg")
	p.sofiaLoc = time.FixedZone("EET", 2*3600)
	got := string(p.daySVG("P2", dayPoints(7, 9), dayEnd, true, "x")) // 16:00 local
	for _, h := range []string{"18", "0", "6", "12"} {
		if !strings.Contains(got, `text-anchor="middle">`+h+`</text>`) {
			t.Errorf("no tick for hour %s: %s", h, got)
		}
	}
	if !strings.Contains(got, `<tspan class="aq-when">15:55</tspan>`) {
		t.Errorf("the label time is not local: %s", got)
	}
}
