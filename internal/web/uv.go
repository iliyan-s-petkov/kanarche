package web

import (
	"html/template"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"kanarche.eu/internal/snapshot"
	"kanarche.eu/internal/uv"
)

const uvPath = "/uv"

// bigCities are the rows of /uv and /pollen.
var bigCities = []string{"sofia", "plovdiv", "varna", "burgas", "ruse", "stara-zagora", "pleven", "blagoevgrad"}

// The WHO scale colours, the same in both themes. SVG fill attributes, because the CSP forbids inline styles.
var uvColours = [5]string{"#3f9b2f", "#e8c200", "#f07818", "#d3232f", "#7a52c7"}

// WHO gives three pieces of advice over the five levels.
var uvAdvice = [5]string{"uv.advice.low", "uv.advice.mid", "uv.advice.mid", "uv.advice.high", "uv.advice.high"}

var uvSourceURLs = [3]string{
	"https://www.who.int/news-room/questions-and-answers/item/radiation-the-ultraviolet-(uv)-index",
	"https://www.who.int/news-room/fact-sheets/detail/ultraviolet-radiation",
	"https://www.who.int/news-room/questions-and-answers/item/radiation-protecting-against-skin-cancer",
}

// UVBlock is the area page's UV section.
type UVBlock struct {
	Swatch, Peak    template.HTML
	Now, Advice     string
	Today, Tomorrow template.HTML // Tomorrow is empty while its forecast is incomplete.
}

// UVRow is one city of the /uv table.
type UVRow struct {
	Slug, Name, Level, Hour string
	Value                   int
	Swatch                  template.HTML
}

// UVScale is one level of the scale table.
type UVScale struct {
	Range, Level, Advice string
	Swatch               template.HTML
}

// UVPage is the content of /uv.
type UVPage struct {
	Rows    []UVRow // empty without data, which drops the table
	Scale   []UVScale
	Factors []struct{ Name, Text string }
	FAQ     *FAQBlock
	Sources []struct{ Label, URL string }
}

// SetUV gives the pages their forecast. Without it they carry no values.
func (rr *Renderer) SetUV(c *uv.Cache) { rr.uv = c }

func uvRound(v float64) int { return int(math.Round(v)) }

func uvSwatch(level int) template.HTML {
	return template.HTML(`<svg class="uv-sw" viewBox="0 0 12 12" width="12" height="12" aria-hidden="true"><rect width="12" height="12" rx="3" fill="` +
		uvColours[level] + `"/></svg>`)
}

func (p PageData) uvLevel(level int) string { return p.T("uv.level." + strconv.Itoa(level)) }

// uvText fills the {n} and {level} of a sentence.
func (p PageData) uvText(key string, v float64) string {
	return strings.NewReplacer("{n}", strconv.Itoa(uvRound(v)), "{level}", p.uvLevel(uv.Level(v))).Replace(p.T(key))
}

func (rr *Renderer) uvBlock(p PageData, slug string) *UVBlock {
	now := rr.uvNow()
	f, ok := rr.uv.Forecast(slug, now)
	if !ok {
		return nil
	}
	peak := htmlEscape(p.T("uv.block.peak"))
	peak = strings.Replace(peak, "{n}, {level}", "<strong>{n}, {level}</strong>", 1)
	peak = strings.NewReplacer("{n}", strconv.Itoa(uvRound(f.Today.Peak)), "{level}", htmlEscape(p.uvLevel(uv.Level(f.Today.Peak))),
		"{h}", strconv.Itoa(f.Today.PeakHour)).Replace(peak)
	b := &UVBlock{
		Swatch: uvSwatch(uv.Level(f.Today.Peak)),
		Peak:   template.HTML(peak),
		Now:    p.uvText("uv.block.now", f.Now),
		Advice: p.T(uvAdvice[uv.Level(f.Today.Peak)]),
		Today:  p.uvChart(f.Today, now.In(rr.sofiaLoc).Hour()),
	}
	if f.Tomorrow != nil {
		b.Tomorrow = p.uvChart(*f.Tomorrow, 0)
	}
	return b
}

