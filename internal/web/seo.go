package web

import (
	"encoding/xml"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"kanarche.eu/internal/i18n"
	"kanarche.eu/internal/snapshot"
	"kanarche.eu/internal/upstream/eea"
)

// aiCrawlers are allowed on purpose, training crawlers included: the data is open.
// Each named group repeats the /api/ rule, because a named group replaces `*`.
var aiCrawlers = []string{
	"GPTBot", "OAI-SearchBot", "ChatGPT-User",
	"ClaudeBot", "Claude-SearchBot", "Claude-User",
	"PerplexityBot", "Perplexity-User",
	"Google-Extended", "CCBot", "Applebot-Extended", "Bingbot",
}

// datasetPaths are the Dataset distribution URLs in jsonld.go, each one exact
// file. The `$` anchors each Allow to that URL alone, so siblings under /api/
// stay disallowed. Each group lists them before its Disallow, for parsers that
// take the first match.
var datasetPaths = []string{"/api/v1/areas", "/api/v1/overview"}

// robotsTxt: /embed is not disallowed, because a crawl block would hide its X-Robots-Tag noindex.
func robotsTxt(baseURL string) string {
	var b strings.Builder
	group := func(agent string) {
		fmt.Fprintf(&b, "User-agent: %s\n", agent)
		for _, p := range datasetPaths {
			fmt.Fprintf(&b, "Allow: %s$\n", p)
		}
		b.WriteString("Disallow: /api/\n\n")
	}
	group("*")
	for _, bot := range aiCrawlers {
		group(bot)
	}
	fmt.Fprintf(&b, "Sitemap: %s/sitemap.xml\n", baseURL)
	return b.String()
}

// textCacheControl is for the text files, which change only on deploy, so an hour at the edge is safe.
const textCacheControl = "public, max-age=3600"

func (rr *Renderer) handleRobots(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", textCacheControl)
	fmt.Fprint(w, robotsTxt(rr.baseURL))
}

// securityTxtLifetime keeps Expires under the one year RFC 9116 recommends.
const securityTxtLifetime = 180 * 24 * time.Hour

// handleSecurityTxt serves the RFC 9116 contact file. SECURITY.md holds the policy.
func (rr *Renderer) handleSecurityTxt(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", textCacheControl)
	expires := time.Now().UTC().Add(securityTxtLifetime).Truncate(24 * time.Hour)
	fmt.Fprintf(w, "Contact: %s/security/advisories/new\nExpires: %s\nPreferred-Languages: en, bg\nCanonical: %s/.well-known/security.txt\nPolicy: %s/blob/master/SECURITY.md\n",
		sourceRepoURL, expires.Format(time.RFC3339), rr.baseURL, sourceRepoURL)
}

// handleLLMSTxt serves the llmstxt.org index.
func (rr *Renderer) handleLLMSTxt(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", textCacheControl)
	fmt.Fprint(w, rr.llmsTxt())
}

