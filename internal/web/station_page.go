package web

import (
	"cmp"
	"encoding/json"
	"fmt"
	"html/template"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"kanarche.eu/internal/i18n"
	"kanarche.eu/internal/snapshot"
	"kanarche.eu/internal/store"
	"kanarche.eu/internal/upstream/eea"
)

const (
	stationsPath  = "/stations"
	stationPrefix = "/station/"

	// stationFresh is how old an official value may be and still count as current.
	stationFresh = 13 * time.Hour
	// stationIndexed is how long a station page stays in search results without new data.
	stationIndexed = 30 * 24 * time.Hour

	nearestStationCount = 3
)

// stationGases is the order of the gas rows. stationPageMetrics is every pollutant the page knows.
var (
	stationGases       = []string{"NO2", "O3", "SO2", "C6H6", "CO"}
	stationPageMetrics = append([]string{"P1", "P2"}, stationGases...)
)

// StationPage is the content of /station/{slug}.
type StationPage struct {
	H1, Sub string
	// Lead is the PM value on top, nil for a station that measures none.
	Lead *StationLead
	// Extra is the second PM metric, when both are current.
	Extra, Gases []StationGas
	Note         template.HTML
	MapURL       string

	SensorMap, Metric, Metrics, Labels, Units string

	Near          []StationNear
	SiblingsTitle string
	Siblings      []StationSibling
	Links         []StationLink
	Address       string
	Kind          string
	Measures      string
}

// StationLead is the main value. Name is empty when the station has no known PM metric.
type StationLead struct {
	Colour, Band, Name, Value string
	Unit, Scale, Day, Norms   template.HTML
	DayTag                    string
	// Time is the last measurement of a metric without a current value.
	Time template.HTML
}

// StationGas is one metric row: its value, its place on the index scale and its last 24 hours.
type StationGas struct {
	Name, Value, Band, Colour string
	Unit, Scale, Spark, Time  template.HTML
	// Plain marks a metric without index bands.
	Plain bool
	// Note says that such a metric has no index class.
	Note string
}

type StationNear struct{ URL, Name, Value, Distance string }

// StationSibling is a row of the stations table. URL is empty for the station of the page itself.
type StationSibling struct{ URL, Name, Type, Distance string }

type StationLink struct{ URL, Text string }

// StationGroup is one city of the /stations page.
type StationGroup struct {
	Name     string
	Stations []StationSibling
}

// StationsPage is the content of /stations.
type StationsPage struct {
	Intro  string
	Groups []StationGroup
}

func stationShort(info eea.StationInfo, lang string) string {
	if lang == i18n.DefaultLang {
		return info.ShortBG
	}
	return info.ShortEN
}

// stationPlace is the town a station stands in, empty for one outside any town.
func (rr *Renderer) stationPlace(info eea.StationInfo, snap *snapshot.Snapshot, lang string) string {
	if info.City != "" && snap != nil {
		if m, ok := snap.KnownSlugs[info.City]; ok {
			return rr.rowFrom(m, lang).Name
		}
	}
	if lang == i18n.DefaultLang {
		return info.PlaceBG
	}
	return info.PlaceEN
}

// stationTypeKey is the catalogue suffix of the station's type. The source text carries extra words, so only its start counts.
func stationTypeKey(info eea.StationInfo) string {
	kind := "background"
	switch {
	case strings.HasPrefix(info.Area, "транспортна"):
		kind = "traffic"
	case strings.HasPrefix(info.Area, "промишлен"):
		kind = "industrial"
	}
	switch {
	case strings.HasPrefix(info.Type, "извънградска"):
		return "suburban_" + kind
	case strings.HasPrefix(info.Type, "отдалечена"):
		return "remote_" + kind
	}
	return "urban_" + kind
}

func lowerFirst(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	return string(unicode.ToLower(r)) + s[n:]
}

// stationText fills a copy template. A station named like its city, or without one, uses the ".no_city" variant.
func (p PageData) stationText(key, name, city string, pairs ...string) string {
	if city == "" || city == name {
		key += ".no_city"
	}
	return p.placeText(key, city, append(pairs, "{station}", name)...)
}

// placeText fills {city} and the preposition before it.
func (p PageData) placeText(key, city string, pairs ...string) string {
	in := "station.in"
	if startsWithVav(city) {
		in = "station.in_vav"
	}
	return strings.NewReplacer(append(pairs, "{in}", p.T(in), "{city}", city)...).Replace(p.T(key))
}

