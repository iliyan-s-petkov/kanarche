package web

import (
	"cmp"
	"fmt"
	"html/template"
	"math"
	"slices"
	"strconv"
	"strings"

	"kanarche.eu/internal/snapshot"
)

// Metrics of the column beside the hero, in reading order. The index has no class for plainGases.
var (
	indexGases   = []string{"NO2", "O3", "SO2"}
	plainGases   = []string{"C6H6", "CO", "NOX"}
	weatherOrder = []string{"temperature", "pressure", "humidity"}
	noiseOrder   = []string{"noise_LAeq", "noise_LA_max"}
)

// areaPanelsHTML is the column beside the hero: the other PM metric, the gases, the
// weather and noise. It is empty for an uncovered area, which publishes no averages.
func (p PageData) areaPanelsHTML(row AreaRow) template.HTML {
	if !row.Covered {
		return ""
	}
	html := p.pmPanel(row) + p.gasPanel(row) +
		p.figureStrip(row, p.T("area.heading.weather"), weatherOrder) + p.figureStrip(row, "", noiseOrder)
	if html == "" {
		return ""
	}
	return template.HTML(`<div class="aq-side">` + html + `</div>`)
}

// valueMarkup is a figure and its unit. An empty string means the area has no value for m.
func (p PageData) valueMarkup(row AreaRow, m string) string {
	v, ok := row.Values[m]
	if !ok {
		return ""
	}
	return htmlEscape(formatValue(v, p.Lang)) + ` <span class="aq-row__unit">` + p.unitMarkup(m) + `</span>`
}

// bandMarkup is the class colour and word of m, empty for a stale page.
func (p PageData) bandMarkup(row AreaRow, m string) string {
	key := bandLabel(m, row.Values[m])
	if key == "" || p.stale() {
		return ""
	}
	return chipDot(eaqiColour(key)) + htmlEscape(p.T("band."+key))
}

// pmPanel is the PM metric the hero does not lead with. Both sources share one scale:
// a solid needle for the area's figure and a dashed one for the official stations.
func (p PageData) pmPanel(row AreaRow) string {
	m := "P1"
	if p.DefaultMetric == m {
		m = "P2"
	}
	value, bands := p.valueMarkup(row, m), eaqiBands(m)
	if value == "" || len(bands) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(`<section class="aq-panel aq-pm" aria-labelledby="aq-pm-h"><div class="aq-pm__head"><h2 id="aq-pm-h" class="aq-h">` +
		htmlEscape(p.T("metric."+m)) + `</h2><span class="aq-pm__val">` + value + `</span>`)
	if band := p.bandMarkup(row, m); band != "" {
		b.WriteString(`<span class="chip">` + band + `</span>`)
	}
	official, both := row.officialValue(m)
	line := p.officialLine(row, m)
	var marks []scaleMark
	if !p.stale() {
		if both {
			marks = append(marks, scaleMark{official, " aq-needle--dash"})
		}
		marks = append(marks, scaleMark{value: row.Values[m]})
	}
	b.WriteString(`</div><div class="aq-scale aq-scale--mini">` + scaleSVG(bands, svgHidden, marks...) + scaleEdges(bands) + `</div>`)
	switch {
	case both && len(marks) > 0:
		b.WriteString(`<ul class="aq-key"><li>` + keyLine("") + htmlEscape(p.T("source.name.sensor_community")) +
			`</li><li>` + keyLine(" aq-needle--dash") + `<span>` + line + `</span></li></ul>`)
	case line != "":
		b.WriteString(`<p class="aq-small">` + line + `</p>`)
	}
	b.WriteString(`</section>`)
	return b.String()
}

// keyLine is a needle's line as the key shows it.
func keyLine(class string) string {
	return `<svg viewBox="0 0 22 10" width="22" height="10" aria-hidden="true" focusable="false"><path class="aq-needle` + class + `" d="M1 5H21"/></svg>`
}

