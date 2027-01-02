package web

import "testing"

// The map rounds in the browser, which takes a half away from zero. 2.05 is stored slightly under the half.
func TestFormatValueRoundsLikeTheMap(t *testing.T) {
	for _, c := range []struct {
		v    float64
		lang string
		want string
	}{
		{2.05, "bg", "2,1"},
		{2.05, "en", "2.1"},
		{57.25, "en", "57.3"},
		{-2.05, "en", "-2.1"},
		{2.04, "en", "2.0"},
		{0, "en", "0.0"},
	} {
		if got := formatValue(c.v, c.lang); got != c.want {
			t.Errorf("formatValue(%v, %s) = %s, want %s", c.v, c.lang, got, c.want)
		}
	}
}
