package web

import (
	"html/template"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"kanarche.eu/internal/snapshot"
)

const rankingPath = "/ranking"

// RankingRow is one city of the weekly ranking.
type RankingRow struct {
	Pos                        int
	Slug, Name, Mean, DaysOver string
	// Change is empty without a previous week.
	Change string
	Spark  template.HTML
}

// Ranking is the content of /ranking.
type Ranking struct {
	Intro string
	Rows  []RankingRow
	// LeftOut is the sentence naming the cities without enough days, empty when there are none.
	LeftOut string
}

// rankingWeek returns the first day of the ranked week, false while no city has one.
func rankingWeek(snap *snapshot.Snapshot) (time.Time, bool) {
	if snap != nil {
		for _, m := range snap.KnownSlugs {
			if cityLike(m.Kind) && m.Week != nil {
				return m.Week.First, true
			}
		}
	}
	return time.Time{}, false
}

func (rr *Renderer) handleRanking(w http.ResponseWriter, r *http.Request) {
	snap := rr.holder.Load()
	first, ok := rankingWeek(snap)
	if !ok {
		rr.RenderError(w, r, http.StatusServiceUnavailable, "unavailable")
		return
	}
	lang, path := rr.cat.LangFromPath(r.URL.Path)
	data := rr.newPageData(lang, path, snap.GeneratedAt)
	data.Title = composeTitle(data.T("seo.ranking.title"), data.T("seo.title_brand"))
	data.Description = data.T("seo.ranking.description")
	data.Ranking = rr.ranking(data, snap, first)
	data.Crumbs = []Crumb{
		{Name: data.T("area.breadcrumb.home"), URL: data.Path("/")},
		{Name: data.T("ranking.h1"), URL: data.Path(rankingPath), Current: true},
	}
	data.JSONLD = rr.mustJSONLD(encodeJSONLD(data.breadcrumbLD()))
	rr.render(w, r, http.StatusOK, "ranking", data)
}

func (rr *Renderer) ranking(p PageData, snap *snapshot.Snapshot, first time.Time) *Ranking {
	type city struct {
		slug, name string
		week       *snapshot.Week
	}
	var cities []city
	var leftOut []string
	// The scale always reaches the guideline line.
	top := float64(snapshot.WHODayPM25)
	for _, m := range snap.KnownSlugs {
		if !cityLike(m.Kind) {
			continue
		}
		name := rr.rowFrom(m, p.Lang).Name
		if m.Week == nil {
			leftOut = append(leftOut, name)
			continue
		}
		cities = append(cities, city{m.Slug, name, m.Week})
		for _, v := range m.Week.Daily {
			top = math.Max(top, v)
		}
	}
	sort.Slice(cities, func(i, j int) bool {
		if cities[i].week.Mean != cities[j].week.Mean {
			return cities[i].week.Mean > cities[j].week.Mean
		}
		return cities[i].name < cities[j].name
	})
	sort.Strings(leftOut)

	from, to := p.rankingDates(first)
	out := &Ranking{Intro: strings.NewReplacer("{from}", from, "{to}", to).Replace(p.T("ranking.intro"))}
	for i, c := range cities {
		row := RankingRow{
			Pos:  i + 1,
			Slug: c.slug, Name: c.name, Mean: formatValue(c.week.Mean, p.Lang), Spark: p.rankingSpark(c.week, top),
			DaysOver: strings.NewReplacer("{n}", strconv.Itoa(c.week.DaysOver), "{total}", strconv.Itoa(c.week.Days)).Replace(p.T("ranking.days")),
		}
		if c.week.HasPrev {
			row.Change = signedValue(c.week.Mean-c.week.PrevMean, p.Lang)
		}
		out.Rows = append(out.Rows, row)
	}
	if len(leftOut) > 0 {
		key := "ranking.left_out"
		if len(leftOut) == 1 {
			key = "ranking.left_out_one"
		}
		out.LeftOut = strings.ReplaceAll(p.T(key), "{list}", strings.Join(leftOut, ", "))
	}
	return out
}

// signedValue is formatValue with a leading + or −, and no sign when the value prints as zero.
func signedValue(v float64, lang string) string {
	s := formatValue(math.Abs(v), lang)
	switch {
	case s == formatValue(0, lang):
		return s
	case v < 0:
		return "−" + s
	}
	return "+" + s
}

// rankingDates formats the week's ends. The first date drops the month and year it shares with the last.
func (p PageData) rankingDates(first time.Time) (from, to string) {
	last := first.AddDate(0, 0, 6)
	from = p.longDate(first)
	if first.Year() == last.Year() {
		from = strconv.Itoa(first.Day())
		if first.Month() != last.Month() {
			from += " " + p.monthName(first.Month())
		}
	}
	return from, p.longDate(last)
}

// rankingSpark draws the 7 days as a line on the scale 0 to top. A day without data breaks the line.
func (p PageData) rankingSpark(w *snapshot.Week, top float64) template.HTML {
	const base, height, step = 31, 26, 20
	coord := func(f float64) string { return strconv.FormatFloat(f, 'f', 1, 64) }
	y := func(v float64) string { return coord(base - v/top*height) }
	var path strings.Builder
	var labels [7]string
	var endX, endY string
	for i, v := range w.Daily {
		if !w.Has[i] {
			labels[i] = p.T("ranking.no_data")
			continue
		}
		labels[i] = formatValue(v, p.Lang)
		endX, endY = strconv.Itoa(4+i*step), y(v)
		if i > 0 && w.Has[i-1] {
			path.WriteString("L" + endX + " " + endY)
		} else {
			// h0 makes the round cap show a day that has no neighbour.
			path.WriteString("M" + endX + " " + endY + "h0")
		}
	}
	who := y(snapshot.WHODayPM25)
	return template.HTML(`<svg class="ranking-spark" viewBox="0 0 132 36" width="132" height="36" role="img" aria-label="` +
		htmlEscape(strings.Join(labels[:], "; ")+" "+p.T("unit.P2")) + `">` +
		`<path class="ranking-who" d="M4 ` + who + `H124"/>` +
		`<path class="ranking-line" d="` + path.String() + `"/>` +
		`<circle class="ranking-dot" cx="` + endX + `" cy="` + endY + `" r="4"/></svg>`)
}

// TrendHTML is the row's label. The word carries the meaning and the arrow is hidden from screen readers.
func (p PageData) TrendHTML(row AreaRow) template.HTML {
	icon := map[string]string{snapshot.TrendBetter: "↓", snapshot.TrendStable: "=", snapshot.TrendWorse: "↑"}[row.Trend]
	if icon == "" {
		return template.HTML(`<span class="trend nodata">` + htmlEscape(p.T("ranking.no_data")) + `</span>`)
	}
	return template.HTML(`<span class="trend trend--` + row.Trend + `"><span class="trend__icon" aria-hidden="true">` + icon + `</span>` +
		htmlEscape(p.T("areas.trend."+row.Trend)) + `</span>`)
}

// TrendSort is the row's key in the trend column: worse 1, stable 0, better -1, empty without a trend.
func (r AreaRow) TrendSort() string {
	return map[string]string{snapshot.TrendWorse: "1", snapshot.TrendStable: "0", snapshot.TrendBetter: "-1"}[r.Trend]
}