// llmsTxt builds the file from the catalogue, so its copy is the page copy.
func (rr *Renderer) llmsTxt() string {
	en := func(key string) string { return rr.cat.T("en", key) }
	bg := func(key string) string { return rr.cat.T("bg", key) }
	base := rr.baseURL

	var b strings.Builder
	b.WriteString("# Kanarche\n\n")
	fmt.Fprintf(&b, "> %s\n\n", en("seo.about.description"))
	fmt.Fprintf(&b, "%s\n\n", en("terms.what.body"))
	fmt.Fprintf(&b, "%s\n\n", bg("terms.what.body"))

	b.WriteString("## Pages\n\n")
	pages := []struct{ path, title, desc string }{
		{"/", "Map (Bulgarian)", en("seo.home.description")},
		{"/en/", "Map (English)", en("seo.home.description")},
		{"/areas", "Areas", en("seo.areas.description")},
		{stationsPath, "Official stations", strings.ReplaceAll(en("stations.intro"), "{n}", strconv.Itoa(len(eea.StationCodes())))},
		{rankingPath, "City ranking", en("seo.ranking.description")},
		{uvPath, "UV index", en("uv.description")},
		{pollenPath, "Pollen", en("pollen_page.description")},
		{"/about", "About", en("seo.about.description")},
		{"/about-the-data", "About the data", en("seo.about_data.description")},
		{"/licences", "Licences", en("seo.licences.description")},
		{"/open-data", "Open data", en("seo.opendata.description")},
		{"/privacy", "Privacy", en("seo.privacy.description")},
		{"/build-a-sensor", "Build a sensor", en("seo.build.description")},
		{"/bathing-water", "Bathing water", en("seo.bathing.description")},
	}
	// The news list is a page only in the languages that have a public post.
	for _, lang := range rr.newsListLangs(rr.newsNow()) {
		path := newsPath
		if lang != i18n.DefaultLang {
			path = "/" + lang + newsPath
		}
		pages = append(pages, struct{ path, title, desc string }{path, "News (" + englishLangName(lang) + ")", en("seo.news.description")})
	}
	for _, p := range pages {
		fmt.Fprintf(&b, "- [%s](%s%s): %s\n", p.title, base, p.path, p.desc)
	}

	b.WriteString("\n## Data\n\n")
	fmt.Fprintf(&b, "%s\n\n", en("about.sources.body"))
	fmt.Fprintf(&b, "%s\n\n", bg("about.sources.body"))
	fmt.Fprintf(&b, "%s\n\n", en("licences.intro"))

	b.WriteString("## Optional\n\n")
	fmt.Fprintf(&b, "- [Sitemap](%s/sitemap.xml): every page in both languages, with hreflang alternates.\n", base)
	return b.String()
}

// Sitemap protocol plus the xhtml:link hreflang extension.
type sitemapURLSet struct {
	XMLName    xml.Name     `xml:"urlset"`
	Xmlns      string       `xml:"xmlns,attr"`
	XmlnsXhtml string       `xml:"xmlns:xhtml,attr"`
	URLs       []sitemapURL `xml:"url"`
}

type sitemapURL struct {
	Loc     string        `xml:"loc"`
	LastMod string        `xml:"lastmod,omitempty"`
	Links   []sitemapLink `xml:"xhtml:link"`
}

type sitemapLink struct {
	Rel      string `xml:"rel,attr"`
	Hreflang string `xml:"hreflang,attr"`
	Href     string `xml:"href,attr"`
}

