package web

import (
	"encoding/json"
	"html/template"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"kanarche.eu/internal/snapshot"
)

// staleAfter is how long past a snapshot's GeneratedAt a reader is told "this
// is the latest we have, nothing newer has arrived" instead of a plain
// present-tense reading — six poll cycles at the collector's five-minute
// cadence (§1 of the SEO6 plan). The boundary is exclusive: exactly 30
// minutes is not yet stale.
const staleAfter = 30 * time.Minute

// Crumb is one entry in an area page's breadcrumb trail. Current marks the
// last crumb, the page's own subject, printed as text rather than a link.
type Crumb struct {
	Name    string
	URL     string
	Current bool
}

// AreaLinkBlock is one nav.area-links section: a heading and the areas it
// links to.
type AreaLinkBlock struct {
	Label string
	Items []AreaRow
	// Heading and Intro replace Label as a heading with a paragraph under it; set on the Sofia city page only.
	Heading string
	Intro   string
}

// Fold reports whether the list is long enough to start closed.
func (b AreaLinkBlock) Fold() bool { return len(b.Items) > 8 }

// ParentChain returns meta's ancestors, immediate parent first and the root
// oblast last — "" ParentSlug (an oblast itself) yields an empty chain. Owned
// here, by name, so the SEO5 JSON-LD BreadcrumbList can call it once both
// branches have merged (see snapshot.AreaMeta.ParentSlug's doc comment) rather
// than recomputing the walk a second way.
func (rr *Renderer) ParentChain(meta snapshot.AreaMeta, snap *snapshot.Snapshot, lang string) []AreaRow {
	var chain []AreaRow
	cur := meta
	for cur.ParentSlug != "" {
		parent, ok := snap.KnownSlugs[cur.ParentSlug]
		if !ok {
			break
		}
		chain = append(chain, rr.rowFrom(parent, lang))
		cur = parent
	}
	return chain
}

// crumbLabel is an area's breadcrumb/link text: the oblast label form
// ("Област Пловдив") for an oblast, the plain name otherwise — a district
// crumb reads "Младост", not "Район Младост"; the subject-form prefix belongs
// to the sentence, not the link trail.
func (p PageData) crumbLabel(row AreaRow) string {
	if row.Kind == "oblast" {
		return p.oblastFormRow(row)
	}
	return row.Name
}

// AreaHeading is the H1 of an area page, a descriptive sentence per kind so each
// language owns its grammar: an oblast takes its inline form ("в област Варна"),
// a city its name, a Sofia district "в район {name}". The breadcrumb's current
// crumb still uses crumbLabel, so it stays the bare name.
func (p PageData) AreaHeading() string {
	row := *p.Area
	switch row.Kind {
	case "oblast":
		return strings.ReplaceAll(p.T("area.h1.oblast"), "{inline}", p.oblastFormKey(row, "seo.oblast.inline"))
	case "city", "town":
		// Bulgarian needs "във" before В and Ф names; the _vav key exists only
		// where the grammar needs it, so other languages fall through to city.
		key := "area.h1.city"
		if startsWithVav(row.Name) && p.cat.Has(p.Lang, "area.h1.city_vav") {
			key = "area.h1.city_vav"
		}
		return strings.ReplaceAll(p.T(key), "{name}", row.Name)
	default:
		key := districtKey("area.h1.neighbourhood", row.DistrictCity)
		return strings.NewReplacer("{name}", row.Name, "{city}", row.DistrictCity).Replace(p.T(key))
	}
}

// cityLiveDescription is the city meta description with the live PM2.5 and PM10 values.
// It reports false when the page is stale or either value is missing, so the caller keeps the static copy.
func (p PageData) cityLiveDescription(row AreaRow) (string, bool) {
	if !cityLike(row.Kind) || !row.Covered || p.stale() {
		return "", false
	}
	pm25, ok25 := row.Values["P2"]
	pm10, ok10 := row.Values["P1"]
	if !ok25 || !ok10 {
		return "", false
	}
	// Same в/във choice as the h1. The en _vav text equals the base text.
	key := "seo.city.description_live"
	if startsWithVav(row.Name) {
		key += "_vav"
	}
	// The level is the worse of the two bands, as on the page's AQI line.
	band := eaqiComposite(row.Values)
	if band == "" {
		band = bandLabel(p.DefaultMetric, row.Value)
	}
	return strings.NewReplacer(
		"{name}", row.Name,
		"{pm25}", formatValue(pm25, p.Lang),
		"{pm10}", formatValue(pm10, p.Lang),
		"{cat}", p.T("band."+band),
	).Replace(p.T(row.descKey(key))), true
}

