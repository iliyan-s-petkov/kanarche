package meteoalarm_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"kanarche.eu/internal/config"
	"kanarche.eu/internal/meteoalarm"
)

// now is one hour after the sample warnings were issued.
var now = time.Date(2026, 12, 21, 11, 0, 0, 0, time.UTC)

func testConfig(url string) config.MeteoAlarm {
	return config.MeteoAlarm{URL: url, UserAgent: "kanarche.eu collector (+https://kanarche.eu)",
		RequestTimeout: time.Second, MaxPayloadBytes: 1 << 20,
		StaleAfter: 7 * time.Minute, PollInterval: 2 * time.Minute, RetryInterval: time.Minute}
}

type alert struct {
	id, status, scope, msgType, refs, level string
	onset, expires                          string
	codes                                   []string
	bg, en                                  string
}

func base() alert {
	return alert{id: "a1", status: "Actual", scope: "Public", msgType: "Alert", level: "3; orange; Severe",
		onset: "2026-12-22T00:00:01+02:00", expires: "2026-12-23T00:00:00+02:00", codes: []string{"BG424"}, bg: "Вятър", en: "Wind"}
}

func with(change func(*alert)) string {
	a := base()
	change(&a)
	return a.json()
}

func (a alert) json() string {
	var areas []map[string]any
	for _, c := range a.codes {
		areas = append(areas, map[string]any{"areaDesc": c, "geocode": []map[string]string{{"valueName": "NUTS3", "value": c}}})
	}
	var infos []map[string]any
	for _, l := range [][2]string{{"bg", a.bg}, {"en-GB", a.en}} {
		if l[1] != "" {
			infos = append(infos, map[string]any{"language": l[0], "headline": l[1], "description": l[1] + ".", "onset": a.onset, "expires": a.expires,
				"area": areas, "parameter": []map[string]string{{"valueName": "awareness_type", "value": "1; Wind"}, {"valueName": "awareness_level", "value": a.level}}})
		}
	}
	b, err := json.Marshal(map[string]any{"uuid": a.id, "alert": map[string]any{"identifier": a.id, "sent": "2026-12-21T12:00:00+02:00",
		"status": a.status, "scope": a.scope, "msgType": a.msgType, "references": a.refs, "info": infos}})
	if err != nil {
		panic(err)
	}
	return string(b)
}

func feed(entries ...string) string { return `{"warnings":[` + strings.Join(entries, ",") + `]}` }

func fetch(t *testing.T, body string) ([]meteoalarm.Warning, error) {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(body)) }))
	defer s.Close()
	return meteoalarm.New(testConfig(s.URL)).Fetch(context.Background(), now)
}

func mustFetch(t *testing.T, body string) []meteoalarm.Warning {
	t.Helper()
	w, err := fetch(t, body)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func TestSampleFeed(t *testing.T) {
	body, err := os.ReadFile("testdata/feed.json")
	if err != nil {
		t.Fatal(err)
	}
	got := mustFetch(t, string(body))
	if len(got) != 3 {
		t.Fatalf("warnings = %d, want 3 without the green one", len(got))
	}
	want := meteoalarm.Warning{Level: 3, Slugs: []string{"kardzhali-oblast", "smolyan-oblast"},
		Sent:    time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC),
		Onset:   time.Date(2026, 12, 21, 22, 0, 1, 0, time.UTC),
		Expires: time.Date(2026, 12, 22, 22, 0, 0, 0, time.UTC),
		BG: meteoalarm.Text{Headline: "Значителни валежи и силен вятър!",
			Description: "Значителни валежи, в крайните южни райони на областта с количества над 35 mm. Силен вятър от юг-югозапад с пориви до 25 m/s."},
		EN: meteoalarm.Text{Headline: "Heavy precipitation and strong wind!",
			Description: "Heavy precipitation, with amounts exceeding 35 mm in the southernmost parts of the region. Strong SSW wind with gusts up to 25 m/s."}}
	if !reflect.DeepEqual(got[0], want) {
		t.Errorf("first = %+v\nwant %+v", got[0], want)
	}
}

func TestOnlyPublicActualAlertsAreKept(t *testing.T) {
	for name, c := range map[string]struct {
		change func(*alert)
		want   int
	}{
		"alert":    {func(*alert) {}, 1},
		"update":   {func(a *alert) { a.msgType = "Update" }, 1},
		"cancel":   {func(a *alert) { a.msgType = "Cancel" }, 0},
		"test":     {func(a *alert) { a.status = "Test" }, 0},
		"private":  {func(a *alert) { a.scope = "Private" }, 0},
		"green":    {func(a *alert) { a.level = "1; green; Minor" }, 0},
		"yellow":   {func(a *alert) { a.level = "2; yellow; Moderate" }, 1},
		"red":      {func(a *alert) { a.level = "4; red; Extreme" }, 1},
		"expired":  {func(a *alert) { a.expires = "2026-12-21T12:59:59+02:00" }, 0},
		"tomorrow": {func(a *alert) { a.onset = "2026-12-22T20:00:00+02:00" }, 1},
	} {
		if got := mustFetch(t, feed(with(c.change))); len(got) != c.want {
			t.Errorf("%s: %d warnings, want %d", name, len(got), c.want)
		}
	}
}

