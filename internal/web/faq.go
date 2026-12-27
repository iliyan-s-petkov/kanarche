package web

import (
	"html"
	"html/template"
	"strconv"
	"strings"
)

// FAQItem is one question and answer. Answer is the plain text that FAQPage JSON-LD carries, AnswerHTML its escaped form with the About link.
type FAQItem struct {
	Question   string
	Answer     string
	AnswerHTML template.HTML
	// Refs are the official documents the answer rests on, shown as a source line under it.
	Refs []FAQRef
	// Shots are screenshots shown under the answer. They are not part of the JSON-LD.
	Shots []FAQShot
}

// FAQShot is one FAQ screenshot: static/about/faq-<Name>-<lang>-<light|dark>.webp, or
// faq-<Name>.webp when Single. The caption is about_faq.shot_<Name>, the alt text has _alt after it.
type FAQShot struct {
	Name          string
	Width, Height int
	Single        bool // one image for both languages and themes
}

// FAQBlock is a page's FAQ: a heading and its items.
type FAQBlock struct {
	Heading string
	Items   []FAQItem
}

// areaIn is the BG preposition and name ("в Смолян", "във Враца", "в район Младост", "в област Пловдив"), cut out of the h1 so the grammar rule stays in one place.
func (p PageData) areaIn() string {
	h := p.AreaHeading()
	for _, sep := range []string{" във ", " в "} {
		if i := strings.Index(h, sep); i >= 0 {
			return h[i+1:]
		}
	}
	return h
}

// eaqiEdgePairs is the {p2_*} and {p1_*} placeholder pairs, shared by the About FAQ and the PM explainer pages.
func eaqiEdgePairs() []string {
	p2, p1 := pm25Edges(), pm10Edges()
	return []string{
		"{p2_good}", p2[0], "{p2_fair}", p2[1], "{p2_moderate}", p2[2], "{p2_poor}", p2[3], "{p2_verypoor}", p2[4],
		"{p1_good}", p1[0], "{p1_fair}", p1[1], "{p1_moderate}", p1[2], "{p1_poor}", p1[3], "{p1_verypoor}", p1[4],
	}
}

// faqLink names a phrase inside an answer that becomes an anchor in the visible HTML. JSON-LD keeps the plain text.
type faqLink struct{ Label, Href string }

// newFAQItem escapes the answer and turns the first occurrence of each link label into an anchor.
func newFAQItem(question, answer string, links ...faqLink) FAQItem {
	out := html.EscapeString(answer)
	for _, l := range links {
		label := html.EscapeString(l.Label)
		if label == "" || !strings.Contains(out, label) {
			continue
		}
		anchor := `<a class="link" href="` + html.EscapeString(l.Href) + `">` + label + `</a>`
		out = strings.Replace(out, label, anchor, 1)
	}
	return FAQItem{Question: question, Answer: answer, AnswerHTML: template.HTML(out)}
}

// faqBlock is the area FAQ. Each answer is a facts block, so the FAQ never says more than the text above it.
// The rank question is left out when the rank block is.
func (p PageData) faqBlock(f *AreaFacts) *FAQBlock {
	block := &FAQBlock{Heading: p.factText("faq.heading")}
	add := func(qKey, answer string, refs ...string) {
		if answer != "" {
			item := newFAQItem(p.factText(qKey, "{kind_plain}", f.kindPlain), answer)
			block.Items = append(block.Items, p.withRefs(item, refs...))
		}
	}
	if f.rankFAQ != "" {
		add("faq.q1", f.rankFAQ+" "+p.T("area.facts.rank.citizen"))
	}
	// An oblast has one city, so the station and territory answers would repeat the city's.
	if p.Area.Kind != "oblast" {
		add("faq.q2", f.Network, "iaos")
		add("faq.q3", f.Place)
	}
	// The two daily questions come last and apply to every kind, an oblast included.
	if a := p.todayAnswer(); a != "" {
		// The no-value answer cites no document.
		if _, hasP2 := p.Area.Values["P2"]; p.Area.Covered && hasP2 {
			add("faq.q4", a, "eaqi")
		} else {
			add("faq.q4", a)
		}
	}
	if a := p.pollenAnswer(); a != "" {
		add("faq.q5", a, "cams")
	}
	if len(block.Items) == 0 {
		return nil
	}
	return block
}

// todayAnswer is the answer to "is the air polluted today", built from the same numbers the
// readout cards and the AQI line show. An area with no PM2.5 median gets the no-value answer.
// A PM2.5 median without a PM10 one has no approved copy, so that case gives no question.
func (p PageData) todayAnswer() string {
	row := *p.Area
	p2, hasP2 := row.Values["P2"]
	p1, hasP1 := row.Values["P1"]
	if !row.Covered || !hasP2 {
		return p.factText("faq.a4_none")
	}
	if !hasP1 {
		return ""
	}
	// The class is the worse of the two PM bands, the same one the AQI line names.
	band := eaqiComposite(row.Values)
	if band == "" {
		return ""
	}
	return p.factText("faq.a4",
		"{time}", p.sofiaLayout(p.GeneratedAt),
		"{p2}", formatValue(p2, p.Lang),
		"{p1}", formatValue(p1, p.Lang),
		"{band}", p.T("band."+band),
		"{health}", p.T("health."+band+".general"),
	)
}

