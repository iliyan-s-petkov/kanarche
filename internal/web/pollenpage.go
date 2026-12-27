package web

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"kanarche.eu/internal/snapshot"
)

const pollenPath = "/pollen"

// PollenPage is the content of /pollen. At most one of Rows and Quiet is set, neither without a forecast for today.
type PollenPage struct {
	Days    []PollenDayHead
	Rows    []PollenCityRow
	Quiet   []PollenCityRow // the links shown instead of the table while every level is low
	Winter  bool
	Season  []struct{ Name, Season, Peak string }
	FAQ     *FAQBlock
	Sources []struct{ Label, URL string }
}

type PollenCityRow struct {
	Slug, Name string
	Cells      []PollenCityCell
}

// PollenCityCell is one city's highest level on one day. Plant is empty when the level is low.
type PollenCityCell struct {
	Has                     bool
	Level, LevelText, Plant string
}

// pollenCities is the big cities' forecast from today on, in bigCities order.
type pollenCities struct {
	metas []snapshot.AreaMeta
	views []*snapshot.PollenView
	// allLow holds only when every city has a low value for every plant and day.
	allLow bool
}

func (rr *Renderer) pollenCityForecasts(snap *snapshot.Snapshot) pollenCities {
	out := pollenCities{allLow: true}
	if snap == nil {
		return out
	}
	today := rr.uvNow().In(rr.sofiaLoc).Format(time.DateOnly)
	for _, slug := range bigCities {
		m, known := snap.KnownSlugs[slug]
		v := snap.Pollen(slug)
		// An old snapshot's first day is not today.
		if !known || !cityLike(m.Kind) || v == nil || v.Days[0] != today {
			out.allLow = false
			continue
		}
		out.metas, out.views = append(out.metas, m), append(out.views, v)
		for i := range v.Days {
			out.allLow = out.allLow && pollenDayLow(v, i)
		}
	}
	return out
}

// pollenDayLow is false when a plant is above low or has no value.
func pollenDayLow(v *snapshot.PollenView, day int) bool {
	for _, sv := range v.Species {
		if d := sv.Days[day]; !d.Has || d.LevelRank > 0 {
			return false
		}
	}
	return true
}

// pollenLastMod is today while the page has the table, which changes daily.
func (rr *Renderer) pollenLastMod(snap *snapshot.Snapshot) string {
	if c := rr.pollenCityForecasts(snap); len(c.metas) > 0 && !c.allLow {
		return rr.uvNow().In(rr.sofiaLoc).Format(time.DateOnly)
	}
	return staticPagesLastMod
}

func (rr *Renderer) handlePollen(w http.ResponseWriter, r *http.Request) {
	data := rr.staticPageData(r, "pollen_page")
	data.setCrumbs("pollen_page.h1")
	data.Pollen = rr.pollenPage(data)
	data.JSONLD = rr.mustJSONLD(encodeJSONLD(data.breadcrumbLD(), faqPageOf(data.Pollen.FAQ)))
	rr.render(w, r, http.StatusOK, "pollen", data)
}

func (rr *Renderer) pollenPage(p PageData) *PollenPage {
	out := &PollenPage{FAQ: &FAQBlock{Heading: p.T("pollen_page.faq.heading")}}
	c := rr.pollenCityForecasts(rr.holder.Load())
	for i, m := range c.metas {
		row := PollenCityRow{Slug: m.Slug, Name: rr.rowFrom(m, p.Lang).Name}
		for day := range c.views[i].Days {
			row.Cells = append(row.Cells, p.pollenCityCell(c.views[i], day))
		}
		out.Rows = append(out.Rows, row)
	}
	if len(c.metas) > 0 {
		for i, d := range c.views[0].Days {
			out.Days = append(out.Days, PollenDayHead{Date: d, Label: pollenDayLabel(p.T, i, d)})
		}
	}
	if c.allLow {
		out.Rows, out.Quiet = nil, out.Rows
	}
	switch rr.uvNow().In(rr.sofiaLoc).Month() {
	case time.November, time.December, time.January:
		out.Winter = true
	}
	for i := 1; i <= 4; i++ {
		k := "pollen_page.season." + strconv.Itoa(i)
		out.Season = append(out.Season, struct{ Name, Season, Peak string }{p.T(k + ".name"), p.T(k + ".season"), p.T(k + ".peak")})
	}
	for i := 1; i <= 6; i++ {
		n := strconv.Itoa(i)
		answer := p.T("pollen_page.faq.a" + n)
		// The first question asks for today's level, so it needs data.
		if i == 1 {
			if answer = p.pollenTodayAnswer(c); answer == "" {
				continue
			}
		}
		out.FAQ.Items = append(out.FAQ.Items, newFAQItem(p.T("pollen_page.faq.q"+n), answer))
	}
	out.Sources = []struct{ Label, URL string }{
		{p.T("pollen_page.source.calendar"), "https://allergy-society.bg/pollen-calendar/"},
		{p.T("pollen.info.link_thresholds"), "https://climate-adapt.eea.europa.eu/en/observatory/publications-data/analysis-data/cams-ground-level-pollen-forecast"},
		{p.T("pollen.info.link_chart"), "https://atmosphere.copernicus.eu/charts/packages/cams_air_quality/products/europe-air-quality-forecast-pollens"},
		{p.T("pollen_page.source.openmeteo"), "https://open-meteo.com/en/docs/air-quality-api"},
	}
	return out
}

// pollenCityCell has no value when nothing is above low but a plant is missing.
func (p PageData) pollenCityCell(v *snapshot.PollenView, day int) PollenCityCell {
	s := v.DaySummary(day)
	if s == nil || (s.Species == "" && !pollenDayLow(v, day)) {
		return PollenCityCell{}
	}
	cell := PollenCityCell{Has: true, Level: s.Level, LevelText: p.T("pollen.level." + s.Level)}
	if s.Species != "" {
		cell.Plant = p.T("pollen.species." + s.Species)
	}
	return cell
}

// pollenTodayAnswer names today's highest level in the cities. Ties keep the earlier species.
// Empty when nothing is above low and some city or plant has no value.
func (p PageData) pollenTodayAnswer(c pollenCities) string {
	if len(c.views) == 0 {
		return ""
	}
	best, level, species := 0, "", ""
	for i, sp := range c.views[0].Species {
		for _, v := range c.views {
			if d := v.Species[i].Days[0]; d.LevelRank > best {
				best, level, species = d.LevelRank, d.Level, sp.Name
			}
		}
	}
	if best > 0 {
		return strings.NewReplacer("{level}", p.T("faq.pollen_level."+level), "{species}", p.T("faq.pollen_species."+species)).
			Replace(p.T("pollen_page.faq.a1"))
	}
	for _, v := range c.views {
		if !pollenDayLow(v, 0) {
			return ""
		}
	}
	if len(c.views) < len(bigCities) {
		return ""
	}
	return p.T("pollen_page.faq.a1_low")
}