func TestUpdateAndCancelRemoveWhatTheyReference(t *testing.T) {
	refs := "meteoalarm@meteo.bg,a1,2026-12-21T12:00:00+02:00 meteoalarm@meteo.bg,a2,2026-12-21T12:00:00+02:00"
	old := []string{base().json(), with(func(a *alert) { a.id = "a2"; a.bg = "Дъжд" }), with(func(a *alert) { a.id = "a3"; a.bg = "Сняг" })}
	cancel := with(func(a *alert) { a.id = "b"; a.msgType = "Cancel"; a.refs = refs; a.level = "" })
	if got := mustFetch(t, feed(append([]string{cancel}, old...)...)); len(got) != 1 || got[0].BG.Headline != "Сняг" {
		t.Errorf("after a cancel: %+v, want only a3", got)
	}
	update := with(func(a *alert) { a.id = "b"; a.msgType = "Update"; a.refs = refs; a.bg = "Ново" })
	if got := mustFetch(t, feed(append(old, update)...)); len(got) != 2 {
		t.Errorf("after an update: %+v, want a3 and the update", got)
	}
	test := with(func(a *alert) { a.id = "b"; a.msgType = "Cancel"; a.status = "Test"; a.refs = refs })
	if got := mustFetch(t, feed(append(old, test)...)); len(got) != 3 {
		t.Errorf("a test cancel removed a real warning: %+v", got)
	}
}

func TestABadEntryDoesNotDropTheRest(t *testing.T) {
	bad := map[string]string{
		"not an object": `7`,
		"wrong type":    `{"alert":{"info":"x"}}`,
		"bad expiry":    with(func(a *alert) { a.expires = "soon" }),
		"no level":      with(func(a *alert) { a.level = "" }),
		"level 9":       with(func(a *alert) { a.level = "9; pink" }),
		"unknown code":  with(func(a *alert) { a.codes = []string{"BG999"} }),
		"no info":       with(func(a *alert) { a.bg, a.en = "", "" }),
	}
	for name, entry := range bad {
		if got := mustFetch(t, feed(entry, base().json())); len(got) != 1 {
			t.Errorf("%s: %d warnings, want the good one", name, len(got))
		}
		// An unreadable entry may be a warning, so "none" would be a guess.
		if got, err := fetch(t, feed(entry)); err == nil {
			t.Errorf("%s alone: %+v without an error", name, got)
		}
	}
	got := mustFetch(t, feed(with(func(a *alert) { a.codes = []string{"BG999", "BG424", "BG424", "BG311"} })))
	if len(got) != 1 || !reflect.DeepEqual(got[0].Slugs, []string{"smolyan-oblast", "vidin-oblast"}) {
		t.Errorf("unknown code beside known ones: %+v", got)
	}
}

func TestDuplicatesCollapseToTheHighestLevel(t *testing.T) {
	yellow := with(func(a *alert) { a.id = "a2"; a.level = "2; yellow; Moderate" })
	other := with(func(a *alert) { a.id = "a3"; a.codes = []string{"BG425"} })
	for _, body := range []string{feed(yellow, base().json(), other), feed(base().json(), yellow, other)} {
		if got := mustFetch(t, body); len(got) != 2 || got[0].Level != 3 || got[1].Slugs[0] != "kardzhali-oblast" {
			t.Errorf("got %+v, want one orange per province", got)
		}
	}
}

func TestAMissingLanguageFallsBack(t *testing.T) {
	wind := meteoalarm.Text{Headline: "Вятър", Description: "Вятър."}
	if got := mustFetch(t, feed(with(func(a *alert) { a.en = "" }))); got[0].EN != wind || got[0].BG != wind {
		t.Errorf("no English: %+v", got[0])
	}
	if got := mustFetch(t, feed(with(func(a *alert) { a.bg = "" }))); got[0].BG.Headline != "Wind" {
		t.Errorf("no Bulgarian: %+v", got[0])
	}
}

