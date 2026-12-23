package web_test

import (
	"strings"
	"testing"

	"kanarche.eu/internal/i18n"
)

// An area with one or two reporting locations has recent data but no value, so the copy says "not enough".
func TestNotEnoughDataCopy(t *testing.T) {
	cat, err := i18n.Load()
	if err != nil {
		t.Fatalf("i18n.Load: %v", err)
	}
	cases := []struct{ lang, key, want string }{
		{"bg", "table.no_recent", "Недостатъчно данни"},
		{"en", "table.no_recent", "Not enough data"},
		{"bg", "badge.no_data", "Недостатъчно данни"},
		{"en", "badge.no_data", "Not enough data"},
		{"bg", "area.now_none_stale", "{subject}: няма достатъчно скорошни данни към {time}."},
		{"en", "area.now_none_stale", "{subject}: not enough recent data as of {time}."},
		{"bg", "chart.empty", "Няма достатъчно данни за избрания период"},
		{"en", "chart.empty", "Not enough data for the selected period"},
	}
	for _, c := range cases {
		if got := cat.T(c.lang, c.key); got != c.want {
			t.Errorf("%s %s = %q, want %q", c.lang, c.key, got, c.want)
		}
	}
}

func TestCoveredProvinceWithoutValueSaysNotEnoughData(t *testing.T) {
	body := fetch(t, renderer(t, rankingSnapshot()), "/areas").Body.String()
	if !strings.Contains(body, `<td class="nodata">Недостатъчно данни</td>`) {
		t.Error("a covered province without a value does not say there is not enough data")
	}
}
