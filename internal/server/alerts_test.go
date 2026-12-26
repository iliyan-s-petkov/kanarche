package server_test

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"kanarche.eu/internal/config"
	"kanarche.eu/internal/i18n"
	"kanarche.eu/internal/push"
	"kanarche.eu/internal/server"
	"kanarche.eu/internal/snapshot"
	"kanarche.eu/internal/store"
)

type noAlerts struct{}

func (noAlerts) SaveAlert(context.Context, store.AlertSub, string) error { return nil }
func (noAlerts) DeleteAlert(context.Context, string) error               { return nil }
func (noAlerts) GetAlert(context.Context, string) (store.AlertSub, bool, error) {
	return store.AlertSub{}, false, nil
}
func (noAlerts) Send(context.Context, push.Subscription, push.Message) error { return nil }

// The whole chain lets a same-origin DELETE through and grants no other origin
// the preflight a browser needs before it may send one.
func TestAlertsThroughTheChain(t *testing.T) {
	cat, err := i18n.Load()
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	private, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	same := "http://" + ln.Addr().String()
	cfg := testConfig(t)
	cfg.Listen.BaseURL = same
	srv, err := server.New(server.Options{
		Config: cfg, Catalogue: cat, Snapshots: snapshot.NewHolder(cfg.Series, config.Wind{}),
		Alerts: noAlerts{}, Push: noAlerts{}, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		PublicListener: ln, PrivateListener: private,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- srv.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })

	client := &http.Client{Timeout: 5 * time.Second}
	do := func(method, origin, body string) *http.Response {
		r, err := http.NewRequest(method, same+"/api/v1/alerts", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Origin", origin)
		r.Header.Set("Content-Type", "application/json")
		res, err := client.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res
	}
	if got := do(http.MethodDelete, same, `{"endpoint":"x"}`); got.StatusCode != http.StatusNoContent {
		t.Errorf("same-origin DELETE: status %d", got.StatusCode)
	}
	for _, o := range []string{same, "https://evil.example"} {
		got := do(http.MethodOptions, o, "")
		if got.StatusCode != http.StatusMethodNotAllowed || got.Header.Get("Access-Control-Allow-Methods") != "" {
			t.Errorf("preflight from %s: status %d, Allow-Methods %q", o, got.StatusCode, got.Header.Get("Access-Control-Allow-Methods"))
		}
	}
}