// pollenAnswer is the answer to the pollen question from today's chip data: the highest level
// species (the earlier one in the catalogue on a tie, as the snapshot picks it), or the all-low
// answer. Empty when the area has no forecast for today.
func (p PageData) pollenAnswer() string {
	if p.AreaPollen == nil || p.AreaPollen.today == nil {
		return ""
	}
	s := p.AreaPollen.today
	if s.Species == "" {
		return p.factText("faq.a5_low")
	}
	return p.factText("faq.a5",
		"{species}", p.T("faq.pollen_species."+s.Species),
		"{level}", p.T("faq.pollen_level."+s.Level),
	)
}

// aboutFAQCount is the number of questions on the About the data page (about_faq.q1 to q18).
const aboutFAQCount = 18

// aboutFAQRZIAnswers are the About answers that end by pointing at the three RHI bathing pages.
var aboutFAQRZIAnswers = map[int]bool{10: true, 14: true}

// aboutFAQShots are the screenshots under an About answer.
var aboutFAQShots = map[int][]FAQShot{18: {
	{Name: "test", Width: 560, Height: 460},
	{Name: "mac", Width: 492, Height: 306, Single: true},
	{Name: "brave", Width: 680, Height: 192},
}}

// aboutFAQKeys maps About question n to its catalogue keys.
func aboutFAQKeys(n int) (q, a string) {
	num := strconv.Itoa(n)
	return "about_faq.q" + num, "about_faq.a" + num
}

// aboutFAQFill fills the poll interval and EAQI edges in About copy. No area is involved.
func (p PageData) aboutFAQFill() *strings.Replacer {
	return strings.NewReplacer(append([]string{"{minutes}", strconv.Itoa(p.pollMinutes)}, eaqiEdgePairs()...)...)
}

// aboutFAQItem builds About question n with its links, RHI pages and references.
func (p PageData) aboutFAQItem(n int, fill *strings.Replacer) FAQItem {
	links := []faqLink{
		{Label: p.T("about.sources.heading"), Href: "#sources"},
		{Label: p.T("licences.title"), Href: p.Path("/licences")},
		{Label: p.T("metric.P2"), Href: p.Path("/pm25")},
		{Label: p.T("metric.P1"), Href: p.Path("/pm10")},
	}
	qKey, aKey := aboutFAQKeys(n)
	item := newFAQItem(fill.Replace(p.T(qKey)), fill.Replace(p.T(aKey)), links...)
	if aboutFAQRZIAnswers[n] {
		item = p.withRZILinks(item)
	}
	item.Shots = aboutFAQShots[n]
	return p.withRefs(item, aboutFAQRefs[n]...)
}

// aboutFAQBlock renders the About page FAQ. Questions 10 to 14 are about bathing water and live on /bathing-water.
func (p PageData) aboutFAQBlock() *FAQBlock {
	fill := p.aboutFAQFill()
	block := &FAQBlock{Heading: p.T("about_faq.heading")}
	for n := 1; n <= aboutFAQCount; n++ {
		if isBathingFAQ(n) {
			continue
		}
		block.Items = append(block.Items, p.aboutFAQItem(n, fill))
	}
	return block
}

// withRZILinks appends the RHI pages after an answer that ends in a colon. The page gets labelled anchors
// separated like /licences; the JSON-LD text stays plain, so it gets the bare URLs instead.
func (p PageData) withRZILinks(item FAQItem) FAQItem {
	var anchors, urls []string
	for _, page := range p.RZIPages() {
		if page.URL == "" {
			continue
		}
		anchors = append(anchors, `<a href="`+html.EscapeString(page.URL)+`" rel="noopener noreferrer">`+html.EscapeString(p.T(page.LabelKey))+`</a>`)
		urls = append(urls, page.URL)
	}
	if len(urls) == 0 {
		return item
	}
	item.Answer += " " + strings.Join(urls, " ")
	item.AnswerHTML += template.HTML(" " + strings.Join(anchors, " · "))
	return item
}

// PMLink is the PM label of metric ("P2" or "P1") as a link to its explainer page.
func (p PageData) PMLink(metric string) template.HTML {
	path := "/pm25"
	if metric == "P1" {
		path = "/pm10"
	}
	return template.HTML(`<a class="link" href="` + html.EscapeString(p.Path(path)) + `">` + html.EscapeString(p.T("metric."+metric)) + `</a>`)
}

// linkPMLabels escapes s and links the first PM2.5 and the first PM10 label in it.
func (p PageData) linkPMLabels(s string) string {
	out := html.EscapeString(s)
	for _, m := range []string{"P2", "P1"} {
		if label := html.EscapeString(p.T("metric." + m)); strings.Contains(out, label) {
			out = strings.Replace(out, label, string(p.PMLink(m)), 1)
		}
	}
	return out
}