// cityLike is true for the kinds whose page reads as a settlement: provincial capitals and other towns.
func cityLike(kind string) bool { return kind == "city" || kind == "town" }

// startsWithVav reports whether a name begins with в or ф in either case. Those
// letters take "във" rather than "в" in the Bulgarian h1 sentence. ToLower
// folds Cyrillic capitals too, so В and Ф match.
func startsWithVav(name string) bool {
	lower := strings.ToLower(name)
	return strings.HasPrefix(lower, "в") || strings.HasPrefix(lower, "ф")
}

// oblastFormRow resolves row's oblast label form the same way areaSEO's
// oblastForm does, without needing the Renderer: PageData already carries the
// catalogue.
func (p PageData) oblastFormRow(row AreaRow) string {
	return p.oblastFormKey(row, "seo.oblast.label")
}

// oblastFormKey resolves an oblast's label or inline form for baseKey, using the
// per-slug override key when the catalogue has one.
func (p PageData) oblastFormKey(row AreaRow, baseKey string) string {
	if key := baseKey + "." + row.Slug; p.cat.Has(p.Lang, key) {
		return p.cat.T(p.Lang, key)
	}
	return strings.ReplaceAll(p.T(baseKey), "{name}", row.Name)
}

// Breadcrumbs assembles the trail for one area page, shared by the visible nav
// and the JSON-LD BreadcrumbList: home, the areas directory, the chain (as
// ParentChain returned it) reversed to root-first order, then the current area.
func (p PageData) Breadcrumbs(row AreaRow, chain []AreaRow) []Crumb {
	out := make([]Crumb, 0, len(chain)+3)
	out = append(out, Crumb{Name: p.T("area.breadcrumb.home"), URL: p.Path("/")})
	out = append(out, Crumb{Name: p.T("nav.areas"), URL: p.Path("/areas")})
	for i := len(chain) - 1; i >= 0; i-- {
		a := chain[i]
		out = append(out, Crumb{Name: p.crumbLabel(a), URL: p.Path("/area/" + a.Slug)})
	}
	out = append(out, Crumb{Name: p.crumbLabel(row), URL: p.Path("/area/" + row.Slug), Current: true})
	return out
}

// areaSubject is the sentence-start form of an area's name: the oblast label
// for an oblast, the plain name for a city, "Район {name}"/"{name} district"
// for a Sofia district.
func (p PageData) areaSubject(row AreaRow) string {
	switch row.Kind {
	case "country":
		return p.T("area.subject.country")
	case "oblast":
		return p.oblastFormRow(row)
	case "city", "town":
		return row.Name
	default:
		return strings.ReplaceAll(p.T("area.subject.district"), "{name}", row.Name)
	}
}

// AnnounceSubject names the area in the refresh change sentence. Empty off an area page.
func (p PageData) AnnounceSubject() string {
	if p.Area == nil {
		return ""
	}
	return p.areaSubject(*p.Area)
}

// sensorsText is the key/key_one plural pattern (§4): "1 сензор" versus
// "N сензора" — no plural engine, just two catalogue keys picked by count.
func (p PageData) sensorsText(n int) string {
	if n == 1 {
		return p.T("area.sensors_one")
	}
	return strings.ReplaceAll(p.T("area.sensors"), "{n}", strconv.Itoa(n))
}

// htmlEscape is template.HTMLEscapeString wrapped to return a string, for the
// manual {placeholder} substitution below — the sentence is built as text and
// wrapped in template.HTML only once, complete, so every piece dropped into
// it must be escaped by hand first.
func htmlEscape(s string) string {
	var b strings.Builder
	template.HTMLEscape(&b, []byte(s))
	return b.String()
}

// timeTag wraps display in a machine-readable <time>, its datetime attribute
// in UTC RFC 3339 — so a page left open after the snapshot refreshes still
// carries the moment its own sentence describes, rather than only the words.
func timeTag(t time.Time, display string) string {
	return `<time datetime="` + t.UTC().Format(time.RFC3339) + `">` + htmlEscape(display) + `</time>`
}

// sofiaLayout formats t in Europe/Sofia using the catalogue's time.layout — a
// Go layout string, so a third language brings its own date order without a
// code change.
func (p PageData) sofiaLayout(t time.Time) string {
	loc := p.sofiaLoc
	if loc == nil {
		loc = time.UTC
	}
	return t.In(loc).Format(p.T("time.layout"))
}

