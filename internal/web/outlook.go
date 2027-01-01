package web

import (
	"fmt"
	"html/template"
	"math"
	"strconv"
	"strings"
	"time"

	"kanarche.eu/internal/snapshot"
	"kanarche.eu/internal/store"
)

const (
	// similarBand is the largest |ln(tomorrow/today)| of the PM10 means still called similar.
	similarBand = 0.22
	// outlookMinHours is the fewest forecast hours that make a day.
	outlookMinHours = 18
	// outlookMaxAge is the age at which a model run is no longer used.
	outlookMaxAge = 36 * time.Hour
	// dustLimit is the modelled daily mean in µg/m³ above which dust is mentioned.
	dustLimit = 20.0
)

// OutlookBlock is the today and tomorrow section of an area page. Empty parts are not shown.
type OutlookBlock struct {
	Dust string
	// HoursSVG is the usual day of PM10, and HoursText the same in a sentence.
	HoursSVG  template.HTML
	HoursText string
	// Directions are the three boxes, nil without a forecast.
	Directions []OutlookDirection
	Forecast   string
	Accuracy   string
}

type OutlookDirection struct {
	Arrow, Label string
	On           bool
}

// outlookBlock is nil when there is nothing to show. The days are those of now in Sofia,
// so the snapshot built before midnight gives the right ones after it.
func (p PageData) outlookBlock(meta snapshot.AreaMeta, now time.Time) *OutlookBlock {
	now = now.In(p.sofiaLoc)
	b := &OutlookBlock{}
	if h := meta.HourProfile; h != nil && h.HasWindow {
		b.HoursText = p.outlookText("area.outlook.hours", "{from}", strconv.Itoa(h.WindowStart), "{to}", strconv.Itoa(h.WindowEnd))
		b.HoursSVG = p.hoursSVG(h, now.Hour(), b.HoursText)
	}

	y, m, d := now.Date()
	today := forecastFor(meta.AirForecast, time.Date(y, m, d, 12, 0, 0, 0, p.sofiaLoc), now)
	tomorrow := forecastFor(meta.AirForecast, time.Date(y, m, d+1, 12, 0, 0, 0, p.sofiaLoc), now)
	switch dustToday, dustTomorrow := dusty(today), dusty(tomorrow); {
	case dustToday && dustTomorrow:
		b.Dust = p.outlookText("area.outlook.dust_both")
	case dustToday:
		b.Dust = p.outlookText("area.outlook.dust_today")
	case dustTomorrow:
		b.Dust = p.outlookText("area.outlook.dust_tomorrow")
	}
	if dir := outlookDirection(today, tomorrow); dir != "" {
		for _, s := range []struct{ key, arrow string }{{"cleaner", "↓"}, {"similar", "→"}, {"dirtier", "↑"}} {
			b.Directions = append(b.Directions, OutlookDirection{Arrow: s.arrow, Label: p.T("area.outlook.dir." + s.key), On: s.key == dir})
		}
		b.Forecast = p.outlookText("area.outlook." + dir)
		// Days in 100 when the direction was right and when it was the opposite, checked
		// for November and December 2026. The period is part of the text.
		right, opposite := "57", "3"
		if meta.Slug == sofiaHubSlug || meta.ParentSlug == sofiaHubSlug || meta.Slug == "sofia-grad-oblast" {
			right, opposite = "50", "7"
		}
		b.Accuracy = p.outlookText("area.outlook.accuracy", "{right}", right, "{opposite}", opposite)
	}
	if b.HoursText == "" && b.Dust == "" && b.Directions == nil {
		return nil
	}
	return b
}

// outlookText fills a key with the area placeholders plus the given pairs.
func (p PageData) outlookText(key string, pairs ...string) string {
	return strings.NewReplacer(append(pairs, "{area_in}", p.areaIn(), "{area}", p.areaPlain(*p.Area))...).Replace(p.T(key))
}