// stationIndexable says whether the station had data in the last 30 days. The page and the sitemap share it.
func stationIndexable(snap *snapshot.Snapshot, code string) bool {
	last := snap.StationReadings[code].LastReading
	return !last.IsZero() && snap.GeneratedAt.Sub(last) <= stationIndexed
}

// stationSitemapEntries lists the indexable stations with the day of their last measurement.
func stationSitemapEntries(snap *snapshot.Snapshot) (paths, days []string) {
	if snap == nil {
		return nil, nil
	}
	for _, code := range eea.StationCodes() {
		if info, ok := eea.LookupStationInfo(code); ok && stationIndexable(snap, code) {
			paths = append(paths, stationPrefix+info.Slug)
			days = append(days, snap.StationReadings[code].LastReading.UTC().Format("2006-01-02"))
		}
	}
	return paths, days
}

func (rr *Renderer) handleStation(w http.ResponseWriter, r *http.Request) {
	snap := rr.holder.Load()
	if snap == nil {
		rr.RenderError(w, r, http.StatusServiceUnavailable, "unavailable")
		return
	}
	info, ok := eea.StationBySlug(r.PathValue("slug"))
	if !ok {
		rr.RenderError(w, r, http.StatusNotFound, "not_found")
		return
	}
	lang, path := rr.cat.LangFromPath(r.URL.Path)
	data := rr.newPageData(lang, path, snap.GeneratedAt)
	name, city := stationShort(info, lang), rr.stationPlace(info, snap, lang)

	data.NoIndex = !stationIndexable(snap, info.Code)
	data.Title = composeTitle(data.stationText("station.title", name, city), data.T("seo.title_brand"))
	data.Description = data.stationDescription(name, city, snap.StationReadings[info.Code])
	data.Station = rr.stationPage(data, snap, info, name, city)
	data.Crumbs = []Crumb{
		{Name: data.T("area.breadcrumb.home"), URL: data.Path("/")},
		{Name: data.T("nav.stations"), URL: data.Path(stationsPath)},
		{Name: name, URL: data.Path(path), Current: true},
	}
	nodes := []interface{ ldNode() }{data.breadcrumbLD()}
	if at, ok := snap.Stations[info.Code]; ok {
		if place, err := rr.stationPlaceLD(data, snap, info, at); err == nil {
			nodes = append(nodes, place)
		}
	}
	data.JSONLD = rr.mustJSONLD(encodeJSONLD(nodes...))
	rr.render(w, r, http.StatusOK, "station", data)
}

func (rr *Renderer) stationPlaceLD(p PageData, snap *snapshot.Snapshot, info eea.StationInfo, at snapshot.OfficialStation) (ldPlace, error) {
	geo, err := json.Marshal(ldGeoCoordinates{Type: "GeoCoordinates", Latitude: at.Lat, Longitude: at.Lon})
	if err != nil {
		return ldPlace{}, err
	}
	in := &ldPlace{Type: "Country", Name: p.T("seo.dataset.place")}
	if m, ok := snap.KnownSlugs[info.City]; ok {
		in = &ldPlace{Type: "Place", Name: rr.areaCrumbName(rr.rowFrom(m, p.Lang), p.Lang), URL: p.BaseURL + p.Path("/area/"+m.Slug), ContainedInPlace: in}
	}
	return ldPlace{Type: "Place", Name: p.Station.H1, URL: p.BaseURL + p.Path(stationPrefix+info.Slug), Geo: geo, ContainedInPlace: in}, nil
}

// currentValue is the metric's value while it is fresh and its device is not faulty.
func (p PageData) currentValue(r snapshot.StationReading, metric string) (float64, bool) {
	v, ok := r.Values[metric]
	return v, ok && !r.Faulty[metric] && p.Now.Sub(r.Times[metric]) <= stationFresh
}

func (p PageData) sofiaTime(t time.Time) time.Time {
	if p.sofiaLoc == nil {
		return t.UTC()
	}
	return t.In(p.sofiaLoc)
}

func (p PageData) stationDescription(name, city string, r snapshot.StationReading) string {
	v, ok := p.currentValue(r, "P1")
	if !ok {
		return p.stationText("station.desc.static", name, city)
	}
	at := p.sofiaTime(r.Times["P1"])
	return p.stationText("station.desc.live", name, city, "{value}", formatValue(v, p.Lang),
		"{date}", at.Format(p.T("station.desc.date_layout")), "{time}", at.Format("15:04"))
}

