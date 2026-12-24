package upstream

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// retryServer counts requests and hands each one its 1-based number.
func retryServer(t *testing.T, h func(n int32, w http.ResponseWriter)) (*Client, *atomic.Int32) {
	t.Helper()
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h(calls.Add(1), w)
	}))
	t.Cleanup(srv.Close)
	c := New(testUpstreamConfig(srv.URL))
	c.retryPause = time.Millisecond
	return c, &calls
}

func TestFetchRetriesOnceThenSucceeds(t *testing.T) {
	firstAttempt := map[string]func(w http.ResponseWriter){
		"dropped connection": func(w http.ResponseWriter) { panic(http.ErrAbortHandler) },
		"503":                func(w http.ResponseWriter) { w.WriteHeader(http.StatusServiceUnavailable) },
		"body breaks off": func(w http.ResponseWriter) {
			w.Header().Set("Content-Length", "100")
			w.Write([]byte("["))
		},
	}
	for name, fail := range firstAttempt {
		t.Run(name, func(t *testing.T) {
			c, calls := retryServer(t, func(n int32, w http.ResponseWriter) {
				if n == 1 {
					fail(w)
					return
				}
				w.Write([]byte("[]"))
			})
			if _, err := c.Fetch(context.Background()); err != nil {
				t.Fatalf("Fetch: %v", err)
			}
			if got := calls.Load(); got != 2 {
				t.Errorf("requests = %d, want 2", got)
			}
		})
	}
}

func TestFetchDoesNotRetry(t *testing.T) {
	cases := map[string]func(w http.ResponseWriter){
		"403":          func(w http.ResponseWriter) { w.WriteHeader(http.StatusForbidden) },
		"404":          func(w http.ResponseWriter) { w.WriteHeader(http.StatusNotFound) },
		"429":          func(w http.ResponseWriter) { w.WriteHeader(http.StatusTooManyRequests) },
		"decode error": func(w http.ResponseWriter) { w.Write([]byte("not json")) },
		"oversized":    func(w http.ResponseWriter) { w.Write([]byte("[" + strings.Repeat(" ", 2048) + "]")) },
	}
	for name, respond := range cases {
		t.Run(name, func(t *testing.T) {
			c, calls := retryServer(t, func(_ int32, w http.ResponseWriter) { respond(w) })
			c.maxPayload = 1024
			if _, err := c.Fetch(context.Background()); err == nil {
				t.Fatal("Fetch succeeded, want error")
			}
			if got := calls.Load(); got != 1 {
				t.Errorf("requests = %d, want 1", got)
			}
		})
	}
}

func TestFetchGivesUpAfterTwoAttempts(t *testing.T) {
	c, calls := retryServer(t, func(_ int32, w http.ResponseWriter) { w.WriteHeader(http.StatusBadGateway) })
	_, err := c.Fetch(context.Background())
	if err == nil || err.Error() != "upstream: status 502" {
		t.Fatalf("err = %v, want upstream: status 502", err)
	}
	if got := calls.Load(); got != 2 {
		t.Errorf("requests = %d, want 2", got)
	}
}

func TestFetchCancelledDuringPause(t *testing.T) {
	c, calls := retryServer(t, func(_ int32, w http.ResponseWriter) { w.WriteHeader(http.StatusBadGateway) })
	c.retryPause = time.Hour
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	time.AfterFunc(200*time.Millisecond, cancel)

	done := make(chan error, 1)
	go func() {
		_, err := c.Fetch(ctx)
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Error("Fetch succeeded, want error")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Fetch did not return after cancel")
	}
	if got := calls.Load(); got != 1 {
		t.Errorf("requests = %d, want 1", got)
	}
}

// A poll interval too short for two timeouts and the pause turns the retry off.
func TestNewRetryNeedsRoomInPollInterval(t *testing.T) {
	cfg := testUpstreamConfig("http://example.invalid")
	cfg.RequestTimeout = 30 * time.Second
	if got := New(cfg).retryPause; got != retryPause {
		t.Errorf("5m poll: retryPause = %v, want %v", got, retryPause)
	}
	cfg.PollInterval = 30 * time.Second
	if got := New(cfg).retryPause; got != 0 {
		t.Errorf("30s poll: retryPause = %v, want 0", got)
	}
}
