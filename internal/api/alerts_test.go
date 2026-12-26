package api_test

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"kanarche.eu/internal/api"
	"kanarche.eu/internal/i18n"
	"kanarche.eu/internal/push"
	"kanarche.eu/internal/store"
)

type alertStub struct {
	saved    []store.AlertSub
	replaced string
	deleted  []string
	row      *store.AlertSub
	saveErr  error
}

func (s *alertStub) SaveAlert(_ context.Context, a store.AlertSub, replaces string) error {
	s.saved, s.replaced = append(s.saved, a), replaces
	return s.saveErr
}

func (s *alertStub) DeleteAlert(_ context.Context, endpoint string) error {
	s.deleted = append(s.deleted, endpoint)
	return nil
}

func (s *alertStub) GetAlert(context.Context, string) (store.AlertSub, bool, error) {
	if s.row == nil {
		return store.AlertSub{}, false, nil
	}
	return *s.row, true, nil
}

type pushStub struct {
	sent []push.Message
	err  error
}

func (p *pushStub) Send(_ context.Context, _ push.Subscription, m push.Message) error {
	p.sent = append(p.sent, m)
	return p.err
}

const testEndpoint = "https://fcm.googleapis.com/fcm/send/abc"

func alertDeps(t *testing.T, st *alertStub, p *pushStub) (api.Deps, string) {
	t.Helper()
	cat, err := i18n.Load()
	if err != nil {
		t.Fatal(err)
	}
	d := deps(t, fixture(t))
	d.Alerts, d.Push, d.Catalogue = st, p, cat
	d.AlertLimiter = api.NewAlertLimiter(d.Config)
	u, err := url.Parse(d.Config.Listen.BaseURL)
	if err != nil {
		t.Fatal(err)
	}
	return d, u.Scheme + "://" + u.Host
}

func p256dhKey(t *testing.T) string {
	t.Helper()
	k, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return base64.RawURLEncoding.EncodeToString(k.PublicKey().Bytes())
}

func putBody(t *testing.T) string {
	t.Helper()
	return `{"endpoint":"` + testEndpoint + `","p256dh":"` + p256dhKey(t) + `","auth":"` +
		base64.RawURLEncoding.EncodeToString(make([]byte, 16)) +
		`","sensorId":7,"lang":"bg","limits":{"P2":{"high":50,"low":15},"P1":{"high":80}},` +
		`"quiet":{"from":"22:00","to":"07:00"},"replaces":"https://fcm.googleapis.com/fcm/send/old"}`
}

func alertReq(method, path, body string, headers ...string) *http.Request {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.RemoteAddr = "192.0.2.9:41000"
	r.Header.Set("Content-Type", "application/json")
	for i := 0; i+1 < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}
	return r
}

func serveAlert(d api.Deps, r *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	api.NewRouter(d).ServeHTTP(w, r)
	return w
}

func TestAlertPutSaves(t *testing.T) {
	st := &alertStub{}
	d, origin := alertDeps(t, st, &pushStub{})
	w := serveAlert(d, alertReq("PUT", "/api/v1/alerts", putBody(t), "Origin", origin, "Sec-Fetch-Site", "same-origin"))
	if w.Code != http.StatusNoContent || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("status %d, Cache-Control %q: %s", w.Code, w.Header().Get("Cache-Control"), w.Body)
	}
	a := st.saved[0]
	if a.Endpoint != testEndpoint || a.SensorID != 7 || a.Lang != "bg" || len(a.P256dh) != 65 || len(a.Auth) != 16 {
		t.Errorf("saved %+v", a)
	}
	if *a.Limits["P2"].High != 50 || *a.Limits["P2"].Low != 15 || a.Limits["P1"].Low != nil {
		t.Errorf("limits %+v", a.Limits)
	}
	if *a.QuietFrom != 22*60 || *a.QuietTo != 7*60 || st.replaced != "https://fcm.googleapis.com/fcm/send/old" {
		t.Errorf("quiet %d-%d, replaces %q", *a.QuietFrom, *a.QuietTo, st.replaced)
	}
}