// timeSentence puts a <time> into a sentence. The Bulgarian time ends in a full stop, so the sentence drops its own.
func (p PageData) timeSentence(key string, t time.Time) string {
	layout := p.sofiaLayout(t)
	s := strings.ReplaceAll(htmlEscape(p.T(key)), "{time}", timeTag(t, layout))
	if strings.HasSuffix(layout, ".") && strings.HasSuffix(s, "</time>.") {
		s = strings.TrimSuffix(s, ".")
	}
	return s
}

func (rr *Renderer) stationPage(p PageData, snap *snapshot.Snapshot, info eea.StationInfo, name, city string) *StationPage {
	r := snap.StationReadings[info.Code]
	typeKey := stationTypeKey(info)
	out := &StationPage{
		H1:   p.stationText("station.h1", name, city),
		Sub:  strings.NewReplacer("{type}", p.T("station.type."+typeKey), "{code}", info.Code).Replace(p.T("station.sub")),
		Kind: p.T("station.type."+typeKey) + ".",
	}
	// The suburban type has no approved explanation.
	if key := "station.explain." + typeKey; rr.cat.Has(p.Lang, key) {
		out.Kind += " " + p.T(key)
	}
	if p.Lang == i18n.DefaultLang {
		out.Address = info.Address
	}

	p.stationValues(out, r)
	p.stationChart(out, r)

	first := cmp.Or(out.Metric, "P1")
	if id := r.Last[first].SensorID; id > 0 {
		if _, ok := snap.SensorLocations[id]; ok {
			out.MapURL = p.Path("/") + "#sensor=" + strconv.FormatInt(id, 10)
		}
	}
	for _, n := range r.Near {
		id := strconv.FormatInt(n.SensorID, 10)
		out.Near = append(out.Near, StationNear{URL: p.Path("/") + "#sensor=" + id,
			Name: strings.ReplaceAll(p.T("station.sensor_link"), "{id}", id), Value: formatValue(n.P1, p.Lang), Distance: p.kmText(n.Km)})
	}
	rr.stationSiblings(p, out, snap, info, city)
	rr.stationLinks(p, out, snap, info, city)
	return out
}

func (p PageData) kmText(km float64) string {
	return strings.ReplaceAll(p.T("chart.compare.km"), "{n}", formatValue(km, p.Lang))
}

// stationValues fills the panels with the current values.
func (p PageData) stationValues(out *StationPage, r snapshot.StationReading) {
	measured := func(m string) bool {
		_, seen := r.Last[m]
		_, has := r.Values[m]
		return seen || has
	}
	lead, fresh := "", false
	for _, m := range []string{"P1", "P2"} {
		_, ok := p.currentValue(r, m)
		if measured(m) && (lead == "" || ok && !fresh) {
			lead, fresh = m, ok
		}
	}

	// The note under the values names one hour: that of the lead metric, or the newest gas.
	var noteAt time.Time
	if fresh {
		noteAt = r.Times[lead]
	}
	anyGas := false
	for _, m := range stationGases {
		anyGas = anyGas || measured(m)
		if _, ok := p.currentValue(r, m); ok && !fresh && r.Times[m].After(noteAt) {
			noteAt = r.Times[m]
		}
	}
	if noteAt.IsZero() {
		note := htmlEscape(p.T("station.no_data"))
		if !r.LastReading.IsZero() {
			note = p.timeSentence("station.last_measured", r.LastReading) + " " + note
		}
		out.Note = template.HTML(note)
	} else {
		out.Note = template.HTML(p.timeSentence("station.hour", noteAt) + " " + htmlEscape(p.T("station.lag")))
	}

	for _, m := range stationGases {
		if measured(m) {
			out.Gases = append(out.Gases, p.stationRow(r, m, noteAt))
		}
	}
	if lead == "" {
		if !anyGas {
			out.Lead = &StationLead{}
		}
		return
	}
	out.Lead = p.stationLead(r, lead)
	if last := r.Last[lead].Time; !fresh && !noteAt.IsZero() && !r.Faulty[lead] && !last.IsZero() {
		out.Lead.Time = template.HTML(p.timeSentence("station.last_measured", last))
	}
	if other := map[string]string{"P1": "P2", "P2": "P1"}[lead]; fresh && measured(other) {
		if _, ok := p.currentValue(r, other); ok {
			out.Extra = []StationGas{p.stationRow(r, other, noteAt)}
			out.Lead.Norms += p.normHTML(r, other)
		}
	}
}