// uvChart draws 06:00 to 20:00. The dashed line is value 3, and hours before pastBefore are faded.
func (p PageData) uvChart(day uv.Day, pastBefore int) template.HTML {
	const first, last, base, unit, step = 6, 20, 122, 11, 22
	var values [24]float64
	for _, h := range day.Hours {
		values[h.At.Hour()] = h.Value
	}
	top := first
	for h := first; h <= last; h++ {
		if values[h] > values[top] {
			top = h
		}
	}
	var bars strings.Builder
	labels := make([]string, 0, last-first+1)
	for h := first; h <= last; h++ {
		n := uvRound(values[h])
		labels = append(labels, strconv.Itoa(h)+": "+strconv.Itoa(n))
		x := 5 + (h-first)*step
		y := base - values[h]*unit
		if values[h] > 0 {
			class := ""
			if h < pastBefore {
				class = ` class="past"`
			}
			level := uv.Level(values[h])
			bars.WriteString(`<rect` + class + ` x="` + strconv.Itoa(x) + `" y="` + strconv.FormatFloat(y, 'f', 1, 64) +
				`" width="20" height="` + strconv.FormatFloat(values[h]*unit, 'f', 1, 64) + `" rx="3" fill="` + uvColours[level] + `"><title>` +
				strconv.Itoa(h) + ":00, " + strconv.Itoa(n) + ", " + htmlEscape(p.uvLevel(level)) + `</title></rect>`)
		}
		mid := strconv.Itoa(x + 10)
		if h == top {
			bars.WriteString(`<text class="v" x="` + mid + `" y="` + strconv.FormatFloat(y-5, 'f', 1, 64) + `" text-anchor="middle">` + strconv.Itoa(n) + `</text>`)
		}
		if (h-first)%3 == 0 {
			bars.WriteString(`<text x="` + mid + `" y="138" text-anchor="middle">` + strconv.Itoa(h) + `</text>`)
		}
	}
	return template.HTML(`<svg viewBox="0 0 340 142" role="img" aria-label="` + strings.Join(labels, ", ") + `"><path class="b" d="M4 122H336"/>` +
		bars.String() + `<path class="g" d="M4 89H336"/></svg>`)
}

// uvCityForecasts returns the big cities that have data now, in bigCities order.
func (rr *Renderer) uvCityForecasts(snap *snapshot.Snapshot) (metas []snapshot.AreaMeta, days []uv.Day) {
	if snap == nil {
		return nil, nil
	}
	now := rr.uvNow()
	for _, slug := range bigCities {
		m, known := snap.KnownSlugs[slug]
		if !known || !cityLike(m.Kind) {
			continue
		}
		if f, ok := rr.uv.Forecast(slug, now); ok {
			metas, days = append(metas, m), append(days, f.Today)
		}
	}
	return metas, days
}

// uvLastMod is today while the page has values, which change daily.
func (rr *Renderer) uvLastMod(snap *snapshot.Snapshot) string {
	if metas, _ := rr.uvCityForecasts(snap); len(metas) > 0 {
		return rr.uvNow().In(rr.sofiaLoc).Format(time.DateOnly)
	}
	return staticPagesLastMod
}

func (rr *Renderer) handleUV(w http.ResponseWriter, r *http.Request) {
	data := rr.staticPageData(r, "uv")
	data.setCrumbs("uv.h1")
	data.UV = rr.uvPage(data)
	data.JSONLD = rr.mustJSONLD(encodeJSONLD(data.breadcrumbLD(), faqPageOf(data.UV.FAQ)))
	rr.render(w, r, http.StatusOK, "uv", data)
}

func (rr *Renderer) uvPage(p PageData) *UVPage {
	out := &UVPage{FAQ: &FAQBlock{Heading: p.T("uv.faq.heading")}}
	metas, days := rr.uvCityForecasts(rr.holder.Load())
	var highest float64
	for i, m := range metas {
		d := days[i]
		highest = math.Max(highest, d.Peak)
		level := uv.Level(d.Peak)
		out.Rows = append(out.Rows, UVRow{
			Slug: m.Slug, Name: rr.rowFrom(m, p.Lang).Name, Value: uvRound(d.Peak), Level: p.uvLevel(level), Swatch: uvSwatch(level),
			Hour: strings.ReplaceAll(p.T("uv.hour"), "{h}", strconv.Itoa(d.PeakHour)),
		})
	}
	for i := range uvColours {
		n := strconv.Itoa(i)
		out.Scale = append(out.Scale, UVScale{Range: p.T("uv.range." + n), Level: p.uvLevel(i), Advice: p.T(uvAdvice[i]), Swatch: uvSwatch(i)})
		f := "uv.factor." + n
		out.Factors = append(out.Factors, struct{ Name, Text string }{p.T(f + ".name"), p.T(f + ".text")})
	}
	for i := 1; i <= 8; i++ {
		n := strconv.Itoa(i)
		answer := p.T("uv.faq.a" + n)
		// The first question asks for today's value, so it needs data.
		if i == 1 {
			if len(metas) == 0 {
				continue
			}
			answer = p.uvText("uv.faq.a1", highest)
		}
		out.FAQ.Items = append(out.FAQ.Items, newFAQItem(p.T("uv.faq.q"+n), answer))
	}
	for i, url := range uvSourceURLs {
		out.Sources = append(out.Sources, struct{ Label, URL string }{p.T("uv.source." + strconv.Itoa(i+1)), url})
	}
	return out
}