func TestAlertPutRefusesBadInput(t *testing.T) {
	good := putBody(t)
	swap := func(old, new string) string {
		if !strings.Contains(good, old) {
			t.Fatalf("fixture lost %q", old)
		}
		return strings.Replace(good, old, new, 1)
	}
	offCurve := base64.RawURLEncoding.EncodeToString(append([]byte{4}, make([]byte, 64)...))
	cases := map[string]string{
		"not json":       "{",
		"two documents":  good + "{}",
		"unknown field":  swap(`"sensorId":7`, `"sensorId":7,"extra":1`),
		"too large":      swap(`"lang":"bg"`, `"lang":"`+strings.Repeat("x", 5000)+`"`),
		"foreign host":   swap(testEndpoint, "https://evil.example/x"),
		"off curve key":  `{"endpoint":"` + testEndpoint + `","p256dh":"` + offCurve + `","auth":"AAAAAAAAAAAAAAAAAAAAAA","sensorId":7,"lang":"bg","limits":{"P2":{"high":50}}}`,
		"short auth":     swap(`"auth":"AAAAAAAAAAAAAAAAAAAAAA"`, `"auth":"AAAA"`),
		"no sensor":      swap(`"sensorId":7`, `"sensorId":0`),
		"unknown lang":   swap(`"lang":"bg"`, `"lang":"xx"`),
		"no limits":      swap(`{"P2":{"high":50,"low":15},"P1":{"high":80}}`, `{}`),
		"empty metric":   swap(`{"high":80}`, `{}`),
		"unknown metric": swap(`"P1"`, `"O3"`),
		"zero limit":     swap(`"high":80`, `"high":0`),
		"limit too high": swap(`"high":80`, `"high":501`),
		"fraction":       swap(`"high":80`, `"high":80.5`),
		"low not below":  swap(`"low":15`, `"low":50`),
		"bad clock":      swap(`"from":"22:00"`, `"from":"25:00"`),
		"empty window":   swap(`"from":"22:00"`, `"from":"07:00"`),
		"half window":    swap(`,"to":"07:00"`, ``),
	}
	for name, body := range cases {
		st := &alertStub{}
		d, _ := alertDeps(t, st, &pushStub{})
		if w := serveAlert(d, alertReq("PUT", "/api/v1/alerts", body)); w.Code != http.StatusBadRequest || len(st.saved) != 0 {
			t.Errorf("%s: status %d, saved %d", name, w.Code, len(st.saved))
		}
	}
}

func TestAlertRequestsMustBeSameOriginJSON(t *testing.T) {
	routes := [][2]string{{"PUT", "/api/v1/alerts"}, {"DELETE", "/api/v1/alerts"}, {"POST", "/api/v1/alerts/test"}}
	cases := []struct {
		header, value string
		want          int
	}{
		{"Origin", "https://evil.example", http.StatusForbidden},
		{"Origin", "null", http.StatusForbidden},
		{"Sec-Fetch-Site", "cross-site", http.StatusForbidden},
		{"Sec-Fetch-Site", "same-site", http.StatusForbidden},
		{"Content-Type", "text/plain", http.StatusUnsupportedMediaType},
		{"Content-Type", "", http.StatusUnsupportedMediaType},
	}
	for _, route := range routes {
		for _, c := range cases {
			st, p := &alertStub{row: &store.AlertSub{}}, &pushStub{}
			d, _ := alertDeps(t, st, p)
			w := serveAlert(d, alertReq(route[0], route[1], putBody(t), c.header, c.value))
			if w.Code != c.want || len(st.saved)+len(st.deleted)+len(p.sent) != 0 {
				t.Errorf("%s %s with %s=%q: status %d, want %d", route[0], route[1], c.header, c.value, w.Code, c.want)
			}
		}
	}
}