func (p PageData) stationLead(r snapshot.StationReading, metric string) *StationLead {
	l := &StationLead{Name: p.T("metric." + metric)}
	v, ok := p.currentValue(r, metric)
	if !ok {
		return l
	}
	l.Value, l.Unit = formatValue(v, p.Lang), p.UnitHTML(metric)
	l.Colour, l.Band = bandColour(metric, v), p.T("band."+bandLabel(metric, v))
	l.Scale = p.scaleHTML(metric, v, true)
	if pts := lastDay(r.Hours[metric]); len(pts) > 0 {
		end := pts[len(pts)-1].Time
		l.Day = p.dayChart(metric, pts, end, p.sofiaTime(end).Format("15:04"), p.dayAlt(metric, pts))
		l.DayTag = p.T("metric."+metric) + ", " + p.T("unit."+metric)
	}
	l.Norms = p.normHTML(r, metric)
	return l
}

// stationRow is one metric with its small scale and line. A value from another hour than the note's carries its own time.
func (p PageData) stationRow(r snapshot.StationReading, metric string, noteAt time.Time) StationGas {
	row := StationGas{Name: p.T("metric." + metric), Plain: len(eaqiBands(metric)) == 0}
	v, ok := p.currentValue(r, metric)
	if !ok {
		row.Value = p.T("panel.no_value")
		if last := r.Last[metric].Time; !last.IsZero() && !noteAt.IsZero() && !r.Faulty[metric] {
			row.Time = template.HTML(p.timeSentence("station.last_measured", last))
		}
		return row
	}
	row.Value, row.Unit = formatValue(v, p.Lang), p.UnitHTML(metric)
	if row.Plain {
		row.Note = p.T("area.no_index_class")
	}
	if !r.Times[metric].Equal(noteAt) {
		row.Time = template.HTML(p.timeSentence("station.last_measured", r.Times[metric]))
	}
	if !row.Plain {
		row.Scale = template.HTML(p.scaleBar(metric, v, true))
		row.Band, row.Colour = p.T("band."+bandLabel(metric, v)), bandColour(metric, v)
	}
	row.Spark = p.sparkSVG(metric, lastDay(r.Hours[metric]))
	return row
}

// lastDay is the 24 hours that end with the newest point.
func lastDay(pts []store.Point) []store.Point {
	if len(pts) == 0 {
		return nil
	}
	from := pts[len(pts)-1].Time.Add(-24 * time.Hour)
	i, _ := slices.BinarySearchFunc(pts, from, func(pt store.Point, t time.Time) int {
		if pt.Time.After(t) {
			return 1
		}
		return -1
	})
	return pts[i:]
}

// dayAlt says in words what a 24 hour line shows.
func (p PageData) dayAlt(metric string, pts []store.Point) string {
	low, high := pts[0].Value, pts[0].Value
	for _, pt := range pts {
		low, high = min(low, pt.Value), max(high, pt.Value)
	}
	unit := " " + p.SpokenUnit(metric)
	return strings.NewReplacer("{metric}", p.T("metric."+metric), "{period}", p.T("period.24h"),
		"{latest}", formatValue(pts[len(pts)-1].Value, p.Lang)+unit, "{min}", formatValue(low, p.Lang)+unit, "{max}", formatValue(high, p.Lang)+unit,
	).Replace(p.T("chart.text.summary"))
}

// sparkSVG is the small 24 hour line beside a row. It has no numbers, so its text alternative carries them.
func (p PageData) sparkSVG(metric string, pts []store.Point) template.HTML {
	if len(pts) < 2 {
		return ""
	}
	top := 0.0
	for _, pt := range pts {
		top = max(top, pt.Value)
	}
	if top <= 0 {
		top = 1
	}
	end := pts[len(pts)-1].Time
	x := func(t time.Time) float64 { return 3 + 90*(1-end.Sub(t).Hours()/24) }
	y := func(v float64) float64 { return 25 - clamp(v/top, 0, 1)*20 }
	last := pts[len(pts)-1]
	return template.HTML(fmt.Sprintf(`<svg class="aq-mini" viewBox="0 0 96 28" width="96" height="28" role="img" aria-label="%s"><path class="aq-axis" d="M3 25H93"/><path class="aq-line" d="%s"/><circle class="aq-now-pt" cx="%.1f" cy="%.1f" r="3"/></svg>`,
		htmlEscape(p.dayAlt(metric, pts)), dayLine(pts, x, y), x(last.Time), y(last.Value)))
}

