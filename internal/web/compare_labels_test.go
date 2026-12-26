package web_test

import "testing"

// The compare control's copy and colours reach the panel island on every page
// that mounts it. The embed carries them too: the client hides compare there.
func TestPanelIslandCarriesTheCompareLabels(t *testing.T) {
	rr := renderer(t, rankingSnapshot())

	for _, path := range []string{"/en/", "/en/area/high", "/en/embed"} {
		tag := islandTag(t, fetch(t, rr, path).Body.String(), "panel")
		for _, attr := range []string{
			"data-t-compare", "data-t-compare-add", "data-t-compare-nearest",
			"data-t-compare-end", "data-t-compare-hint", "data-t-compare-remove",
			"data-t-compare-full", "data-t-compare-no-data", "data-t-compare-km",
			"data-compare-colours",
		} {
			if v := attrValue(t, tag, attr); v == "" {
				t.Errorf("%s: %s is empty on the panel island", path, attr)
			}
		}
	}
}
