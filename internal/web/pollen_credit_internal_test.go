package web

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kanarche.eu/internal/i18n"
)

func TestPollenCreditNamesTheCurrentSofiaYear(t *testing.T) {
	cat, err := i18n.Load()
	if err != nil {
		t.Fatal(err)
	}
	sofia, err := time.LoadLocation("Europe/Sofia")
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		now  time.Time
		want string
	}{
		{time.Date(2026, 12, 31, 21, 30, 0, 0, time.UTC), "2026"},
		{time.Date(2026, 12, 31, 22, 30, 0, 0, time.UTC), "2027"},
	} {
		for _, lang := range []string{"bg", "en"} {
			got := PageData{Lang: lang, cat: cat, sofiaLoc: sofia, Now: tt.now}.PollenCredit()
			if !strings.Contains(got, tt.want) || strings.Contains(got, "{year}") {
				t.Errorf("%s at %s: %q, want year %s", lang, tt.now, got, tt.want)
			}
		}
	}
}

// A template that reads the key directly would print "{year}".
func TestTemplatesUsePollenCreditNotTheRawKey(t *testing.T) {
	files, err := filepath.Glob("templates/*.gohtml")
	if err != nil || len(files) == 0 {
		t.Fatalf("templates: %v, %v", files, err)
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), `"pollen.credit"`) {
			t.Errorf("%s reads pollen.credit directly", f)
		}
	}
}
