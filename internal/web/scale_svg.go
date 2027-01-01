package web

import (
	"fmt"
	"html/template"
	"math"
	"strconv"
	"strings"
	"time"

	"kanarche.eu/internal/api"
	"kanarche.eu/internal/store"
)

// eaqiBands are the European index bands of one metric, best first, or nil.
func eaqiBands(metric string) []api.Band {
	for _, s := range api.Scales() {
		if s.Name == "eaqi" && s.Metric == metric {
			return s.Bands
		}
	}
	return nil
}

// eaqiColour is the colour of the band with this catalogue suffix, or "".
func eaqiColour(key string) string {
	for _, b := range eaqiBands("P2") {
		if bandLabelKeys[b.Label] == key {
			return b.Colour
		}
	}
	return ""
}

func edgeText(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

func clamp(v, lo, hi float64) float64 { return math.Max(lo, math.Min(hi, v)) }

// scalePos is where value falls on a scale of equal segments that runs from 0 to 1.
// A value off the scale is outside that range.
// The open top band is taken to be as wide as the band below it.
func scalePos(bands []api.Band, value float64) float64 {
	lo, width := 0.0, 0.0
	for i, b := range bands {
		if b.Upper != nil {
			width = *b.Upper - lo
		}
		if b.Upper == nil || value <= *b.Upper {
			return (float64(i) + (value-lo)/width) / float64(len(bands))
		}
		lo = *b.Upper
	}
	return 1
}

// scaleMark is one needle on a scale. class is added to the needle's own class.
type scaleMark struct {
	value float64
	class string
}

// scaleSVG is the coloured bar of a scale with its needles, the last one on top.
func scaleSVG(bands []api.Band, attrs string, marks ...scaleMark) string {
	const w = 600.0
	seg := w / float64(len(bands))
	var b strings.Builder
	b.WriteString(`<svg class="aq-scale__bar" viewBox="0 0 600 24" preserveAspectRatio="none" ` + attrs + `>`)
	for i, band := range bands {
		fmt.Fprintf(&b, `<rect class="aq-seg" x="%.1f" y="7" width="%.1f" height="10" fill="%s"/>`, float64(i)*seg+2, seg-4, band.Colour)
	}
	for _, m := range marks {
		// Kept 4 units inside, so the needle is whole at both ends.
		x := clamp(scalePos(bands, m.value)*w, 4, w-4)
		fmt.Fprintf(&b, `<path class="aq-needle-halo" d="M%.1f 0V24"/><path class="aq-needle%s" d="M%.1f 0V24"/>`, x, m.class, x)
	}
	return b.String() + `</svg>`
}

// scaleEdges are the numbers between the segments of a scale.
func scaleEdges(bands []api.Band) string {
	var b strings.Builder
	for _, band := range bands {
		edge := ""
		if band.Upper != nil {
			edge = edgeText(*band.Upper)
		}
		b.WriteString(`<li><span>` + edge + `</span></li>`)
	}
	return `<ol class="aq-scale__edges" aria-hidden="true">` + b.String() + `</ol>`
}

// svgHidden is for a drawing whose facts are printed as text beside it.
const svgHidden = `aria-hidden="true" focusable="false"`

// scaleHTML is the index scale with its edge numbers and band names. Without a
// needle it states no value, so it is hidden from screen readers.
func (p PageData) scaleHTML(metric string, value float64, needle bool) template.HTML {
	bands := eaqiBands(metric)
	if len(bands) == 0 {
		return ""
	}
	class := bandClass(metric, value)
	var names strings.Builder
	for i, band := range bands {
		on := ""
		if needle && i == class {
			on = ` class="is-on"`
		}
		names.WriteString(`<li` + on + `>` + htmlEscape(p.T("band."+bandLabelKeys[band.Label])) + `</li>`)
	}
	return template.HTML(`<div class="aq-scale">` + p.scaleBar(metric, value, needle) + scaleEdges(bands) +
		`<ol class="aq-scale__names" aria-hidden="true">` + names.String() + `</ol></div>`)
}

// scaleBar is the coloured bar of scaleHTML on its own.
func (p PageData) scaleBar(metric string, value float64, needle bool) string {
	bands := eaqiBands(metric)
	if !needle {
		return scaleSVG(bands, svgHidden)
	}
	alt := p.T("metric."+metric) + " " + formatValue(value, p.Lang) + " " + p.SpokenUnit(metric) + ", " + p.T("band."+bandLabel(metric, value))
	return scaleSVG(bands, `role="img" aria-label="`+htmlEscape(alt)+`"`, scaleMark{value: value})
}

// The chart box in SVG units. The strip of band colours is left of dayX0.
const (
	dayX0, dayX1 = 38.0, 330.0
	dayY0, dayY1 = 16.0, 96.0
)

// daySVG draws the 24 hours before end, with the highest and the lowest value labelled.
// Points must be in time order. fresh adds the current moment to the axis.
func (p PageData) daySVG(metric string, pts []store.Point, end time.Time, fresh bool, alt string) template.HTML {
	endLabel := ""
	if fresh {
		endLabel = p.T("map.window.live")
	}
	return p.dayChart(metric, pts, end, endLabel, alt)
}

// dayChart is daySVG with its own word at the end of the axis. An empty one also drops the end point.
func (p PageData) dayChart(metric string, pts []store.Point, end time.Time, endLabel, alt string) template.HTML {
	bands := eaqiBands(metric)
	if len(pts) == 0 || len(bands) == 0 {
		return ""
	}
	low, high := pts[0], pts[0]
	for _, pt := range pts {
		if pt.Value < low.Value {
			low = pt
		}
		if pt.Value > high.Value {
			high = pt
		}
	}

	// The axis ends at the next band edge when it is near, so the class is visible.
	top := high.Value * 1.18
	for _, b := range bands {
		if b.Upper != nil && *b.Upper >= high.Value {
			if high.Value <= 0 || *b.Upper <= high.Value*1.6 {
				top = *b.Upper * 1.05
			}
			break
		}
	}
	start := end.Add(-24 * time.Hour)
	if pts[0].Time.Before(start) {
		start = pts[0].Time
	}
	span := end.Sub(start).Seconds()
	if span <= 0 || top <= 0 {
		return ""
	}
	x := func(t time.Time) float64 {
		return dayX0 + clamp(t.Sub(start).Seconds()/span, 0, 1)*(dayX1-dayX0)
	}
	y := func(v float64) float64 { return dayY1 - clamp(v/top, 0, 1)*(dayY1-dayY0) }

	var b strings.Builder
	b.WriteString(`<svg class="aq-day__svg" viewBox="0 0 340 122" role="img" aria-label="` + htmlEscape(alt) + `">`)

	lo := 0.0
	for _, band := range bands {
		hi := top
		if band.Upper != nil {
			hi = math.Min(*band.Upper, top)
		}
		fmt.Fprintf(&b, `<rect class="aq-seg" x="29" y="%.1f" width="5" height="%.1f" fill="%s"/>`, y(hi), y(lo)-y(hi), band.Colour)
		if hi == top {
			break
		}
		lo = hi
	}
	lastY := -100.0
	for i := len(bands) - 1; i >= 0; i-- {
		if bands[i].Upper == nil || *bands[i].Upper >= top {
			continue
		}
		gy := y(*bands[i].Upper)
		fmt.Fprintf(&b, `<path class="aq-grid" d="M%.0f %.1fH%.0f"/>`, dayX0, gy, dayX1)
		// Edges that lie close together would print over each other.
		if gy-lastY >= 11 && gy < dayY1-11 {
			fmt.Fprintf(&b, `<text class="aq-tick" x="%.0f" y="%.1f" text-anchor="end">%s</text>`, dayX0-13, gy+3.5, edgeText(*bands[i].Upper))
			lastY = gy
		}
	}
	fmt.Fprintf(&b, `<path class="aq-axis" d="M%.0f %.0fH%.0f"/><text class="aq-tick" x="%.0f" y="%.1f" text-anchor="end">0</text>`,
		dayX0, dayY1, dayX1, dayX0-13, dayY1+3.5)

	b.WriteString(`<path class="aq-line" d="` + dayLine(pts, x, y) + `"/>`)

	last := pts[len(pts)-1]
	if endLabel != "" && end.Sub(last.Time) <= staleAfter {
		fmt.Fprintf(&b, `<circle class="aq-now-pt" cx="%.1f" cy="%.1f" r="4.5"/>`, x(last.Time), y(last.Value))
	}
	p.dayLabel(&b, high, x, y, true)
	if low.Value < high.Value {
		p.dayLabel(&b, low, x, y, false)
	}

	loc := p.sofiaLoc
	if loc == nil {
		loc = time.UTC
	}
	for t := start.Truncate(time.Hour); !t.After(end); t = t.Add(time.Hour) {
		tx := x(t)
		// Clear of the axis start and of the word for the current moment.
		if t.Before(start) || t.In(loc).Hour()%6 != 0 || tx < dayX0+6 || tx > dayX1-40 {
			continue
		}
		fmt.Fprintf(&b, `<path class="aq-axis" d="M%.1f %.0fv4"/><text class="aq-tick" x="%.1f" y="112" text-anchor="middle">%d</text>`, tx, dayY1, tx, t.In(loc).Hour())
	}
	if endLabel != "" {
		fmt.Fprintf(&b, `<text class="aq-tick aq-tick--now" x="%.0f" y="112" text-anchor="end">%s</text>`, dayX1, htmlEscape(endLabel))
	}
	b.WriteString(`</svg>`)
	return template.HTML(b.String())
}

// dayLine is the path through pts. It breaks where a bucket is missing, that is
// where a step is longer than one and a half times the shortest one.
func dayLine(pts []store.Point, x func(time.Time) float64, y func(float64) float64) string {
	step := time.Duration(math.MaxInt64)
	for i := 1; i < len(pts); i++ {
		step = min(step, pts[i].Time.Sub(pts[i-1].Time))
	}
	gapAfter := func(i int) bool {
		return i == len(pts)-1 || pts[i+1].Time.Sub(pts[i].Time).Seconds() > step.Seconds()*1.5
	}
	var d strings.Builder
	for i, pt := range pts {
		first := i == 0 || gapAfter(i-1)
		cmd := "L"
		if first {
			cmd = "M"
		}
		fmt.Fprintf(&d, "%s%.1f %.1f", cmd, x(pt.Time), y(pt.Value))
		if first && gapAfter(i) {
			d.WriteString("h0") // a zero length line with round caps shows as a dot
		}
	}
	return d.String()
}

// dayLabel marks one point and prints its value and local time beside it.
func (p PageData) dayLabel(b *strings.Builder, pt store.Point, x func(time.Time) float64, y func(float64) float64, above bool) {
	px, py := x(pt.Time), y(pt.Value)
	tx, anchor := px, "middle"
	switch {
	case px > dayX1-46:
		tx, anchor = px+4, "end"
	case px < dayX0+46:
		tx, anchor = math.Max(px-6, dayX0+2), "start"
	}
	ty := py - 7
	if !above && py+14 <= dayY1-3 {
		ty = py + 14
	}
	loc := p.sofiaLoc
	if loc == nil {
		loc = time.UTC
	}
	fmt.Fprintf(b, `<circle class="aq-pt" cx="%.1f" cy="%.1f" r="3.5"/><text class="aq-val" x="%.1f" y="%.1f" text-anchor="%s">%s <tspan class="aq-when">%s</tspan></text>`,
		px, py, tx, math.Max(9, ty), anchor, htmlEscape(formatValue(pt.Value, p.Lang)), pt.Time.In(loc).Format("15:04"))
}