// gasPanel has one row per gas. The three index gases always have a row, the others
// only with a value. The heading names the source once.
func (p PageData) gasPanel(row AreaRow) string {
	has := func(m string) bool { _, ok := row.Values[m]; return ok }
	if !slices.ContainsFunc(indexGases, has) && !slices.ContainsFunc(plainGases, has) {
		return ""
	}
	var b strings.Builder
	b.WriteString(`<section class="aq-panel aq-gases" aria-labelledby="aq-gases-h"><h2 id="aq-gases-h" class="aq-h">` + htmlEscape(p.T("area.heading.gases")))
	if n := row.BySource["eea"].N; n > 0 {
		count := p.T("area.sources.row_one")
		if n > 1 {
			count = strings.ReplaceAll(p.T("area.sources.row"), "{n}", strconv.Itoa(n))
		}
		b.WriteString(` <span class="aq-tag">` + htmlEscape(p.T("source.name.eea")+" · "+count) + `</span>`)
	}
	b.WriteString(`</h2><ul class="aq-rows">`)
	name := func(m string) string {
		return `<li class="aq-row"><span class="aq-row__name">` + htmlEscape(p.T("metric."+m)) + `</span>`
	}
	for _, m := range indexGases {
		value := p.valueMarkup(row, m)
		if value == "" {
			b.WriteString(name(m) + `<span class="aq-row__none">` + htmlEscape(p.T("panel.no_value")) + `</span></li>`)
			continue
		}
		var marks []scaleMark
		if !p.stale() {
			marks = append(marks, scaleMark{value: row.Values[m]})
		}
		b.WriteString(name(m) + `<span class="aq-row__val">` + value + `</span><span class="aq-row__viz aq-scale--mini">` +
			scaleSVG(eaqiBands(m), svgHidden, marks...) + `</span><span class="aq-row__band">` + p.bandMarkup(row, m) + `</span></li>`)
	}
	for _, m := range plainGases {
		if value := p.valueMarkup(row, m); value != "" {
			b.WriteString(name(m) + `<span class="aq-row__val">` + value + `</span><span class="aq-row__none">` + htmlEscape(p.T("area.no_index_class")) + `</span></li>`)
		}
	}
	b.WriteString(`</ul></section>`)
	return b.String()
}

// figureStrip is a plain row of figures without a scale.
func (p PageData) figureStrip(row AreaRow, heading string, metrics []string) string {
	var b strings.Builder
	for _, m := range metrics {
		if value := p.valueMarkup(row, m); value != "" {
			b.WriteString(`<div><dt>` + htmlEscape(p.T("metric."+m)) + `</dt><dd>` + value + `</dd></div>`)
		}
	}
	if b.Len() == 0 {
		return ""
	}
	list := `<dl>` + b.String() + `</dl>`
	if heading == "" {
		return `<div class="aq-weather">` + list + `</div>`
	}
	return `<section class="aq-weather" aria-labelledby="aq-weather-h"><h2 id="aq-weather-h" class="aq-h">` + htmlEscape(heading) + `</h2>` + list + `</section>`
}

// spokenText is a sentence for a screen reader, with the unit in words.
func (p PageData) spokenText(s string) string {
	return strings.ReplaceAll(s, p.T("unit.P2"), p.SpokenUnit("P2"))
}

// normSVG is a 24h mean as a bar with a tick at each daily limit.
func (p PageData) normSVG(mean float64, who, eu int, attrs string) string {
	const x0, w = 4.0, 332.0
	top := math.Max(float64(eu)*1.25, mean*1.2)
	x := func(v float64) float64 { return x0 + v/top*w }
	var b strings.Builder
	fmt.Fprintf(&b, `<svg class="aq-norm__svg" viewBox="0 0 340 46" %s><rect class="aq-track" x="4" y="24" width="332" height="10" rx="2"/><rect class="aq-fill" x="4" y="24" width="%.1f" height="10" rx="2"/>`,
		attrs, x(math.Max(mean, 0))-x0)
	tick := func(limit int, label, anchor string) {
		at := x(float64(limit))
		fmt.Fprintf(&b, `<path class="aq-limit" d="M%.1f 18V40"/><text class="aq-tick" x="%.1f" y="12" text-anchor="%s">%s %d</text>`, at, at, anchor, htmlEscape(label), limit)
	}
	if who == eu {
		tick(who, p.T("area.norms.both"), anchorAt(x(float64(who)), 50))
	} else {
		// Labels lean away from each other when a high mean draws the ticks together.
		whoAnchor, euAnchor := "middle", anchorAt(x(float64(eu)), 32)
		if x(float64(eu))-x(float64(who)) < 60 {
			whoAnchor, euAnchor = "end", "start"
		}
		tick(who, p.T("area.norms.who"), whoAnchor)
		tick(eu, p.T("area.norms.eu"), euAnchor)
	}
	return b.String() + `</svg>`
}