// forecastFor is the forecast of one local day, or nil when it is too old or covers too few hours.
func forecastFor(days []store.AirForecast, day, now time.Time) *store.AirForecast {
	for i, f := range days {
		if f.Day == day.Format(time.DateOnly) && f.Hours >= outlookMinHours && now.Sub(f.FetchedAt) < outlookMaxAge {
			return &days[i]
		}
	}
	return nil
}

func dusty(f *store.AirForecast) bool { return f != nil && f.Dust != nil && *f.Dust > dustLimit }

// outlookDirection compares the two daily means, or returns "" when one is missing.
func outlookDirection(today, tomorrow *store.AirForecast) string {
	if today == nil || tomorrow == nil || today.PM10 <= 0 || tomorrow.PM10 <= 0 {
		return ""
	}
	const rounding = 1e-9 // keeps a ratio exactly on the edge inside the band
	switch r := math.Log(tomorrow.PM10 / today.PM10); {
	case r > similarBand+rounding:
		return "dirtier"
	case r < -similarBand-rounding:
		return "cleaner"
	}
	return "similar"
}

// hoursSVG draws the usual day as 24 bars with the cleanest hours and the current one marked.
func (p PageData) hoursSVG(h *snapshot.HourProfile, hour int, alt string) template.HTML {
	const x0, step, width, base, height = 14, 13, 10, 92.0, 62.0
	top := 0.0
	for _, v := range h.Hours {
		top = math.Max(top, v)
	}
	if top <= 0 {
		return ""
	}
	bar := func(i int) float64 { return math.Max(2, h.Hours[i]/top*height) }

	var b strings.Builder
	b.WriteString(`<svg class="aq-hours__svg" viewBox="0 0 340 128" role="img" aria-label="` + htmlEscape(alt) + `">`)
	for i := range h.Hours {
		if !h.HasHour[i] {
			continue
		}
		class := "aq-bar"
		if i >= h.WindowStart && i < h.WindowEnd {
			class += " aq-bar--win"
		}
		fmt.Fprintf(&b, `<rect class="%s" x="%d" y="%.1f" width="%d" height="%.1f" rx="2"/>`, class, x0+i*step, base-bar(i), width, bar(i))
	}

	// The label is wider than the window, so it stands above the bars on both sides too.
	inside, around := 0.0, 0.0
	for i := max(0, h.WindowStart-2); i < min(24, h.WindowEnd+2); i++ {
		around = math.Max(around, bar(i))
		if i >= h.WindowStart && i < h.WindowEnd {
			inside = math.Max(inside, bar(i))
		}
	}
	left := x0 + h.WindowStart*step
	wide := (h.WindowEnd-h.WindowStart)*step - (step - width)
	label := strings.NewReplacer("{from}", strconv.Itoa(h.WindowStart), "{to}", strconv.Itoa(h.WindowEnd)).Replace(p.T("area.outlook.window"))
	fmt.Fprintf(&b, `<path class="aq-bracket" d="M%d %.1fv-4h%dv4"/><text class="aq-val" x="%.1f" y="%.1f" text-anchor="middle">%s</text>`,
		left, base-inside-3, wide, float64(left)+float64(wide)/2, math.Min(base-inside-12, base-around-4), htmlEscape(label))

	fmt.Fprintf(&b, `<path class="aq-axis" d="M%d %.0fH%d"/>`, x0-2, base, x0+24*step)
	for i := 0; i < 24; i += 6 {
		fmt.Fprintf(&b, `<text class="aq-tick" x="%d" y="106" text-anchor="middle">%d</text>`, x0+i*step+width/2, i)
	}
	now := x0 + hour*step + width/2
	fmt.Fprintf(&b, `<path class="aq-now-mark" d="M%d 114h10l-5 -7z"/><text class="aq-tick aq-tick--now" x="%d" y="126" text-anchor="middle">%s</text></svg>`,
		now-5, now, htmlEscape(p.T("period.now")))
	return template.HTML(b.String())
}