func TestEveryProvinceHasACode(t *testing.T) {
	raw, err := os.ReadFile("../../data/boundaries/oblasti.geojson")
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Features []struct {
			Properties struct {
				Slug string `json:"slug"`
			} `json:"properties"`
		} `json:"features"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{}
	for _, f := range file.Features {
		want[f.Properties.Slug] = true
	}
	var codes []string
	for n := 311; n <= 425; n++ {
		if d := n % 10; d >= 1 && d <= 5 {
			codes = append(codes, fmt.Sprintf("BG%d", n))
		}
	}
	got := mustFetch(t, feed(with(func(a *alert) { a.codes = codes })))
	if len(want) != 28 || len(got[0].Slugs) != 28 {
		t.Fatalf("boundaries = %d, slugs = %d, want 28", len(want), len(got[0].Slugs))
	}
	for _, s := range got[0].Slugs {
		if !want[s] {
			t.Errorf("%s has no boundary", s)
		}
	}
}

func warning(level int, onset, expires time.Time) meteoalarm.Warning {
	return meteoalarm.Warning{Level: level, Slugs: []string{"smolyan-oblast"}, Onset: onset, Expires: expires}
}

func TestCacheOrderExpiryAndStaleness(t *testing.T) {
	c := meteoalarm.NewCache(7 * time.Minute)
	if _, ok := c.Current(now); ok {
		t.Error("an empty cache is current")
	}
	var none *meteoalarm.Cache
	if _, ok := none.Current(now); ok {
		t.Error("a nil cache is current")
	}
	h := time.Hour
	c.Store([]meteoalarm.Warning{
		warning(2, now, now.Add(h)), warning(3, now.Add(2*h), now.Add(9*h)), warning(3, now.Add(h), now.Add(9*h)), warning(4, now, now.Add(time.Minute)),
	}, now)
	got, ok := c.Current(now)
	if !ok || len(got) != 4 || got[0].Level != 4 || !got[1].Onset.Equal(now.Add(h)) || got[3].Level != 2 {
		t.Errorf("order: ok=%v %+v", ok, got)
	}
	if got, ok := c.Current(now.Add(time.Minute)); !ok || len(got) != 3 {
		t.Errorf("at the expiry of the red one: ok=%v %d warnings, want 3", ok, len(got))
	}
	if _, ok := c.Current(now.Add(7 * time.Minute)); !ok {
		t.Error("data exactly stale_after old was dropped")
	}
	if _, ok := c.Current(now.Add(7*time.Minute + time.Nanosecond)); ok {
		t.Error("stale data was served")
	}
	c.Store(nil, now)
	if got, ok := c.Current(now); !ok || len(got) != 0 {
		t.Errorf("no warnings: ok=%v %d", ok, len(got))
	}
}

func TestAFailedCycleKeepsTheOldDataUntilStale(t *testing.T) {
	code, body := 200, feed(base().json())
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") != testConfig("").UserAgent {
			t.Errorf("User-Agent = %q", r.Header.Get("User-Agent"))
		}
		w.WriteHeader(code)
		_, _ = w.Write([]byte(body))
	}))
	defer s.Close()
	cache := meteoalarm.NewCache(7 * time.Minute)
	cfg := testConfig(s.URL)
	cfg.MaxPayloadBytes = 1500
	c := meteoalarm.NewCollector(cfg, cache)
	at := now
	c.SetClockForTesting(func() time.Time { return at })
	if wait := c.Cycle(context.Background()); wait != 2*time.Minute {
		t.Errorf("wait after success = %v, want poll_interval", wait)
	}
	at = now.Add(2 * time.Minute)
	for name, reply := range map[string]struct {
		code int
		body string
	}{
		"status":     {502, feed()},
		"not json":   {200, "<html>"},
		"no key":     {200, `{}`},
		"null":       {200, `{"warnings":null}`},
		"over limit": {200, feed(base().json(), base().json(), base().json())},
	} {
		code, body = reply.code, reply.body
		if wait := c.Cycle(context.Background()); wait != time.Minute {
			t.Errorf("%s: wait = %v, want retry_interval", name, wait)
		}
		if got, ok := cache.Current(at); !ok || len(got) != 1 {
			t.Errorf("%s: ok=%v %d warnings, want the old one", name, ok, len(got))
		}
	}
	if _, ok := cache.Current(now.Add(8 * time.Minute)); ok {
		t.Error("a failed fetch made old data fresh")
	}
	code, body = 200, feed()
	c.Cycle(context.Background())
	if got, ok := cache.Current(at); !ok || len(got) != 0 {
		t.Errorf("an empty feed: ok=%v %d warnings, want none and current", ok, len(got))
	}
}

func TestLoopStopsWithTheContext(t *testing.T) {
	c := meteoalarm.NewCollector(testConfig("http://127.0.0.1:1"), meteoalarm.NewCache(time.Hour))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); c.Loop(ctx) }()
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Loop did not return")
	}
}
