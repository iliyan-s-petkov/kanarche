// Package uv holds the Open-Meteo UV index forecast, one point per area.
package uv

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"kanarche.eu/internal/config"
)

// Point is one area's centre.
type Point struct {
	Slug     string
	Lat, Lon float64
}

// Hour is the forecast value at one instant.
type Hour struct {
	At    time.Time
	Value float64
}

type Client struct {
	cfg  config.UV
	http *http.Client
}

func New(cfg config.UV) *Client {
	return &Client{cfg: cfg, http: &http.Client{Timeout: cfg.RequestTimeout}}
}

// Fetch returns each point's hours by slug. A failed batch fails the call.
func (c *Client) Fetch(ctx context.Context, points []Point) (map[string][]Hour, error) {
	out := make(map[string][]Hour, len(points))
	for start := 0; start < len(points); start += c.cfg.PointsPerReq {
		batch := points[start:min(start+c.cfg.PointsPerReq, len(points))]
		if err := c.fetchBatch(ctx, batch, out); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (c *Client) fetchBatch(ctx context.Context, points []Point, out map[string][]Hour) error {
	lats := make([]string, len(points))
	lons := make([]string, len(points))
	for i, p := range points {
		lats[i] = strconv.FormatFloat(p.Lat, 'f', 4, 64)
		lons[i] = strconv.FormatFloat(p.Lon, 'f', 4, 64)
	}
	q := url.Values{
		"latitude":   {strings.Join(lats, ",")},
		"longitude":  {strings.Join(lons, ",")},
		"hourly":     {"uv_index"},
		"timezone":   {"Europe/Sofia"},
		"timeformat": {"unixtime"},
		// The API applies one UTC offset to the whole reply, so without the day
		// before, the day the clocks go back would miss its first hour.
		"past_days":     {"1"},
		"forecast_days": {"3"},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.cfg.URL+"?"+q.Encode(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", c.cfg.UserAgent)

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("uv: fetch: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("uv: status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, c.cfg.MaxPayloadBytes))
	if err != nil {
		return fmt.Errorf("uv: read body: %w", err)
	}
	return parse(body, points, out)
}

type apiSeries struct {
	Hourly struct {
		Time []int64    `json:"time"`
		UV   []*float64 `json:"uv_index"`
	} `json:"hourly"`
}

// parse maps the reply onto the points by position. Null values are gaps and are dropped.
func parse(payload []byte, points []Point, out map[string][]Hour) error {
	// One location comes back as a bare object, several as an array.
	if body := bytes.TrimSpace(payload); len(body) > 0 && body[0] == '{' {
		payload = append(append([]byte{'['}, body...), ']')
	}
	var series []apiSeries
	if err := json.Unmarshal(payload, &series); err != nil {
		return fmt.Errorf("uv: decode: %w", err)
	}
	if len(series) != len(points) {
		return fmt.Errorf("uv: asked for %d locations, got %d", len(points), len(series))
	}
	for i, s := range series {
		h := s.Hourly
		if len(h.Time) == 0 || len(h.Time) != len(h.UV) {
			return fmt.Errorf("uv: location %d has %d timestamps and %d values", i, len(h.Time), len(h.UV))
		}
		var hours []Hour
		for j, v := range h.UV {
			if v != nil && *v >= 0 {
				hours = append(hours, Hour{At: time.Unix(h.Time[j], 0), Value: *v})
			}
		}
		out[points[i].Slug] = hours
	}
	return nil
}
