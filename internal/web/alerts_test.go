package web_test

import (
	"encoding/json"
	"html"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"kanarche.eu/internal/i18n"
)

const alertTestKey = "BTestKey"

var alertsAttr = regexp.MustCompile(`data-alerts="([^"]*)"`)

func TestAlertsOffWithoutKey(t *testing.T) {
	rr := renderer(t, fixture(t))
	for _, path := range []string{"/", "/en/", "/privacy", "/embed"} {
		body := fetch(t, rr, path).Body.String()
		for _, s := range []string{"data-alerts", `rel="manifest"`, `id="alerts"`} {
			if strings.Contains(body, s) {
				t.Errorf("%s has %q without a key", path, s)
			}
		}
	}
}

func TestAlertsOnWithKey(t *testing.T) {
	cat, err := i18n.Load()
	if err != nil {
		t.Fatal(err)
	}
	rr := renderer(t, fixture(t))
	rr.SetAlertKey(alertTestKey)
	for _, c := range []struct{ lang, prefix string }{{"bg", ""}, {"en", "/en"}} {
		body := fetch(t, rr, c.prefix+"/").Body.String()
		m := alertsAttr.FindStringSubmatch(body)
		if m == nil {
			t.Fatalf("%s: no data-alerts", c.lang)
		}
		var got struct {
			Key, Privacy string
			T            map[string]string
		}
		if err := json.Unmarshal([]byte(html.UnescapeString(m[1])), &got); err != nil {
			t.Fatal(err)
		}
		if got.Key != alertTestKey || got.Privacy != c.prefix+"/privacy#alerts" {
			t.Errorf("%s: key %q, privacy %q", c.lang, got.Key, got.Privacy)
		}
		for k, v := range got.T {
			if v == "" || strings.HasPrefix(v, "!") {
				t.Errorf("%s: text %q = %q", c.lang, k, v)
			}
		}
		if want := cat.T(c.lang, "alert.dialog.on"); got.T["on"] != want {
			t.Errorf("%s: on = %q, want %q", c.lang, got.T["on"], want)
		}
		if !strings.Contains(body, `<link rel="manifest" href="`+c.prefix+`/manifest.webmanifest">`) {
			t.Errorf("%s: no manifest link", c.lang)
		}
		if !strings.Contains(fetch(t, rr, c.prefix+"/privacy").Body.String(), `<h2 id="alerts">`+cat.T(c.lang, "privacy.alerts.heading")) {
			t.Errorf("%s: no privacy section", c.lang)
		}
	}
	// The embed is a third-party frame: no favourite, no alerts.
	if strings.Contains(fetch(t, rr, "/embed").Body.String(), "data-alerts") {
		t.Error("the embed offers alerts")
	}
}

func TestManifest(t *testing.T) {
	rr := renderer(t, fixture(t))
	for _, c := range []struct{ prefix, lang, name string }{{"", "bg", "Канарче"}, {"/en", "en", "Kanarche"}} {
		w := fetch(t, rr, c.prefix+"/manifest.webmanifest")
		if ct := w.Header().Get("Content-Type"); w.Code != http.StatusOK || ct != "application/manifest+json" {
			t.Fatalf("%s: status %d, type %q", c.lang, w.Code, ct)
		}
		var m struct {
			ID, Name, Lang, Scope, Display string
			StartURL                       string `json:"start_url"`
			Icons                          []struct{ Src, Sizes, Type string }
		}
		if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
			t.Fatal(err)
		}
		if m.ID != "/" || m.Name != c.name || m.Lang != c.lang || m.Scope != "/" || m.Display != "standalone" || m.StartURL != c.prefix+"/" || len(m.Icons) != 2 {
			t.Errorf("%s: %+v", c.lang, m)
		}
		for _, i := range m.Icons {
			if got := fetch(t, rr, i.Src); got.Code != http.StatusOK || got.Header().Get("Content-Type") != "image/png" {
				t.Errorf("icon %s: status %d", i.Src, got.Code)
			}
		}
	}
}

func TestServiceWorkerRoute(t *testing.T) {
	w := fetch(t, renderer(t, fixture(t)), "/sw.js")
	if w.Code != http.StatusOK || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/javascript") || w.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("status %d, headers %v", w.Code, w.Header())
	}
}