func TestAlertStoreRefusals(t *testing.T) {
	for err, want := range map[error]int{
		store.ErrUnknownSensor: http.StatusBadRequest,
		store.ErrAlertsFull:    http.StatusServiceUnavailable,
		errors.New("boom"):     http.StatusInternalServerError,
	} {
		d, _ := alertDeps(t, &alertStub{saveErr: err}, &pushStub{})
		if w := serveAlert(d, alertReq("PUT", "/api/v1/alerts", putBody(t))); w.Code != want {
			t.Errorf("%v: status %d, want %d", err, w.Code, want)
		}
	}
}

func TestAlertDelete(t *testing.T) {
	st := &alertStub{}
	d, _ := alertDeps(t, st, &pushStub{})
	w := serveAlert(d, alertReq("DELETE", "/api/v1/alerts", `{"endpoint":"`+testEndpoint+`"}`))
	if w.Code != http.StatusNoContent || len(st.deleted) != 1 || st.deleted[0] != testEndpoint {
		t.Fatalf("status %d, deleted %v", w.Code, st.deleted)
	}
	if w := serveAlert(d, alertReq("DELETE", "/api/v1/alerts", `{}`)); w.Code != http.StatusBadRequest {
		t.Errorf("no endpoint: status %d", w.Code)
	}
}

func TestAlertTestSend(t *testing.T) {
	body := `{"endpoint":"` + testEndpoint + `"}`
	row := &store.AlertSub{Endpoint: testEndpoint, SensorID: 7, Lang: "bg"}
	for _, c := range []struct {
		name          string
		row           *store.AlertSub
		err           error
		want, deleted int
	}{
		{"sent", row, nil, http.StatusNoContent, 0},
		{"no row", nil, nil, http.StatusNotFound, 0},
		{"refused", row, errors.New("status 500"), http.StatusBadGateway, 0},
		{"gone", row, push.ErrGone, http.StatusBadGateway, 1},
	} {
		st, p := &alertStub{row: c.row}, &pushStub{err: c.err}
		d, _ := alertDeps(t, st, p)
		w := serveAlert(d, alertReq("POST", "/api/v1/alerts/test", body))
		if w.Code != c.want || len(st.deleted) != c.deleted {
			t.Errorf("%s: status %d, deleted %d", c.name, w.Code, len(st.deleted))
		}
		if strings.Contains(w.Body.String(), "fcm.googleapis.com") {
			t.Errorf("%s: response names the endpoint", c.name)
		}
	}
}

func TestAlertsFailClosed(t *testing.T) {
	for name, strip := range map[string]func(*api.Deps){
		"store":     func(d *api.Deps) { d.Alerts = nil },
		"push":      func(d *api.Deps) { d.Push = nil },
		"limiter":   func(d *api.Deps) { d.AlertLimiter = nil },
		"catalogue": func(d *api.Deps) { d.Catalogue = nil },
	} {
		d, _ := alertDeps(t, &alertStub{}, &pushStub{})
		strip(&d)
		if w := serveAlert(d, alertReq("PUT", "/api/v1/alerts", putBody(t))); w.Code != http.StatusServiceUnavailable {
			t.Errorf("without %s: status %d", name, w.Code)
		}
	}
}

func TestAlertsRateLimited(t *testing.T) {
	d, _ := alertDeps(t, &alertStub{}, &pushStub{})
	h := api.NewRouter(d)
	var last *httptest.ResponseRecorder
	for range int(d.Config.RateLimit.Alerts.Burst) + 1 {
		last = httptest.NewRecorder()
		h.ServeHTTP(last, alertReq("DELETE", "/api/v1/alerts", `{"endpoint":"x"}`))
	}
	if last.Code != http.StatusTooManyRequests || last.Header().Get("Retry-After") == "" {
		t.Errorf("status %d, Retry-After %q", last.Code, last.Header().Get("Retry-After"))
	}
}
