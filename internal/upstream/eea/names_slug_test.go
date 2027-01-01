package eea

import "testing"

// Every station has its own page slug, and a place name for a station without a city page. Rozhen is on a peak.
func TestStationBySlug(t *testing.T) {
	for _, code := range StationCodes() {
		want, _ := LookupStationInfo(code)
		if got, ok := StationBySlug(want.Slug); !ok || got != want {
			t.Errorf("StationBySlug(%q) = %+v, %v, want %s", want.Slug, got, ok, code)
		}
		if want.City == "" && (want.PlaceBG == "") != (code == "BG0053R") {
			t.Errorf("%s: place %q / %q", code, want.PlaceBG, want.PlaceEN)
		}
	}
	if _, ok := StationBySlug("nope"); ok {
		t.Error("an unknown slug has a station")
	}
	if _, ok := StationBySlug(""); ok {
		t.Error("an empty slug has a station")
	}
}
