package eea

import (
	"encoding/json"
	"os"
	"regexp"
	"testing"
)

// The slugs are page addresses: a changed one needs a redirect from the old address.
var pinnedSlugs = map[string]string{
	"BG0013A": "devnya-izvorite",
	"BG0018A": "kardzhali-studen-kladenets",
	"BG0026A": "galabovo",
	"BG0038A": "shumen",
	"BG0040A": "sofia-nadezhda",
	"BG0041A": "dimitrovgrad-rakovski",
	"BG0043A": "vratsa-railway-station",
	"BG0044A": "burgas-dolno-ezerovo",
	"BG0045A": "ruse-vazrazhdane",
	"BG0050A": "sofia-hipodruma",
	"BG0051A": "plovdiv-kamenitsa",
	"BG0052A": "sofia-druzhba",
	"BG0053R": "rozhen",
	"BG0055A": "stara-zagora-zelen-klin",
	"BG0056A": "burgas-meden-rudnik",
	"BG0057A": "gorna-oryahovitsa",
	"BG0058A": "blagoevgrad",
	"BG0063A": "burgas-riosv",
	"BG0066A": "lovech",
	"BG0069A": "sliven",
	"BG0070A": "sofia-kopitoto",
	"BG0071A": "nesebar",
	"BG0073A": "sofia-pavlovo",
	"BG0075A": "varna-angel-kanchev",
	"BG0076A": "dobrich-han-asparuh",
	"BG0077A": "smolyan-library",
	"BG0078A": "plovdiv-trakia",
	"BG0079A": "sofia-mladost",
	"BG0080A": "pernik-center",
	"BG0081A": "vidin",
	"BG0083A": "varna-chayka",
	"BG0084A": "pleven-patriarh-evtimiy",
}

// noCityArea are the stations in a place that has no area page.
var noCityArea = map[string]bool{
	"BG0013A": true, "BG0026A": true, "BG0041A": true, "BG0053R": true, "BG0057A": true, "BG0071A": true,
}

func TestStationSlugsArePinnedAndUnique(t *testing.T) {
	codes := StationCodes()
	if len(codes) != len(pinnedSlugs) {
		t.Errorf("%d stations, %d pinned slugs", len(codes), len(pinnedSlugs))
	}
	seen := map[string]string{}
	for _, code := range codes {
		info, _ := LookupStationInfo(code)
		if info.Slug == "" || info.Slug != pinnedSlugs[code] {
			t.Errorf("%s slug = %q, want %q", code, info.Slug, pinnedSlugs[code])
		}
		if other, dup := seen[info.Slug]; dup {
			t.Errorf("%s and %s share the slug %q", code, other, info.Slug)
		}
		seen[info.Slug] = code
	}
}

func TestStationShortNamesInBothLanguages(t *testing.T) {
	bg, en := regexp.MustCompile(`^[А-Я][А-Яа-я ]+$`), regexp.MustCompile(`^[A-Z][A-Za-z ]+$`)
	for _, code := range StationCodes() {
		info, _ := LookupStationInfo(code)
		if !bg.MatchString(info.ShortBG) || !en.MatchString(info.ShortEN) {
			t.Errorf("%s short names = %q, %q", code, info.ShortBG, info.ShortEN)
		}
	}
	if info, _ := LookupStationInfo("BG0073A"); info.ShortBG != "Павлово" || info.ShortEN != "Pavlovo" {
		t.Errorf("BG0073A short names = %q, %q", info.ShortBG, info.ShortEN)
	}
}

func TestStationCityIsACommittedAreaOrEmpty(t *testing.T) {
	areas := map[string]bool{}
	for _, file := range []string{"cities.geojson", "towns.geojson"} {
		raw, err := os.ReadFile("../../../data/boundaries/" + file)
		if err != nil {
			t.Fatal(err)
		}
		var fc struct {
			Features []struct {
				Properties struct {
					Slug string `json:"slug"`
				} `json:"properties"`
			} `json:"features"`
		}
		if err := json.Unmarshal(raw, &fc); err != nil {
			t.Fatal(err)
		}
		for _, f := range fc.Features {
			areas[f.Properties.Slug] = true
		}
	}
	for _, code := range StationCodes() {
		info, _ := LookupStationInfo(code)
		if (info.City == "") != noCityArea[code] || (info.City != "" && !areas[info.City]) {
			t.Errorf("%s city = %q, want an area slug or empty where there is no area", code, info.City)
		}
	}
}