// clockOrYesterday is {min_at}/{max_at}: "at 13:20" when t falls on the same
// Sofia calendar date as ref (GeneratedAt), "yesterday at 21:40" otherwise.
func (p PageData) clockOrYesterday(t, ref time.Time) string {
	loc := p.sofiaLoc
	if loc == nil {
		loc = time.UTC
	}
	ts, rs := t.In(loc), ref.In(loc)
	clock := ts.Format("15:04")
	if ts.Year() == rs.Year() && ts.YearDay() == rs.YearDay() {
		return strings.ReplaceAll(p.T("time.clock"), "{clock}", clock)
	}
	return strings.ReplaceAll(p.T("time.yesterday"), "{clock}", clock)
}

// stale reports whether Now has drifted more than staleAfter past the
// snapshot's GeneratedAt — see staleAfter.
func (p PageData) stale() bool { return p.Now.Sub(p.GeneratedAt) > staleAfter }

// areaHeroHTML is the lead of an area page: the sentence, the index chip and the
// scale. A stale page keeps the bare scale. An area without a value has the sentence alone.
func (p PageData) areaHeroHTML(row AreaRow) template.HTML {
	now := string(p.areaNowHTML(row))
	if !row.Covered || !row.HasValue {
		return template.HTML(now)
	}
	fresh := !p.stale()
	var b strings.Builder
	if colour := eaqiColour(p.areaAQIKey(row)); fresh && colour != "" {
		b.WriteString(`<svg class="aq-hero__bar" viewBox="0 0 1 1" preserveAspectRatio="none" aria-hidden="true" focusable="false"><rect width="1" height="1" fill="` + colour + `"></rect></svg>`)
	}
	b.WriteString(`<div class="aq-head">` + now)
	if fresh {
		b.WriteString(string(p.areaAQIHTML(row)))
	}
	b.WriteString(`</div>`)
	if line := p.officialLine(row, p.DefaultMetric); line != "" {
		b.WriteString(`<p class="aq-small">` + line + `</p>`)
	}
	if scale := p.scaleHTML(p.DefaultMetric, row.Value, fresh); scale != "" {
		b.WriteString(string(scale) + `<p class="aq-small aq-cap">` + htmlEscape(p.T("map.legend.source")) +
			` <a class="link" href="` + htmlEscape(p.Path("/air-pollution")) + `">` + htmlEscape(p.T("map.legend.about")) + `</a></p>`)
	}
	return template.HTML(b.String())
}

// areaNowHTML renders the air-now sentence — the four-state table in §1 of
// the SEO6 plan, evaluated in this order: stale first (it overrides
// covered/few/none because a stale reading needs different wording however
// many sensors last reported), then covered-with-a-value, then no sensors at
// all, then everything else as "few". A covered area with no value for the
// page's default metric gets area.now_no_metric.
// A current value is set large, with the words before and after it as small print.
func (p PageData) areaNowHTML(row AreaRow) template.HTML {
	text := p.areaNowText(row)
	if row.Covered && row.HasValue && !p.stale() {
		value, unit := htmlEscape(formatValue(row.Value, p.Lang)), p.unitMarkup(p.DefaultMetric)
		lead, rest, ok := strings.Cut(text, value+" "+unit)
		if meta, dot := strings.CutPrefix(rest, ". "); ok && dot {
			return template.HTML(`<p class="area-now aq-now"><span class="aq-now__lead">` + lead +
				`</span><span class="aq-now__val">` + value + ` <span class="aq-now__unit">` + unit +
				`</span></span><span class="visually-hidden">. </span><span class="aq-now__meta">` + meta + `</span></p>`)
		}
	}
	return template.HTML(`<p class="area-now">` + text + `</p>`)
}

// areaAQIHTML is the "AQI (ЕС): level" chip and the WHO pill, empty when the area has no value to rate.
func (p PageData) areaAQIHTML(row AreaRow) template.HTML {
	line := p.areaAQIText(row)
	if line == "" {
		return ""
	}
	pill := ""
	if text := p.areaWHOBadge(row); text != "" {
		pill = ` <span class="who-pill">` + htmlEscape(text) + `</span>`
	}
	return template.HTML(`<p class="area-aqi aq-aqi"><span class="chip">` + chipDot(eaqiColour(p.areaAQIKey(row))) + line + `</span>` + pill + `</p>`)
}

// chipDot is the class colour beside a class word.
func chipDot(colour string) string {
	return `<svg class="chip__dot" viewBox="0 0 14 14" width="14" height="14" aria-hidden="true" focusable="false"><circle cx="7" cy="7" r="6.5" fill="` +
		colour + `" stroke="currentColor"></circle></svg>`
}