// handleSitemap lists the static pages and every area in every language; cached per snapshot.
func (rr *Renderer) handleSitemap(w http.ResponseWriter, r *http.Request) {
	snap := rr.holder.Load()

	body, err := rr.sitemapBytes(snap)
	if err != nil {
		http.Error(w, "sitemap unavailable", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	// Keeps the sitemap file itself out of the index.
	w.Header().Set("X-Robots-Tag", "noindex")
	_, _ = w.Write(body)
}

// staticPagesLastMod is the day the static page copy last changed. Bump it
// with any change to those pages' text.
const staticPagesLastMod = "2026-12-27"

// sitemapBytes builds from one snapshot throughout, so the slugs, the lastmods
// and the cache key cannot come from different loads.
func (rr *Renderer) sitemapBytes(snap *snapshot.Snapshot) ([]byte, error) {
	var generatedAt time.Time
	if snap != nil {
		generatedAt = snap.GeneratedAt
	}
	rr.sitemapMu.Lock()
	defer rr.sitemapMu.Unlock()

	// A post becomes public on its date, so the day is part of the cache key.
	now := rr.newsNow()
	today := newsDay(now.In(rr.sofiaLoc))
	uvDay := rr.uvLastMod(snap)
	pollenDay := rr.pollenLastMod(snap)
	if rr.sitemapBody != nil && rr.sitemapAt.Equal(generatedAt) && rr.sitemapDay == today && rr.sitemapUV == uvDay && rr.sitemapPollen == pollenDay {
		return rr.sitemapBody, nil
	}

	// Every area, covered or not: all area pages are indexable.
	var slugs []string
	if snap != nil {
		for slug := range snap.KnownSlugs {
			slugs = append(slugs, slug)
		}
		sort.Strings(slugs)
	}

	var day string
	if !generatedAt.IsZero() {
		day = generatedAt.UTC().Format("2006-01-02")
	}
	// The home and the directory follow every snapshot. An area carries the day
	// its own figures last changed, and none when that is unknown. Static pages
	// carry staticPagesLastMod, a fixed release date, never the request day.
	// lang limits an entry to one language and alts to the languages it pairs
	// with, both for pages that exist in some languages only. Empty means every
	// loaded language, as for the static pages.
	type entry struct {
		path, lastMod, lang string
		alts                []string
	}
	entries := make([]entry, 0, len(slugs)+10)
	entries = append(entries, entry{path: "/", lastMod: day}, entry{path: "/areas", lastMod: day})
	if first, ok := rankingWeek(snap); ok {
		// The ranking changes on the day after its last day.
		entries = append(entries, entry{path: rankingPath, lastMod: first.AddDate(0, 0, 7).Format("2006-01-02")})
	}
	entries = append(entries, entry{path: uvPath, lastMod: uvDay}, entry{path: pollenPath, lastMod: pollenDay})
	for _, p := range []string{"/about", "/about-the-data", "/privacy", "/licences", "/open-data", "/terms", "/pm25", "/pm10", "/air-pollution", "/build-a-sensor", "/bathing-water"} {
		entries = append(entries, entry{path: p, lastMod: staticPagesLastMod})
	}
	for _, slug := range slugs {
		var changed string
		if at := snap.KnownSlugs[slug].ChangedAt; !at.IsZero() {
			changed = at.UTC().Format("2006-01-02")
		}
		entries = append(entries, entry{path: "/area/" + slug, lastMod: changed})
	}
	entries = append(entries, entry{path: stationsPath, lastMod: staticPagesLastMod})
	stationPaths, stationDays := stationSitemapEntries(snap)
	for i, path := range stationPaths {
		entries = append(entries, entry{path: path, lastMod: stationDays[i]})
	}
	for _, n := range rr.newsSitemapEntries(now) {
		entries = append(entries, entry(n))
	}

	urls := make([]sitemapURL, 0, len(entries)*len(rr.cat.Languages()))
	for _, e := range entries {
		if e.lang != "" {
			// One language variant. Alternates only pair it with its siblings.
			other := PageData{Lang: e.lang, BaseURL: rr.baseURL, RequestPath: e.path}
			urls = append(urls, sitemapURL{Loc: other.CanonicalURL(), LastMod: e.lastMod, Links: rr.sitemapLinks(e.path, e.alts)})
			continue
		}
		// One <url> per language variant, each carrying the full alternate set.
		links := rr.sitemapLinks(e.path, nil)
		for _, a := range rr.pageAlternates(e.path, nil) {
			urls = append(urls, sitemapURL{Loc: a.URL, LastMod: e.lastMod, Links: links})
		}
	}

	set := sitemapURLSet{
		Xmlns:      "http://www.sitemaps.org/schemas/sitemap/0.9",
		XmlnsXhtml: "http://www.w3.org/1999/xhtml",
		URLs:       urls,
	}

	out, err := xml.MarshalIndent(set, "", "  ")
	if err != nil {
		return nil, err
	}
	body := append([]byte(xml.Header), out...)

	rr.sitemapAt = generatedAt
	rr.sitemapDay = today
	rr.sitemapUV = uvDay
	rr.sitemapPollen = pollenDay
	rr.sitemapBody = body
	return body, nil
}

// pageAlternates is the same list the page <head> renders for this path. Nil
// langs means every loaded language.
func (rr *Renderer) pageAlternates(path string, langs []string) []alternate {
	data := PageData{cat: rr.cat, BaseURL: rr.baseURL, RequestPath: path, AltLangs: langs}
	return data.Alternates()
}

// sitemapLinks reuses the <head> Alternates so the two never disagree, plus x-default.
func (rr *Renderer) sitemapLinks(path string, langs []string) []sitemapLink {
	alts := rr.pageAlternates(path, langs)
	if len(alts) == 0 {
		return nil
	}

	links := make([]sitemapLink, 0, len(alts)+1)
	for _, a := range alts {
		links = append(links, sitemapLink{Rel: "alternate", Hreflang: a.Lang, Href: a.URL})
	}
	for _, a := range alts {
		if a.Lang == i18n.DefaultLang {
			links = append(links, sitemapLink{Rel: "alternate", Hreflang: "x-default", Href: a.URL})
			break
		}
	}
	return links
}

// englishLangName names a language for the English-only llms.txt.
func englishLangName(lang string) string {
	switch lang {
	case "bg":
		return "Bulgarian"
	case "en":
		return "English"
	}
	return lang
}