// anchorAt keeps a label of the given half width inside a 340 unit drawing.
func anchorAt(x, half float64) string {
	switch {
	case x < half:
		return "start"
	case x > 340-half:
		return "end"
	}
	return "middle"
}

// whoShareHTML is the count of days over the WHO guideline and their share as a bar.
func (p PageData) whoShareHTML(over, total int) string {
	if total <= 0 {
		return ""
	}
	width := 0.0
	if over > 0 {
		// At least 3 units, so one day in a year is still visible.
		width = math.Max(3, float64(over)/float64(total)*332)
	}
	count := strings.NewReplacer("{n}", strconv.Itoa(over), "{total}", strconv.Itoa(total)).Replace(p.T("area.who_days.count"))
	return `<p class="aq-share__n"><b>` + htmlEscape(count) + `</b></p>` +
		fmt.Sprintf(`<svg class="aq-share__svg" viewBox="0 0 340 12" preserveAspectRatio="none" %s><rect class="aq-track" x="4" y="1" width="332" height="10"/><rect class="aq-fill" x="4" y="1" width="%.1f" height="10"/></svg>`, svgHidden, width)
}

// rankStripHTML puts every area of the same kind on one PM2.5 axis, with the median and
// this area marked. The rank sentence beside it says the same, so the drawing is hidden.
func (rr *Renderer) rankStripHTML(p PageData, meta snapshot.AreaMeta, snap *snapshot.Snapshot) template.HTML {
	type dot struct {
		slug, name string
		value      float64
	}
	var dots []dot
	var values []float64
	for _, m := range peersOf(snap, meta) {
		if v, ok := m.Values[rankMetric]; ok {
			dots = append(dots, dot{m.Slug, rr.rowFrom(m, p.Lang).Name, v})
			values = append(values, v)
		}
	}
	// The snapshot is a map, so the order is fixed here.
	slices.SortFunc(dots, func(a, b dot) int {
		return cmp.Or(cmp.Compare(a.value, b.value), cmp.Compare(a.slug, b.slug))
	})
	median := medianOf(values)
	top := math.Max(20, dots[len(dots)-1].value*1.1)
	x := func(v float64) float64 { return 10 + clamp(v/top, 0, 1)*320 }

	var b strings.Builder
	b.WriteString(`<div class="aq-rank"><svg class="aq-rank__svg" viewBox="0 0 340 74" ` + svgHidden + `><path class="aq-axis" d="M10 40H330"/>`)
	from, labelled := 0.0, 0.0
	for _, band := range eaqiBands(rankMetric) {
		to := top
		if band.Upper != nil {
			to = math.Min(*band.Upper, top)
		}
		fmt.Fprintf(&b, `<rect class="aq-seg" x="%.1f" y="44" width="%.1f" height="4" fill="%s"/>`, x(from), x(to)-x(from), band.Colour)
		if to >= top {
			break
		}
		// Edges that lie close together would print over each other.
		if x(to)-labelled >= 18 {
			fmt.Fprintf(&b, `<text class="aq-tick" x="%.1f" y="60" text-anchor="middle">%s</text>`, x(to), edgeText(to))
			labelled = x(to)
		}
		from = to
	}
	for _, d := range dots {
		if d.slug != meta.Slug {
			fmt.Fprintf(&b, `<circle class="aq-dot" cx="%.1f" cy="34" r="4.5"><title>%s, %s %s</title></circle>`,
				x(d.value), htmlEscape(d.name), formatValue(d.value, p.Lang), htmlEscape(p.T("unit."+rankMetric)))
		}
	}
	mx, own := x(median), meta.Values[rankMetric]
	fmt.Fprintf(&b, `<path class="aq-limit" d="M%.1f 24V40"/><text class="aq-tick" x="%.1f" y="72" text-anchor="%s">%s</text>`,
		mx, mx, anchorAt(mx, 45), htmlEscape(strings.ReplaceAll(p.T("area.rank.median"), "{value}", formatValue(median, p.Lang))))
	label := p.Area.Name + " " + formatValue(own, p.Lang)
	// About 3.5 units per letter on each side of the dot.
	fmt.Fprintf(&b, `<circle class="aq-dot aq-dot--me" cx="%.1f" cy="34" r="6.5"/><text class="aq-val" x="%.1f" y="16" text-anchor="%s">%s</text></svg></div>`,
		x(own), x(own), anchorAt(x(own), 3.5*float64(len([]rune(label)))), htmlEscape(label))
	return template.HTML(b.String())
}