// areaAQIKey is the worse of the PM2.5 and PM10 bands, falling back to the default metric's band.
func (p PageData) areaAQIKey(row AreaRow) string {
	if !row.Covered || !row.HasValue {
		return ""
	}
	if key := eaqiComposite(row.Values); key != "" {
		return key
	}
	return bandLabel(p.DefaultMetric, row.Value)
}

// areaAQIText is the line without its wrapper, shared with the home summary.
func (p PageData) areaAQIText(row AreaRow) string {
	key := p.areaAQIKey(row)
	if key == "" {
		return ""
	}
	return strings.ReplaceAll(p.T("area.aqi_level"), "{band}", htmlEscape(p.T("band."+key)))
}

// areaNowText is the sentence areaNowHTML wraps, shared with the home summary.
func (p PageData) areaNowText(row AreaRow) string {
	subject := htmlEscape(p.areaSubject(row))
	timeHTML := timeTag(p.GeneratedAt, p.sofiaLayout(p.GeneratedAt))

	_, citizenMeasured := row.BySource["sensor.community"].Values[p.DefaultMetric]
	var key string
	switch {
	case p.stale():
		if row.Covered && row.HasValue {
			key = "area.now_stale"
		} else {
			key = "area.now_none_stale"
		}
	case row.Covered && row.HasValue:
		key = "area.now"
	case row.Covered && p.Area != nil && citizenMeasured:
		// Citizen sensors measure it, but at too few places for a value.
		return htmlEscape(p.factText("faq.a4_none"))
	case row.Covered:
		key = "area.now_no_metric"
	case row.SensorCount == 0:
		key = "area.now_none"
	default:
		key = "area.now_few"
	}

	text := p.T(key)
	text = strings.ReplaceAll(text, "{subject}", subject)
	// bg's time.layout ends in "ч."; don't close the sentence with a second period.
	if strings.HasSuffix(p.sofiaLayout(p.GeneratedAt), ".") {
		text = strings.ReplaceAll(text, "{time}.", "{time}")
	}
	text = strings.ReplaceAll(text, "{time}", timeHTML)
	// "Median of {sensors}" describes the citizen headline; the other sentences count every station.
	count := row.SensorCount
	if key == "area.now" || key == "area.now_stale" {
		count = row.MedianCount(row.headlineSourceOf(p.DefaultMetric))
	}
	text = strings.ReplaceAll(text, "{sensors}", htmlEscape(p.sensorsText(count)))
	text = strings.ReplaceAll(text, "{metric}", htmlEscape(p.T("metric."+p.DefaultMetric)))
	if row.HasValue {
		text = strings.ReplaceAll(text, "{unit}", p.unitMarkup(p.DefaultMetric))
		text = strings.ReplaceAll(text, "{value}", htmlEscape(formatValue(row.Value, p.Lang)))
	}
	return text
}

// areaDayHTML renders the last 24 hours as a chart whose text alternative is the
// min/max sentence. Without a series it is the sentence. It is "" for an uncovered
// area, one without a value or a DayRange, and for a stale one without a series.
func (p PageData) areaDayHTML(row AreaRow) template.HTML {
	if !row.Covered || !row.HasValue || row.Day == nil {
		return ""
	}
	sentence := func(unit string) string {
		return strings.NewReplacer(
			"{min}", formatValue(row.Day.Min, p.Lang),
			"{max}", formatValue(row.Day.Max, p.Lang),
			"{unit}", unit,
			"{min_at}", p.clockOrYesterday(row.Day.MinAt, p.GeneratedAt),
			"{max_at}", p.clockOrYesterday(row.Day.MaxAt, p.GeneratedAt),
		).Replace(p.T("area.day"))
	}
	if svg := p.daySVG(p.DefaultMetric, row.Day.Points, p.GeneratedAt, !p.stale(), sentence(p.SpokenUnit(p.DefaultMetric))); svg != "" {
		return svg
	}
	if p.stale() {
		return ""
	}
	return template.HTML(`<p class="area-day">` + strings.ReplaceAll(htmlEscape(sentence("{unit}")), "{unit}", p.unitMarkup(p.DefaultMetric)) + `</p>`)
}

// whoOver is the hero metric's 24h mean and its WHO guideline, reported only when the
// ratio rounded to one decimal is above 1.0.
func (p PageData) whoOver(row AreaRow) (mean float64, limit int, ratio float64, ok bool) {
	limit = map[string]int{"P2": whoDay25, "P1": whoDay10}[p.DefaultMetric]
	mean, ok = row.Day24Mean[p.DefaultMetric]
	if !ok || limit == 0 || p.stale() || !row.Covered || !row.HasValue {
		return 0, 0, 0, false
	}
	ratio = math.Round(mean/float64(limit)*10) / 10
	return mean, limit, ratio, ratio > 1
}