// normHTML is the 24 hour mean of a PM metric against the WHO guideline and the EU limit from 2030.
func (p PageData) normHTML(r snapshot.StationReading, metric string) template.HTML {
	mean, ok := r.Day24Mean[metric]
	if !ok {
		return ""
	}
	who, eu := float64(whoDay10), float64(euDay10)
	if metric == "P2" {
		who, eu = float64(whoDay25), float64(euDay25)
	}
	const left, width = 4.0, 332.0
	top := max(max(who, eu)*1.25, mean)
	pos := func(v float64) float64 { return left + clamp(v/top, 0, 1)*width }

	name, value := p.T("metric."+metric), formatValue(mean, p.Lang)
	fill := strings.NewReplacer("{value}", value, "{metric}", name, "{limit}", edgeText(who))
	text := htmlEscape(fill.Replace(p.T("station.mean24")) + " " + fill.Replace(p.T("station.who")))

	var b strings.Builder
	fmt.Fprintf(&b, `<div class="aq-norm"><p class="aq-norm__name">%s <b>%s</b> <span class="aq-row__unit">%s</span></p>`, htmlEscape(name), value, p.unitMarkup(metric))
	fmt.Fprintf(&b, `<svg class="aq-norm__svg" viewBox="0 0 340 46" role="img" aria-label="%s"><rect class="aq-track" x="4" y="24" width="332" height="10" rx="2"/><rect class="aq-fill" x="4" y="24" width="%.1f" height="10" rx="2"/>`,
		text, max(0, pos(mean)-left))
	limit := func(v float64, key string) {
		fmt.Fprintf(&b, `<path class="aq-limit" d="M%.1f 18V40"/><text class="aq-tick" x="%.1f" y="12" text-anchor="middle">%s %s</text>`,
			pos(v), pos(v), htmlEscape(p.T(key)), edgeText(v))
	}
	if who == eu {
		limit(who, "area.norms.both")
	} else {
		limit(who, "area.norms.who")
		limit(eu, "area.norms.eu")
	}
	b.WriteString(`</svg><p class="aq-small">` + text + `</p></div>`)
	return template.HTML(b.String())
}

// stationChart lists the metrics the chart can draw, each from its own device, the one shown on top first.
func (p PageData) stationChart(out *StationPage, r snapshot.StationReading) {
	ids := map[string]int64{}
	var metrics, labels, units, names []string
	for _, m := range stationPageMetrics {
		id := r.Last[m].SensorID
		if id <= 0 {
			continue
		}
		ids[m] = id
		name := p.T("metric." + m)
		metrics, labels, units = append(metrics, m), append(labels, name), append(units, p.T("unit."+m))
		if m != "P1" && m != "P2" {
			name = lowerFirst(name)
		}
		names = append(names, name)
	}
	if len(metrics) == 0 {
		return
	}
	raw, err := json.Marshal(ids)
	if err != nil {
		return
	}
	out.SensorMap, out.Metric = string(raw), metrics[0]
	out.Metrics, out.Labels, out.Units = strings.Join(metrics, ","), strings.Join(labels, ","), strings.Join(units, ",")
	out.Measures = strings.Join(names, ", ")
}

// stationSiblings lists the city's stations, this one first. The only station of a city lists the nearest ones instead.
func (rr *Renderer) stationSiblings(p PageData, out *StationPage, snap *snapshot.Snapshot, info eea.StationInfo, city string) {
	type row struct {
		StationSibling
		km      float64
		located bool
		code    string
	}
	here, located := snap.Stations[info.Code]
	var inCity, all []row
	for _, code := range eea.StationCodes() {
		s, ok := eea.LookupStationInfo(code)
		if !ok || code == info.Code {
			continue
		}
		e := row{StationSibling: rr.stationItem(p, s), code: code}
		if at, ok := snap.Stations[code]; ok && located {
			e.km, e.located = haversineKM(here.Lat, here.Lon, at.Lat, at.Lon), true
			e.Distance = p.kmText(e.km)
		}
		if info.City != "" && s.City == info.City {
			inCity = append(inCity, e)
			continue
		}
		if e.located {
			// Outside its own city a station's name needs the city.
			if place := rr.stationPlace(s, snap, p.Lang); place != "" && place != e.Name {
				e.Name += ", " + place
			}
			all = append(all, e)
		}
	}
	byDistance := func(a, b row) int {
		if a.located != b.located {
			if a.located {
				return -1
			}
			return 1
		}
		return cmp.Or(cmp.Compare(a.km, b.km), cmp.Compare(a.code, b.code))
	}
	rows := inCity
	if len(inCity) > 0 {
		self := rr.stationItem(p, info)
		self.URL, self.Distance = "", p.T("station.this")
		out.SiblingsTitle, out.Siblings = p.placeText("station.siblings", city), []StationSibling{self}
		slices.SortFunc(rows, byDistance)
	} else if len(all) > 0 {
		out.SiblingsTitle = p.T("station.nearest")
		slices.SortFunc(all, byDistance)
		rows = all[:min(len(all), nearestStationCount)]
	}
	for _, e := range rows {
		out.Siblings = append(out.Siblings, e.StationSibling)
	}
}

