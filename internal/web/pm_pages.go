package web

import (
	"html/template"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// PMPage is what the pm template needs beyond PageData: the catalogue key
// prefix of the page, its filled bands paragraph, the sibling page and the FAQ.
type PMPage struct {
	Key       string
	Bands     string
	OtherPath string
	OtherKey  string
	FAQ       *FAQBlock
}

const pmFAQCount = 4

// pmFAQ builds the FAQ once, so the markup and the FAQPage JSON-LD share strings.
func (p PageData) pmFAQ(key string, fill *strings.Replacer) *FAQBlock {
	block := &FAQBlock{Heading: p.T(key + ".faq.heading")}
	for n := 1; n <= pmFAQCount; n++ {
		num := strconv.Itoa(n)
		item := newFAQItem(fill.Replace(p.T(key+".faq.q"+num)), fill.Replace(p.T(key+".faq.a"+num)))
		block.Items = append(block.Items, p.withRefs(item, pmFAQRefs[key][n]...))
	}
	return block
}

// handlePM serves one explainer page; key is "pm25" or "pm10", other the sibling.
func (rr *Renderer) handlePM(key, other string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var generatedAt time.Time
		if snap := rr.holder.Load(); snap != nil {
			generatedAt = snap.GeneratedAt
		}
		lang, path := rr.cat.LangFromPath(r.URL.Path)
		data := rr.newPageData(lang, path, generatedAt)
		seoKey := "seo." + key
		data.Title = composeTitle(rr.cat.T(lang, seoKey+".title"), rr.cat.T(lang, "seo.title_brand"))
		data.Description = rr.cat.T(lang, seoKey+".description")
		// Band edges come from the same replacer the area FAQ uses.
		fill := strings.NewReplacer(eaqiEdgePairs()...)
		data.PM = &PMPage{
			Key:       key,
			Bands:     fill.Replace(data.T(key + ".bands.body")),
			OtherPath: data.Path("/" + other),
			OtherKey:  "guide.links." + other,
			FAQ:       data.pmFAQ(key, fill),
		}
		data.Crumbs = []Crumb{
			{Name: data.T("area.breadcrumb.home"), URL: data.Path("/")},
			{Name: data.T(key + ".h1"), URL: data.Path("/" + key), Current: true},
		}
		data.JSONLD = rr.mustJSONLD(data.pmJSONLD())
		rr.render(w, r, http.StatusOK, "pm", data)
	}
}

// pmJSONLD is the breadcrumb trail plus an Article and a FAQPage for the explainer.
func (p PageData) pmJSONLD() (template.JS, error) {
	person, org := p.controller(), p.organization()
	article := ldArticle{
		Type:             "Article",
		Headline:         p.T(p.PM.Key + ".h1"),
		Description:      p.Description,
		InLanguage:       p.Lang,
		MainEntityOfPage: p.CanonicalURL(),
		Author:           ldRef{ID: person.ID},
		Publisher:        ldRef{ID: org.ID},
	}
	return encodeJSONLD(p.breadcrumbLD(), article, faqPageOf(p.PM.FAQ), org, person)
}