// areaWHOBadge is the hero pill's text, or "" when the mean is not over the guideline.
func (p PageData) areaWHOBadge(row AreaRow) string {
	_, _, ratio, ok := p.whoOver(row)
	if !ok {
		return ""
	}
	return strings.ReplaceAll(p.T("who.badge"), "{ratio}", formatValue(ratio, p.Lang))
}

// areaWHODayHTML states the 24h mean over the WHO guideline, or "" when it is not over.
func (p PageData) areaWHODayHTML(row AreaRow) template.HTML {
	mean, limit, _, ok := p.whoOver(row)
	if !ok {
		return ""
	}
	text := strings.NewReplacer(
		"{metric}", htmlEscape(p.T("metric."+p.DefaultMetric)),
		"{mean}", htmlEscape(formatValue(mean, p.Lang)),
		"{limit}", strconv.Itoa(limit),
		"{unit}", p.unitMarkup(p.DefaultMetric),
	).Replace(p.T("area.who_day"))
	return template.HTML(`<p class="area-day">` + text + `</p>`)
}

// Daily limits for the city comparison, in µg/m³. WHO 2021 air quality guideline (24h) and the EU daily limit
// from 2030 in Directive (EU) 2024/2881.
const (
	whoDay25, whoDay10 = snapshot.WHODayPM25, snapshot.WHODayPM10
	euDay25, euDay10   = 25, 45
)

// areaCompareHTML draws the 24h means against the WHO and EU daily limits on a city page.
// The sentence with the means is the text alternative of the bars.
// It is empty for other kinds and under the areaDayHTML gate, and when either metric has no 24h mean.
func (p PageData) areaCompareHTML(row AreaRow) template.HTML {
	if !cityLike(row.Kind) || p.stale() || !row.Covered || !row.HasValue {
		return ""
	}
	pm25, ok25 := row.Day24Mean["P2"]
	pm10, ok10 := row.Day24Mean["P1"]
	if !ok25 || !ok10 {
		return ""
	}
	fill := strings.NewReplacer(
		"{pm25}", formatValue(pm25, p.Lang), "{pm10}", formatValue(pm10, p.Lang),
		"{who25}", strconv.Itoa(whoDay25), "{who10}", strconv.Itoa(whoDay10),
		"{eu25}", strconv.Itoa(euDay25), "{eu10}", strconv.Itoa(euDay10),
	)
	attrs := `role="img" aria-label="` + htmlEscape(p.spokenText(fill.Replace(p.T("area.compare.day")))) + `"`
	var b strings.Builder
	b.WriteString(`<section class="aq-norms" aria-labelledby="aq-norms-h"><h3 id="aq-norms-h" class="aq-h">` + htmlEscape(p.T("area.norms.heading")) + `</h3><div class="aq-norms__grid">`)
	for _, n := range []struct {
		metric  string
		mean    float64
		who, eu int
	}{{"P2", pm25, whoDay25, euDay25}, {"P1", pm10, whoDay10, euDay10}} {
		b.WriteString(`<div class="aq-norm"><p class="aq-norm__name">` + string(p.PMLink(n.metric)) + ` <b>` + htmlEscape(formatValue(n.mean, p.Lang)) +
			`</b> <span class="aq-row__unit">` + p.unitMarkup(n.metric) + `</span></p>` + p.normSVG(n.mean, n.who, n.eu, attrs) + `</div>`)
		// The sentence covers both bars, so it is read once.
		attrs = svgHidden
	}
	var legal []string
	for _, key := range []string{"area.compare.who", "area.compare.eu", "area.compare.note"} {
		legal = append(legal, htmlEscape(fill.Replace(p.T(key))))
	}
	b.WriteString(`</div><p class="aq-small">` + strings.Join(legal, " ") + `</p></section>`)
	return template.HTML(b.String())
}

// areaSeasonHTML renders the season paragraph with its link to the air pollution explainer.
func (p PageData) areaSeasonHTML() template.HTML {
	return template.HTML(`<p class="area-season">` + string(p.linkedText("area.season.body",
		phLink{"{air_link}", p.T("area.season.link"), p.Path("/air-pollution")})) + `</p>`)
}

// minWHODays is the fewest days with data before the year of WHO days is shown.
const minWHODays = 60

