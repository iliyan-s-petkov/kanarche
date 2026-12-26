// Package meteoalarm holds the NIMH weather warnings from the MeteoAlarm feed.
package meteoalarm

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"kanarche.eu/internal/config"
)

// provinces maps the feed's NUTS3 codes to area slugs.
var provinces = map[string]string{
	"BG311": "vidin-oblast", "BG312": "montana-oblast", "BG313": "vratsa-oblast", "BG314": "pleven-oblast", "BG315": "lovech-oblast",
	"BG321": "veliko-tarnovo-oblast", "BG322": "gabrovo-oblast", "BG323": "ruse-oblast", "BG324": "razgrad-oblast", "BG325": "silistra-oblast",
	"BG331": "varna-oblast", "BG332": "dobrich-oblast", "BG333": "shumen-oblast", "BG334": "targovishte-oblast",
	"BG341": "burgas-oblast", "BG342": "sliven-oblast", "BG343": "yambol-oblast", "BG344": "stara-zagora-oblast",
	"BG411": "sofia-grad-oblast", "BG412": "sofiyska-oblast", "BG413": "blagoevgrad-oblast", "BG414": "pernik-oblast", "BG415": "kyustendil-oblast",
	"BG421": "plovdiv-oblast", "BG422": "haskovo-oblast", "BG423": "pazardzhik-oblast", "BG424": "smolyan-oblast", "BG425": "kardzhali-oblast",
}

type Client struct {
	cfg  config.MeteoAlarm
	http *http.Client
}

func New(cfg config.MeteoAlarm) *Client {
	return &Client{cfg: cfg, http: &http.Client{Timeout: cfg.RequestTimeout}}
}

// Fetch returns the yellow, orange and red warnings that have not expired at now.
func (c *Client) Fetch(ctx context.Context, now time.Time) ([]Warning, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.cfg.URL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", c.cfg.UserAgent)

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("meteoalarm: fetch: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("meteoalarm: status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, c.cfg.MaxPayloadBytes+1))
	if err != nil {
		return nil, fmt.Errorf("meteoalarm: read body: %w", err)
	}
	if int64(len(body)) > c.cfg.MaxPayloadBytes {
		return nil, fmt.Errorf("meteoalarm: body is over %d bytes", c.cfg.MaxPayloadBytes)
	}
	return parse(body, now)
}

type named struct {
	Name  string `json:"valueName"`
	Value string `json:"value"`
}

type capInfo struct {
	Language    string `json:"language"`
	Headline    string `json:"headline"`
	Description string `json:"description"`
	Effective   string `json:"effective"`
	Onset       string `json:"onset"`
	Expires     string `json:"expires"`
	Area        []struct {
		Geocode []named `json:"geocode"`
	} `json:"area"`
	Parameter []named `json:"parameter"`
}

type capAlert struct {
	Identifier string    `json:"identifier"`
	Sent       string    `json:"sent"`
	Status     string    `json:"status"`
	Scope      string    `json:"scope"`
	MsgType    string    `json:"msgType"`
	References string    `json:"references"`
	Info       []capInfo `json:"info"`
}

func parse(payload []byte, now time.Time) ([]Warning, error) {
	var file struct {
		Warnings []json.RawMessage `json:"warnings"`
	}
	if err := json.Unmarshal(payload, &file); err != nil {
		return nil, fmt.Errorf("meteoalarm: decode: %w", err)
	}
	if file.Warnings == nil {
		return nil, errors.New("meteoalarm: no warnings key")
	}

	skipped := 0
	skip := func(id string, err error) {
		skipped++
		slog.Warn("meteoalarm: entry skipped", "id", id, "error", err)
	}
	var alerts []capAlert
	replaced := map[string]bool{}
	for _, raw := range file.Warnings {
		var e struct {
			Alert capAlert `json:"alert"`
		}
		if err := json.Unmarshal(raw, &e); err != nil {
			skip("", err)
			continue
		}
		a := e.Alert
		if a.Status != "Actual" || a.Scope != "Public" {
			continue
		}
		if a.MsgType == "Update" || a.MsgType == "Cancel" {
			// CAP references: "sender,identifier,sent" groups split by spaces.
			for _, ref := range strings.Fields(a.References) {
				if parts := strings.Split(ref, ","); len(parts) == 3 {
					replaced[parts[1]] = true
				}
			}
		}
		if a.MsgType == "Update" || a.MsgType == "Alert" {
			alerts = append(alerts, a)
		}
	}

	var out []Warning
	for _, a := range alerts {
		if replaced[a.Identifier] {
			continue
		}
		w, err := a.warning()
		if err != nil {
			skip(a.Identifier, err)
			continue
		}
		if w.Level > 1 && w.Expires.After(now) {
			out = merge(out, w)
		}
	}
	// A skipped entry may be a warning, so an empty answer would be a false all-clear.
	if len(out) == 0 && skipped > 0 {
		return nil, fmt.Errorf("meteoalarm: %d unreadable entries and no warnings", skipped)
	}
	return out, nil
}

// merge folds the feed's copies of one warning, one per hazard type, into the highest level.
func merge(all []Warning, w Warning) []Warning {
	for i, o := range all {
		if o.BG == w.BG && o.EN == w.EN && o.Onset.Equal(w.Onset) && o.Expires.Equal(w.Expires) && slices.Equal(o.Slugs, w.Slugs) {
			all[i].Level = max(o.Level, w.Level)
			if w.Sent.After(o.Sent) {
				all[i].Sent = w.Sent
			}
			return all
		}
	}
	return append(all, w)
}

// warning joins the alert's language versions. They repeat the same level, times and areas.
func (a capAlert) warning() (Warning, error) {
	var w Warning
	if len(a.Info) == 0 {
		return w, errors.New("no info")
	}
	for _, info := range a.Info {
		if t := (Text{info.Headline, info.Description}); strings.HasPrefix(info.Language, "bg") {
			w.BG = t
		} else if strings.HasPrefix(info.Language, "en") {
			w.EN = t
		}
	}
	if w.BG == (Text{}) {
		w.BG = w.EN
	}
	if w.EN == (Text{}) {
		w.EN = w.BG
	}
	if w.BG == (Text{}) {
		return w, errors.New("no text")
	}

	info := a.Info[0]
	for _, p := range info.Parameter {
		if p.Name == "awareness_level" {
			n, _, _ := strings.Cut(p.Value, ";")
			w.Level, _ = strconv.Atoi(strings.TrimSpace(n))
		}
	}
	if w.Level < 1 || w.Level > 4 {
		return w, errors.New("no known awareness_level")
	}

	var err error
	for _, f := range []struct {
		to   *time.Time
		from string
	}{{&w.Sent, a.Sent}, {&w.Onset, cmp.Or(info.Onset, info.Effective, a.Sent)}, {&w.Expires, info.Expires}} {
		if *f.to, err = time.Parse(time.RFC3339, f.from); err != nil {
			return w, err
		}
		*f.to = f.to.UTC()
	}

	for _, area := range info.Area {
		for _, g := range area.Geocode {
			if g.Name != "NUTS3" {
				continue
			}
			if slug, ok := provinces[g.Value]; ok {
				w.Slugs = append(w.Slugs, slug)
			} else {
				slog.Warn("meteoalarm: unknown NUTS3 code", "code", g.Value, "id", a.Identifier)
			}
		}
	}
	if len(w.Slugs) == 0 {
		return w, errors.New("no known province")
	}
	slices.Sort(w.Slugs)
	w.Slugs = slices.Compact(w.Slugs)
	return w, nil
}
