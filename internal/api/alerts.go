package api

import (
	"context"
	"crypto/ecdh"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"kanarche.eu/internal/alert"
	"kanarche.eu/internal/config"
	"kanarche.eu/internal/httpx"
	"kanarche.eu/internal/push"
	"kanarche.eu/internal/ratelimit"
	"kanarche.eu/internal/store"
)

// AlertStore is what the alert routes need from the database.
type AlertStore interface {
	SaveAlert(ctx context.Context, a store.AlertSub, replaces string) error
	DeleteAlert(ctx context.Context, endpoint string) error
	GetAlert(ctx context.Context, endpoint string) (store.AlertSub, bool, error)
}

// NewAlertLimiter builds the per-client bucket for the alert routes. The caller
// owns its evictor.
func NewAlertLimiter(cfg config.Config) *ratelimit.Limiter {
	return ratelimit.New(cfg.RateLimit.Alerts, cfg.RateLimit.ShardCount)
}

const (
	maxAlertBody = 4 << 10
	maxLimit     = 500
)

// The endpoint and keys are personal data: nothing here logs or returns them.

// alertRoute runs h only for a same-origin JSON request within the limit, with
// the body decoded into v.
func alertRoute[T any](d Deps, h func(w http.ResponseWriter, r *http.Request, v T)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if d.Alerts == nil || d.Push == nil || d.AlertLimiter == nil || d.Catalogue == nil {
			writeError(w, http.StatusServiceUnavailable, "unavailable", "Alerts are not available.")
			return
		}
		if ok, retryAfter := d.AlertLimiter.Allow(httpx.BucketKeyFrom(r.Context())); !ok {
			w.Header().Set("Retry-After", strconv.Itoa(max(int(retryAfter.Seconds()), 1)))
			writeError(w, http.StatusTooManyRequests, "rate_limited", "Too many requests. Please slow down.")
			return
		}
		if !d.sameOrigin(r) {
			writeError(w, http.StatusForbidden, "forbidden", "Alerts can only be changed from this site.")
			return
		}
		if t, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || t != "application/json" {
			writeError(w, http.StatusUnsupportedMediaType, "unsupported_media_type", "Send application/json.")
			return
		}
		var v T
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxAlertBody))
		dec.DisallowUnknownFields()
		// The second Decode refuses anything after the first document.
		if dec.Decode(&v) != nil || dec.Decode(new(json.RawMessage)) != io.EOF {
			badAlert(w)
			return
		}
		h(w, r, v)
	}
}

// sameOrigin lets a client that sends neither header through: only a browser
// can be steered into a cross-site request, and browsers send them.
func (d Deps) sameOrigin(r *http.Request) bool {
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" {
		return false
	}
	o := r.Header.Get("Origin")
	if o == "" {
		return true
	}
	base, err := url.Parse(d.Config.Listen.BaseURL)
	return err == nil && o == base.Scheme+"://"+base.Host
}

func badAlert(w http.ResponseWriter) {
	writeError(w, http.StatusBadRequest, "bad_request", "The alert settings are not valid.")
}

func alertFailed(w http.ResponseWriter, err error) {
	slog.Error("alert request failed", "error", err)
	writeError(w, http.StatusInternalServerError, "internal", "Something went wrong.")
}

type alertPut struct {
	Endpoint string                      `json:"endpoint"`
	P256dh   string                      `json:"p256dh"`
	Auth     string                      `json:"auth"`
	SensorID int64                       `json:"sensorId"`
	Lang     string                      `json:"lang"`
	Limits   map[string]store.AlertLimit `json:"limits"`
	Quiet    *struct {
		From string `json:"from"`
		To   string `json:"to"`
	} `json:"quiet"`
	Replaces string `json:"replaces"`
}

func (d Deps) handleAlertPut(w http.ResponseWriter, r *http.Request, in alertPut) {
	a := store.AlertSub{Endpoint: in.Endpoint, SensorID: in.SensorID, Lang: in.Lang, Limits: in.Limits}
	var errKey, errAuth error
	a.P256dh, errKey = decodeKey(in.P256dh)
	a.Auth, errAuth = decodeKey(in.Auth)
	if errKey == nil {
		_, errKey = ecdh.P256().NewPublicKey(a.P256dh)
	}
	ok := errKey == nil && errAuth == nil && len(a.Auth) == 16 &&
		push.ValidEndpoint(a.Endpoint) && a.SensorID > 0 &&
		slices.Contains(d.Catalogue.Languages(), a.Lang) && validLimits(a.Limits)
	if ok && in.Quiet != nil {
		from, okFrom := minuteOfDay(in.Quiet.From)
		to, okTo := minuteOfDay(in.Quiet.To)
		ok = okFrom && okTo && from != to
		a.QuietFrom, a.QuietTo = &from, &to
	}
	if !ok {
		badAlert(w)
		return
	}
	switch err := d.Alerts.SaveAlert(r.Context(), a, in.Replaces); {
	case errors.Is(err, store.ErrUnknownSensor):
		badAlert(w)
	case errors.Is(err, store.ErrAlertsFull):
		slog.Warn("alert table is full")
		writeError(w, http.StatusServiceUnavailable, "full", "No more alerts can be added.")
	case err != nil:
		alertFailed(w, err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// decodeKey takes base64url with or without padding.
func decodeKey(s string) ([]byte, error) {
	return base64.RawURLEncoding.DecodeString(strings.TrimRight(s, "="))
}

func validLimits(limits map[string]store.AlertLimit) bool {
	inRange := func(v *int) bool { return v == nil || (*v >= 1 && *v <= maxLimit) }
	for metric, l := range limits {
		if (metric != "P1" && metric != "P2") || (l.High == nil && l.Low == nil) ||
			!inRange(l.High) || !inRange(l.Low) ||
			(l.High != nil && l.Low != nil && *l.Low >= *l.High) {
			return false
		}
	}
	return len(limits) > 0
}

func minuteOfDay(s string) (int, bool) {
	t, err := time.Parse("15:04", s)
	return t.Hour()*60 + t.Minute(), err == nil
}

type alertRef struct {
	Endpoint string `json:"endpoint"`
}

func (d Deps) handleAlertDelete(w http.ResponseWriter, r *http.Request, in alertRef) {
	if in.Endpoint == "" {
		badAlert(w)
		return
	}
	if err := d.Alerts.DeleteAlert(r.Context(), in.Endpoint); err != nil {
		alertFailed(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (d Deps) handleAlertTest(w http.ResponseWriter, r *http.Request, in alertRef) {
	a, found, err := d.Alerts.GetAlert(r.Context(), in.Endpoint)
	if err != nil {
		alertFailed(w, err)
		return
	}
	if !found {
		writeError(w, http.StatusNotFound, "not_found", "There are no alerts for this device.")
		return
	}
	err = d.Push.Send(r.Context(), push.Subscription{Endpoint: a.Endpoint, P256dh: a.P256dh, Auth: a.Auth},
		alert.TestMessage(d.Catalogue, a.Lang, a.SensorID, a.Station))
	if err == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if errors.Is(err, push.ErrGone) {
		if err := d.Alerts.DeleteAlert(r.Context(), a.Endpoint); err != nil {
			slog.Error("alert delete failed", "error", err)
		}
	} else {
		slog.Warn("alert test push failed", "error", err)
	}
	writeError(w, http.StatusBadGateway, "bad_gateway", "The push service refused the message.")
}