// areaWHODaysHTML renders the days over the WHO guideline in the past year, or "" under minWHODays.
func (p PageData) areaWHODaysHTML(row AreaRow) template.HTML {
	d := row.WHODays
	if d == nil || d.DaysWithData < minWHODays {
		return ""
	}
	key := "area.over_who"
	switch d.DaysOver {
	case 0:
		key = "area.over_who_zero"
	case 1:
		key = "area.over_who_one"
	}
	date := p.longDate(d.WorstDay)
	text := strings.NewReplacer(
		"{days}", strconv.Itoa(d.DaysWithData),
		"{n_days}", strconv.Itoa(d.DaysOver),
		"{day_noun}", p.T("area.over_who.days"),
		"{area_in}", p.areaIn(),
		"{area}", p.areaPlain(row),
		"{who}", strconv.Itoa(whoDay25),
		"{worst_date}", date,
		"{max}", formatValue(d.WorstMean, p.Lang),
	).Replace(p.T(key))
	return template.HTML(`<div class="aq-share">` + p.whoShareHTML(d.DaysOver, d.DaysWithData) + `<p class="area-who-days">` + htmlEscape(text) + `</p></div>`)
}

// healthBandKeys is the catalogue suffix per bandClass index, best first.
var healthBandKeys = [...]string{"good", "fair", "moderate", "poor", "very_poor", "extremely_poor"}

// eaqiGuidanceURL is the EEA page the per-band health messages come from.
const eaqiGuidanceURL = "https://airindex.eea.europa.eu/AQI/index.html"

// areaHealthHTML renders the EEA health guidance for the page's PM band, or ""
// under the same gate as areaDayHTML (stale, uncovered, no value) and when the
// metric has no scale. Guidance about current air must not rest on an old reading.
func (p PageData) areaHealthHTML(row AreaRow) template.HTML {
	// The messages are the EEA's PM bands; other metrics have scales too.
	if p.DefaultMetric != "P1" && p.DefaultMetric != "P2" {
		return ""
	}
	if p.stale() || !row.Covered || !row.HasValue {
		return ""
	}
	i := bandClass(p.DefaultMetric, row.Value)
	if i < 0 || i >= len(healthBandKeys) {
		return ""
	}
	band := "health." + healthBandKeys[i]
	var b strings.Builder
	general, sensitive := htmlEscape(p.T(band+".general")), htmlEscape(p.T(band+".sensitive"))
	forAll, forSensitive := `<dt>`+htmlEscape(p.T("health.general"))+`</dt>`, `<dt>`+htmlEscape(p.T("health.sensitive"))+`</dt>`
	b.WriteString(`<section class="aq-advice" aria-labelledby="area-health-h"><h2 id="area-health-h" class="aq-h">` + htmlEscape(p.T("health.heading")) + `</h2>`)
	if general == sensitive {
		// One message for both groups. The style sheet shows it above them.
		b.WriteString(`<dl class="aq-advice__dl aq-advice__dl--one">` + forAll + forSensitive + `<dd class="aq-advice__msg">` + general + `</dd></dl>`)
	} else {
		b.WriteString(`<dl class="aq-advice__dl">` + forAll + `<dd class="aq-advice__msg">` + general + `</dd>` + forSensitive + `<dd>` + sensitive + `</dd></dl>`)
	}
	b.WriteString(`<details class="aq-more"><summary>` + htmlEscape(p.T("licences.source")) + `</summary><p class="aq-small">` + htmlEscape(p.T("health.source")) +
		` <a href="` + eaqiGuidanceURL + `" rel="noopener noreferrer">` + htmlEscape(p.T("health.link")) + `</a></p></details></section>`)
	return template.HTML(b.String())
}

// haversineKM is the great-circle distance between two centroids, in
// kilometres — enough for ranking "nearest", not for anything a boundary
// query should answer instead.
func haversineKM(lat1, lon1, lat2, lon2 float64) float64 {
	const earthRadiusKM = 6371.0
	toRad := func(d float64) float64 { return d * math.Pi / 180 }
	dLat, dLon := toRad(lat2-lat1), toRad(lon2-lon1)
	a := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(toRad(lat1))*math.Cos(toRad(lat2))*math.Sin(dLon/2)*math.Sin(dLon/2)
	return earthRadiusKM * 2 * math.Atan2(math.Sqrt(a), math.Sqrt(1-a))
}

