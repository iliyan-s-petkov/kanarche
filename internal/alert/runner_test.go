package alert

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"kanarche.eu/internal/i18n"
	"kanarche.eu/internal/push"
	"kanarche.eu/internal/store"
)

type fakeStore struct {
	mu       sync.Mutex
	subs     []store.AlertSub
	readings map[int64]map[string]store.AlertReading
}

func (f *fakeStore) ListAlerts(context.Context) ([]store.AlertSub, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]store.AlertSub(nil), f.subs...), nil
}

func (f *fakeStore) AlertReadings(context.Context, []int64) (map[int64]map[string]store.AlertReading, error) {
	return f.readings, nil
}

func (f *fakeStore) SaveAlertState(ctx context.Context, endpoint string, _ time.Time, state []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.subs {
		if f.subs[i].Endpoint == endpoint {
			f.subs[i].State = state
		}
	}
	return nil
}

func (f *fakeStore) DeleteAlert(_ context.Context, endpoint string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.subs {
		if f.subs[i].Endpoint == endpoint {
			f.subs = append(f.subs[:i], f.subs[i+1:]...)
			return nil
		}
	}
	return nil
}

type fakePusher struct {
	mu   sync.Mutex
	sent []push.Message
	do   func(ctx context.Context) error
}

func (p *fakePusher) Send(ctx context.Context, _ push.Subscription, m push.Message) error {
	if p.do != nil {
		if err := p.do(ctx); err != nil {
			return err
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.sent = append(p.sent, m)
	return nil
}

type harness struct {
	t      *testing.T
	store  *fakeStore
	pusher *fakePusher
	runner *Runner
	at     time.Time
}

func sub(endpoint, lang string) store.AlertSub {
	high := 50
	return store.AlertSub{Endpoint: endpoint, SensorID: 739, Lang: lang, Limits: map[string]store.AlertLimit{"P2": {High: &high}}, State: []byte("{}")}
}

func newHarness(t *testing.T, subs ...store.AlertSub) *harness {
	t.Helper()
	cat, err := i18n.Load()
	if err != nil {
		t.Fatal(err)
	}
	h := &harness{t: t, store: &fakeStore{subs: subs}, pusher: &fakePusher{}, at: time.Date(2026, 1, 10, 16, 0, 0, 0, time.UTC)}
	h.runner = NewRunner(h.store, h.pusher, cat, 2*time.Hour)
	h.runner.now = func() time.Time { return h.at }
	return h
}

// cycle runs once with a new reading `after` later.
func (h *harness) cycle(after time.Duration, value float64) {
	h.t.Helper()
	h.at = h.at.Add(after)
	h.store.readings = map[int64]map[string]store.AlertReading{739: {"P2": {Value: value, At: h.at, Source: "sensor.community"}}}
	h.again()
}

func (h *harness) again() {
	h.t.Helper()
	if err := h.runner.Run(context.Background()); err != nil {
		h.t.Fatal(err)
	}
}

func (h *harness) wantSent(n int) {
	h.t.Helper()
	if len(h.pusher.sent) != n {
		h.t.Fatalf("sent = %d, want %d", len(h.pusher.sent), n)
	}
}

const step5 = 5 * time.Minute

func TestRunSendsAfterTwoReadings(t *testing.T) {
	h := newHarness(t, sub("e1", "bg"), sub("e2", "en"))
	h.cycle(step5, 10)
	h.cycle(step5, 62)
	h.again() // the same reading must not count twice
	h.wantSent(0)
	h.cycle(step5, 62)
	h.wantSent(2)
	h.cycle(step5, 63)
	h.wantSent(2)

	got := map[string]map[string]string{}
	for _, m := range h.pusher.sent {
		var p map[string]string
		if err := json.Unmarshal(m.Payload, &p); err != nil {
			t.Fatal(err)
		}
		if m.Topic != "P2" || m.TTL != time.Hour {
			t.Errorf("message = %+v", m)
		}
		got[p["url"]] = p
	}
	for url, want := range map[string][2]string{
		"/#sensor=739":    {"ФПЧ2.5 се покачи над 50 µg/m³", "Сензор 739: 62,0 µg/m³ в 18:15 ч."},
		"/en/#sensor=739": {"PM2.5 rose above 50 µg/m³", "Sensor 739: 62.0 µg/m³ at 18:15"},
	} {
		p := got[url]
		if p["title"] != want[0] || p["body"] != want[1] || p["tag"] != "P2" {
			t.Errorf("%s: %v", url, p)
		}
	}
}

func TestLowAlertText(t *testing.T) {
	low := 15
	s := sub("e1", "bg")
	s.Limits = map[string]store.AlertLimit{"P2": {Low: &low}}
	h := newHarness(t, s)
	h.cycle(step5, 30)
	h.cycle(step5, 11)
	h.cycle(step5, 11)
	h.wantSent(1)
	if got := string(h.pusher.sent[0].Payload); !strings.Contains(got, "ФПЧ2.5 спадна под 15 µg/m³") {
		t.Errorf("payload = %s", got)
	}
}

func TestSilenceRestartsTheStreak(t *testing.T) {
	h := newHarness(t, sub("e1", "bg"))
	h.cycle(step5, 10)
	h.cycle(step5, 62)
	h.cycle(5*time.Hour, 62)
	h.wantSent(0)
	h.cycle(step5, 62)
	h.wantSent(1)
}

func TestOfficialStationNeedsOneReading(t *testing.T) {
	h := newHarness(t, sub("e1", "bg"))
	for _, v := range []float64{10, 62} {
		h.at = h.at.Add(time.Hour)
		h.store.readings = map[int64]map[string]store.AlertReading{739: {"P2": {Value: v, At: h.at, Source: "eea"}}}
		h.again()
	}
	h.wantSent(1)
}

func TestFailedSendIsRetriedOnce(t *testing.T) {
	var logs bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	defer slog.SetDefault(old)

	h := newHarness(t, sub("secret-endpoint", "bg"))
	h.cycle(step5, 10)
	h.cycle(step5, 62)
	h.pusher.do = func(context.Context) error { return errors.New("push: host x: status 500") }
	h.cycle(step5, 62)
	h.wantSent(0)
	h.pusher.do = nil
	h.again()
	h.wantSent(1)
	h.again()
	h.cycle(step5, 62)
	h.wantSent(1)
	if !strings.Contains(logs.String(), "status 500") || strings.Contains(logs.String(), "secret-endpoint") {
		t.Errorf("logs = %s", logs.String())
	}
}

func TestGoneDeletesTheRow(t *testing.T) {
	h := newHarness(t, sub("e1", "bg"))
	h.cycle(step5, 10)
	h.cycle(step5, 62)
	h.pusher.do = func(context.Context) error { return push.ErrGone }
	h.cycle(step5, 62)
	if len(h.store.subs) != 0 {
		t.Errorf("rows = %d", len(h.store.subs))
	}
}

func TestQuietHoursHoldTheAlert(t *testing.T) {
	s := sub("e1", "bg")
	from, to := 18*60, 19*60
	s.QuietFrom, s.QuietTo = &from, &to
	h := newHarness(t, s) // 18:00 in Sofia
	h.cycle(step5, 10)
	h.cycle(step5, 62)
	h.cycle(step5, 62)
	h.wantSent(0)
	h.cycle(time.Hour, 62)
	h.wantSent(1)
}

func TestSendConcurrencyIsCappedAndStateSurvivesCancel(t *testing.T) {
	var subs []store.AlertSub
	for i := range 30 {
		subs = append(subs, sub(fmt.Sprint(i), "bg"))
	}
	h := newHarness(t, subs...)
	h.cycle(step5, 10)
	h.cycle(step5, 62)

	var mu sync.Mutex
	running, peak := 0, 0
	h.pusher.do = func(context.Context) error {
		mu.Lock()
		running++
		peak = max(peak, running)
		mu.Unlock()
		time.Sleep(5 * time.Millisecond)
		mu.Lock()
		running--
		mu.Unlock()
		return nil
	}
	h.cycle(step5, 62)
	h.wantSent(30)
	if peak > 8 || peak < 2 {
		t.Errorf("peak = %d", peak)
	}

	// A send that succeeds as the run is cancelled must still be recorded.
	h = newHarness(t, sub("e1", "bg"))
	h.cycle(step5, 10)
	h.cycle(step5, 62)
	ctx, cancel := context.WithCancel(context.Background())
	h.pusher.do = func(context.Context) error { cancel(); return nil }
	h.at = h.at.Add(step5)
	h.store.readings[739]["P2"] = store.AlertReading{Value: 62, At: h.at, Source: "sensor.community"}
	if err := h.runner.Run(ctx); err != nil {
		t.Fatal(err)
	}
	h.pusher.do = nil
	h.again()
	h.wantSent(1)
}

func TestNotifyNeverBlocksAndLoopStops(t *testing.T) {
	h := newHarness(t, sub("e1", "bg"))
	h.cycle(step5, 10)
	h.cycle(step5, 62)
	h.at = h.at.Add(step5)
	h.store.readings[739]["P2"] = store.AlertReading{Value: 62, At: h.at, Source: "sensor.community"}
	sending := make(chan struct{})
	h.pusher.do = func(ctx context.Context) error {
		close(sending)
		<-ctx.Done() // a hung push service
		return ctx.Err()
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); h.runner.Loop(ctx) }()
	h.runner.Notify()
	<-sending
	start := time.Now()
	for range 100 {
		h.runner.Notify()
	}
	if time.Since(start) > time.Second {
		t.Error("Notify blocked")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Loop did not stop")
	}
}

func TestOfficialStationIsNamed(t *testing.T) {
	bg, en := sub("e1", "bg"), sub("e2", "en")
	bg.Station, en.Station = "Младост", "Mladost"
	h := newHarness(t, bg, en)
	h.cycle(step5, 10)
	h.cycle(step5, 62)
	h.cycle(step5, 62)
	h.wantSent(2)
	all := string(h.pusher.sent[0].Payload) + string(h.pusher.sent[1].Payload)
	for _, want := range []string{"Младост: 62,0 µg/m³ в 18:15 ч.", "Mladost: 62.0 µg/m³ at 18:15"} {
		if !strings.Contains(all, want) {
			t.Errorf("payloads %s lack %q", all, want)
		}
	}
	if got := string(TestMessage(h.runner.cat, "bg", 9000000001, "Младост").Payload); !strings.Contains(got, "Известията за Младост работят.") {
		t.Errorf("test message %s", got)
	}
}
