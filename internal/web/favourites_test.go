package web_test

import (
	"encoding/json"
	"html"
	"regexp"
	"strings"
	"testing"
)

var favouritesAttr = regexp.MustCompile(`data-starred="([^"]*)"`)

func TestFavouritesAttr(t *testing.T) {
	rr := renderer(t, fixture(t))
	for _, c := range []struct{ path, home, title string }{
		{"/", "/", "Любими"},
		{"/en/", "/en/", "Favourites"},
		{"/en/area/sofia", "/en/", "Favourites"},
	} {
		m := favouritesAttr.FindStringSubmatch(fetch(t, rr, c.path).Body.String())
		if m == nil {
			t.Fatalf("%s: no data-starred", c.path)
		}
		var got struct {
			Home string
			T    map[string]string
		}
		if err := json.Unmarshal([]byte(html.UnescapeString(m[1])), &got); err != nil {
			t.Fatal(err)
		}
		if got.Home != c.home || got.T["title"] != c.title {
			t.Errorf("%s: home %q, title %q", c.path, got.Home, got.T["title"])
		}
		for k, v := range got.T {
			if v == "" || strings.HasPrefix(v, "!") || strings.HasPrefix(v, "favourites.") {
				t.Errorf("%s: text %q = %q", c.path, k, v)
			}
		}
	}
	// The embed is a third-party frame: it neither saves nor shows favourites.
	if strings.Contains(fetch(t, rr, "/embed").Body.String(), " data-starred") {
		t.Error("the embed offers favourites")
	}
}

// Go escapes an attribute by its name, so a wrong name would percent-encode the Cyrillic label.
func TestFavouritesButtonLabel(t *testing.T) {
	if !strings.Contains(fetch(t, renderer(t, fixture(t)), "/").Body.String(), `data-t-starred="Любими"`) {
		t.Error("home has no label for the favourites button")
	}
}