// nearestSameKind ranks every OTHER area of meta's own kind by centroid
// distance and returns the closest n. Ties broken by slug, so the order is
// deterministic across renders — a "4 nearest" list that reshuffled on every
// page load would be a list that isn't answering a question.
func (rr *Renderer) nearestSameKind(meta snapshot.AreaMeta, snap *snapshot.Snapshot, lang string, n int) []AreaRow {
	type candidate struct {
		meta snapshot.AreaMeta
		dist float64
	}
	candidates := make([]candidate, 0, len(snap.KnownSlugs))
	for slug, m := range snap.KnownSlugs {
		if slug == meta.Slug || m.Kind != meta.Kind || !sameDistrictCity(meta, m) {
			continue
		}
		d := haversineKM(meta.CentroidLat, meta.CentroidLon, m.CentroidLat, m.CentroidLon)
		candidates = append(candidates, candidate{m, d})
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].dist != candidates[j].dist {
			return candidates[i].dist < candidates[j].dist
		}
		return candidates[i].meta.Slug < candidates[j].meta.Slug
	})
	if len(candidates) > n {
		candidates = candidates[:n]
	}
	out := make([]AreaRow, len(candidates))
	for i, c := range candidates {
		out[i] = rr.rowFrom(c.meta, lang)
	}
	return out
}