func (rr *Renderer) stationItem(p PageData, info eea.StationInfo) StationSibling {
	return StationSibling{URL: p.Path(stationPrefix + info.Slug), Name: stationShort(info, p.Lang), Type: lowerFirst(p.T("station.type." + stationTypeKey(info)))}
}

func (rr *Renderer) stationLinks(p PageData, out *StationPage, snap *snapshot.Snapshot, info eea.StationInfo, city string) {
	district := ""
	for slug, m := range snap.KnownSlugs {
		if m.Kind == "neighbourhood" && slices.Contains(m.Stations, info.Code) && (district == "" || slug < district) {
			district = slug
		}
	}
	if m, ok := snap.KnownSlugs[district]; ok {
		out.Links = append(out.Links, StationLink{p.Path("/area/" + m.Slug),
			strings.ReplaceAll(p.T("station.district_link"), "{district}", rr.rowFrom(m, p.Lang).Name)})
	}
	if _, ok := snap.KnownSlugs[info.City]; ok {
		out.Links = append(out.Links, StationLink{p.Path("/area/" + info.City), p.placeText("station.city_link", city)})
	}
	out.Links = append(out.Links, StationLink{p.Path(stationsPath), p.T("station.all")})
}

func (rr *Renderer) handleStations(w http.ResponseWriter, r *http.Request) {
	snap := rr.holder.Load()
	if snap == nil {
		rr.RenderError(w, r, http.StatusServiceUnavailable, "unavailable")
		return
	}
	lang, path := rr.cat.LangFromPath(r.URL.Path)
	data := rr.newPageData(lang, path, snap.GeneratedAt)
	data.Title = composeTitle(data.T("stations.title"), data.T("seo.title_brand"))
	data.Stations = &StationsPage{Intro: stationsIntro(data), Groups: rr.stationGroups(data, snap)}
	data.Description = data.Stations.Intro
	data.Crumbs = []Crumb{
		{Name: data.T("area.breadcrumb.home"), URL: data.Path("/")},
		{Name: data.T("nav.stations"), URL: data.Path(stationsPath), Current: true},
	}
	data.JSONLD = rr.mustJSONLD(encodeJSONLD(data.breadcrumbLD()))
	rr.render(w, r, http.StatusOK, "stations", data)
}

func stationsIntro(p PageData) string {
	return strings.ReplaceAll(p.T("stations.intro"), "{n}", strconv.Itoa(len(eea.StationCodes())))
}

// stationGroups lists every station by city: Sofia first, then by number of stations, then by name.
// Stations outside any town come last.
func (rr *Renderer) stationGroups(p PageData, snap *snapshot.Snapshot) []StationGroup {
	byPlace := map[string][]StationSibling{}
	capital := ""
	for _, code := range eea.StationCodes() {
		info, ok := eea.LookupStationInfo(code)
		if !ok {
			continue
		}
		place := rr.stationPlace(info, snap, p.Lang)
		if info.City == "sofia" {
			capital = place
		}
		byPlace[place] = append(byPlace[place], rr.stationItem(p, info))
	}
	var groups []StationGroup
	for place, list := range byPlace {
		slices.SortFunc(list, func(a, b StationSibling) int { return cmp.Compare(a.Name, b.Name) })
		groups = append(groups, StationGroup{Name: place, Stations: list})
	}
	rank := func(g StationGroup) int {
		switch g.Name {
		case "":
			return 1
		case capital:
			return -1
		}
		return 0
	}
	slices.SortFunc(groups, func(a, b StationGroup) int {
		return cmp.Or(cmp.Compare(rank(a), rank(b)), cmp.Compare(len(b.Stations), len(a.Stations)), cmp.Compare(a.Name, b.Name))
	})
	for i := range groups {
		if groups[i].Name == "" {
			groups[i].Name = p.T("stations.other")
		}
	}
	return groups
}