// childrenOf returns every area whose ParentSlug is meta.Slug, sorted by
// name — the inverse of ParentChain, built from KnownSlugs rather than a
// second query, per §0 item 1 of the SEO6 plan.
func (rr *Renderer) childrenOf(meta snapshot.AreaMeta, snap *snapshot.Snapshot, lang string) []AreaRow {
	var out []AreaRow
	for _, m := range snap.KnownSlugs {
		if m.ParentSlug == meta.Slug {
			out = append(out, rr.rowFrom(m, lang))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// areaSensorDistricts maps sensor id to its Sofia district name for the area's sensor table.
// Empty unless the area holds districts below it. A district page names only itself.
func (rr *Renderer) areaSensorDistricts(meta snapshot.AreaMeta, snap *snapshot.Snapshot, lang string) string {
	out := rr.sensorDistrictNames(meta, snap, lang)
	if len(out) == 0 {
		return ""
	}
	b, err := json.Marshal(out)
	if err != nil {
		return ""
	}
	return string(b)
}

// sensorDistrictNames is the {sensor id: district name} map behind both the island's
// data-districts and the static table's district column. Nil when the area names none.
func (rr *Renderer) sensorDistrictNames(meta snapshot.AreaMeta, snap *snapshot.Snapshot, lang string) map[string]string {
	if meta.Kind == "neighbourhood" {
		return nil
	}
	out := map[string]string{}
	for id, loc := range snap.SensorLocations {
		m, ok := snap.KnownSlugs[loc.Slug]
		if !ok || m.Kind != "neighbourhood" || !descendsFrom(m, meta.Slug, snap) {
			continue
		}
		out[strconv.FormatInt(id, 10)] = rr.rowFrom(m, lang).Name
	}
	return out
}

// descendsFrom walks m's parent chain. The bound guards against a cycle in bad data.
func descendsFrom(m snapshot.AreaMeta, slug string, snap *snapshot.Snapshot) bool {
	for range 8 {
		if m.ParentSlug == "" {
			return false
		}
		if m.ParentSlug == slug {
			return true
		}
		m = snap.KnownSlugs[m.ParentSlug]
	}
	return false
}

// nearestLabelKey names the "Nearest" block by kind — a district's nearest
// list is other districts, an oblast's is other oblasti, and the three read
// differently in both languages.
func nearestLabelKey(kind string) string {
	switch kind {
	case "oblast":
		return "area.nearest.oblast"
	case "city":
		return "area.nearest.city"
	default:
		return "area.siblings.districts"
	}
}

// nearestCount is how many same-kind areas the "Nearest" block lists (§1).
const nearestCount = 4

// buildAreaLinks fills in an area page's breadcrumb and the three
// nav.area-links blocks (Part of / Children / Nearest), per the per-kind
// table in §1 of the SEO6 plan:
//
//   - oblast: no parent block; children is the one областен град (omitted
//     for sofiyska-oblast, which contains no city); nearest is 4 oblasti.
//   - city: parent is its oblast; children is the city's districts where it
//     has any (Sofia); nearest is 4 cities.
//   - neighbourhood (a Sofia district): parent is the chain София, Област
//     София-град; no children; the siblings block lists every other district.
func (rr *Renderer) buildAreaLinks(p *PageData, meta snapshot.AreaMeta, row AreaRow, snap *snapshot.Snapshot, lang string) {
	chain := rr.ParentChain(meta, snap, lang)
	p.Crumbs = p.Breadcrumbs(row, chain)
	for _, a := range append([]AreaRow{row}, chain...) {
		if a.Kind == "oblast" {
			p.WarningProvince = a.Slug
			break
		}
	}

	if len(chain) > 0 {
		p.AreaParentBlock = &AreaLinkBlock{Label: p.T("area.parent"), Items: chain}
	}

	// Towns get their own block: the oblast's "provincial capital" heading would be false for them.
	var children, towns []AreaRow
	for _, c := range rr.childrenOf(meta, snap, lang) {
		if c.Kind == "town" {
			towns = append(towns, c)
		} else {
			children = append(children, c)
		}
	}
	if len(towns) > 0 {
		p.AreaTownsBlock = &AreaLinkBlock{Label: p.T("area.children.towns"), Items: towns}
	}

	if len(children) > 0 {
		label := p.T("area.children.oblast")
		// Districts are the neighbourhood-kind children; Sofia keeps its own label, any other city names itself.
		if children[0].Kind == "neighbourhood" {
			label = p.districtsLabel(meta.Slug, row.Name)
		}
		p.AreaChildrenBlock = &AreaLinkBlock{Label: label, Items: children}
		// The Sofia city page is the districts hub; it is identified by slug and kind, via sofiaHubSlug.
		if meta.Slug == sofiaHubSlug && meta.Kind == "city" && children[0].Kind == "neighbourhood" {
			p.AreaChildrenBlock.Heading = p.T("area.districts.heading")
			p.AreaChildrenBlock.Intro = strings.ReplaceAll(p.T("area.districts.intro"), "{n}", strconv.Itoa(len(children)))
		}
	}

	// A district lists every sibling district, nearest first, under its own heading.
	count := nearestCount
	if meta.Kind == "neighbourhood" {
		count = len(snap.KnownSlugs)
	}
	// Towns are too few for a "nearest" list.
	if nearest := rr.nearestSameKind(meta, snap, lang, count); len(nearest) > 0 && meta.Kind != "town" {
		p.AreaNearestBlock = &AreaLinkBlock{Label: p.T(nearestLabelKey(meta.Kind)), Items: nearest}
	}
}

// districtsLabel names the districts of a city: Sofia keeps its own label, any other city names itself.
func (p PageData) districtsLabel(citySlug, cityName string) string {
	if citySlug == sofiaHubSlug {
		return p.T("area.children.districts")
	}
	return strings.ReplaceAll(p.T("area.children.districts_city"), "{city}", cityName)
}

// DirGroup is one /areas directory entry: an oblast, its own label form, the
// cities inside it, and the districts of a city that has them (Sofia,
// Plovdiv, Varna) nested under that city (§3 of the SEO6 plan).
type DirGroup struct {
	Oblast AreaRow
	Label  string
	Cities []AreaRow
	// DistrictBlocks holds one block per city that has districts, in city name order.
	DistrictBlocks []DistrictBlock
}

// DistrictBlock is one city's districts under a heading naming that city.
type DistrictBlock struct {
	Label string
	Rows  []AreaRow
}

// buildDirectory is the /areas directory: every oblast, its cities, and
// Sofia's districts nested under it — 28 + 27 + 24 = 79 slugs linked from
// server HTML, in name order (Go's byte order sorts the Bulgarian alphabet
// correctly, so no collation table is needed here).
func (rr *Renderer) buildDirectory(snap *snapshot.Snapshot, lang string) []DirGroup {
	oblasts := rr.areaRows(snap, lang, "oblast")
	sort.Slice(oblasts, func(i, j int) bool { return oblasts[i].Name < oblasts[j].Name })

	groups := make([]DirGroup, 0, len(oblasts))
	for _, ob := range oblasts {
		g := DirGroup{Oblast: ob, Label: PageData{Lang: lang, cat: rr.cat}.oblastFormRow(ob)}

		var cities []AreaRow
		for _, m := range snap.KnownSlugs {
			if cityLike(m.Kind) && m.ParentSlug == ob.Slug {
				cities = append(cities, rr.rowFrom(m, lang))
			}
		}
		sort.Slice(cities, func(i, j int) bool { return cities[i].Name < cities[j].Name })
		g.Cities = cities

		for _, c := range cities {
			var districts []AreaRow
			for _, m := range snap.KnownSlugs {
				if m.Kind == "neighbourhood" && m.ParentSlug == c.Slug {
					districts = append(districts, rr.rowFrom(m, lang))
				}
			}
			if len(districts) == 0 {
				continue
			}
			sort.Slice(districts, func(i, j int) bool { return districts[i].Name < districts[j].Name })
			g.DistrictBlocks = append(g.DistrictBlocks, DistrictBlock{
				Label: PageData{Lang: lang, cat: rr.cat}.districtsLabel(c.Slug, c.Name),
				Rows:  districts,
			})
		}
		groups = append(groups, g)
	}
	return groups
}
