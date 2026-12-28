// Package pollen collects the CAMS Europe pollen forecast from the Open-Meteo
// air-quality API onto a lattice of model cells.
package pollen

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"kanarche.eu/internal/config"
	"kanarche.eu/internal/store"
)

// Unit is what the API reports pollen in; anything else is refused.
const Unit = "grains/m³"

// airUnit is what the API reports PM10 and dust in, with a Greek mu (U+03BC).
const airUnit = "\u03bcg/m³"

type Client struct {
	cfg  config.Pollen
	http *http.Client
}

func New(cfg config.Pollen) *Client {
	return &Client{cfg: cfg, http: &http.Client{Timeout: cfg.RequestTimeout}}
}

// apiSeries is one location's slice of the response. Hourly holds "time" as
// strings and "<species>_pollen" as nullable numbers.
type apiSeries struct {
	HourlyUnits map[string]json.RawMessage `json:"hourly_units"`
	Hourly      map[string]json.RawMessage `json:"hourly"`
}

// Fetch returns every cell's hourly values in batches of PointsPerReq. A
// failed batch fails the call: a partial run would leave some areas a run behind.
// PM10 and dust are optional: a fault in any batch is logged and yields none.
func (c *Client) Fetch(ctx context.Context, cells []store.PollenCell) ([]store.PollenForecast, []store.AirHour, error) {
	var out []store.PollenForecast
	var air []store.AirHour
	var airErr error
	for start := 0; start < len(cells); start += c.cfg.PointsPerReq {
		end := min(start+c.cfg.PointsPerReq, len(cells))
		body, err := c.fetchBatch(ctx, cells[start:end])
		if err != nil {
			return nil, nil, err
		}
		batch, err := Parse(body, cells[start:end], c.species())
		if err != nil {
			return nil, nil, err
		}
		out = append(out, batch...)
		if airErr == nil {
			var hours []store.AirHour
			hours, airErr = ParseAir(body, cells[start:end])
			air = append(air, hours...)
		}
	}
	if airErr != nil {
		slog.Error("air forecast skipped", "error", airErr)
		return out, nil, nil
	}
	return out, air, nil
}

func (c *Client) fetchBatch(ctx context.Context, cells []store.PollenCell) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.requestURL(cells), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", c.cfg.UserAgent)

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("pollen: fetch: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("pollen: status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, c.cfg.MaxPayloadBytes))
	if err != nil {
		return nil, fmt.Errorf("pollen: read body: %w", err)
	}
	return body, nil
}

func (c *Client) species() []string {
	out := make([]string, len(c.cfg.Species))
	for i, s := range c.cfg.Species {
		out[i] = s.Name
	}
	return out
}

func (c *Client) requestURL(cells []store.PollenCell) string {
	lats := make([]string, len(cells))
	lons := make([]string, len(cells))
	for i, p := range cells {
		lats[i] = centi(p.LatC)
		lons[i] = centi(p.LonC)
	}
	vars := make([]string, len(c.cfg.Species), len(c.cfg.Species)+2)
	for i, s := range c.cfg.Species {
		vars[i] = s.Name + "_pollen"
	}
	vars = append(vars, "pm10", "dust")
	q := url.Values{
		"latitude":      {strings.Join(lats, ",")},
		"longitude":     {strings.Join(lons, ",")},
		"hourly":        {strings.Join(vars, ",")},
		"domains":       {c.cfg.Domain},
		"timezone":      {"UTC"},
		"past_days":     {strconv.Itoa(c.cfg.PastDays)},
		"forecast_days": {strconv.Itoa(c.cfg.ForecastDays)},
	}
	return c.cfg.URL + "?" + q.Encode()
}

// centi renders centidegrees as a decimal: 2330 is "23.30", -5 is "-0.05".
func centi(v int) string {
	sign := ""
	if v < 0 {
		sign, v = "-", -v
	}
	return fmt.Sprintf("%s%d.%02d", sign, v/100, v%100)
}

// Parse maps a multi-location response onto the cells that produced it, by
// position: the response carries the model's snapped coordinates, not ours.
// Null values are gaps in the run and are dropped, not stored as zero.
func Parse(payload []byte, cells []store.PollenCell, species []string) ([]store.PollenForecast, error) {
	series, err := decode(payload, cells)
	if err != nil {
		return nil, err
	}
	var out []store.PollenForecast
	for i, s := range series {
		stamps, err := s.stamps()
		if err != nil {
			return nil, fmt.Errorf("pollen: location %d %w", i, err)
		}
		for _, sp := range species {
			vals, err := s.values(sp+"_pollen", Unit, len(stamps))
			if err != nil {
				return nil, fmt.Errorf("pollen: location %d %w", i, err)
			}
			for j, v := range vals {
				if v == nil || *v < 0 {
					continue
				}
				out = append(out, store.PollenForecast{
					LonC: cells[i].LonC, LatC: cells[i].LatC,
					Species: sp, ValidAt: stamps[j], Grains: *v,
				})
			}
		}
	}
	return out, nil
}

// ParseAir reads PM10 and dust from the same response. An hour without PM10 is
// dropped; an hour without dust keeps its PM10.
func ParseAir(payload []byte, cells []store.PollenCell) ([]store.AirHour, error) {
	series, err := decode(payload, cells)
	if err != nil {
		return nil, err
	}
	var out []store.AirHour
	for i, s := range series {
		stamps, err := s.stamps()
		if err != nil {
			return nil, fmt.Errorf("pollen: location %d %w", i, err)
		}
		pm10, err := s.values("pm10", airUnit, len(stamps))
		if err != nil {
			return nil, fmt.Errorf("pollen: location %d %w", i, err)
		}
		dust, err := s.values("dust", airUnit, len(stamps))
		if err != nil {
			return nil, fmt.Errorf("pollen: location %d %w", i, err)
		}
		for j, v := range pm10 {
			if v == nil || *v < 0 {
				continue
			}
			d := dust[j]
			if d != nil && *d < 0 {
				d = nil
			}
			out = append(out, store.AirHour{
				LonC: cells[i].LonC, LatC: cells[i].LatC,
				ValidAt: stamps[j], PM10: *v, Dust: d,
			})
		}
	}
	return out, nil
}

func decode(payload []byte, cells []store.PollenCell) ([]apiSeries, error) {
	var series []apiSeries
	if err := json.Unmarshal(payload, &series); err != nil {
		return nil, fmt.Errorf("pollen: decode: %w", err)
	}
	if len(series) != len(cells) {
		return nil, fmt.Errorf("pollen: asked for %d locations, got %d", len(cells), len(series))
	}
	return series, nil
}

func (s apiSeries) stamps() ([]time.Time, error) {
	var times []string
	if err := json.Unmarshal(s.Hourly["time"], &times); err != nil {
		return nil, fmt.Errorf("time: %w", err)
	}
	stamps := make([]time.Time, len(times))
	for j, ts := range times {
		t, err := time.ParseInLocation("2006-01-02T15:04", ts, time.UTC)
		if err != nil {
			return nil, fmt.Errorf("timestamp %q: %w", ts, err)
		}
		stamps[j] = t
	}
	return stamps, nil
}

// values returns the n nullable hourly values of one variable.
func (s apiSeries) values(key, unit string, n int) ([]*float64, error) {
	if raw, ok := s.HourlyUnits[key]; ok {
		var u string
		if err := json.Unmarshal(raw, &u); err != nil || u != unit {
			return nil, fmt.Errorf("%s is in %s, want %q", key, raw, unit)
		}
	}
	raw, ok := s.Hourly[key]
	if !ok {
		return nil, fmt.Errorf("has no %s", key)
	}
	var vals []*float64
	if err := json.Unmarshal(raw, &vals); err != nil {
		return nil, fmt.Errorf("%s: %w", key, err)
	}
	if len(vals) != n {
		return nil, fmt.Errorf("has %d timestamps but %d %s values", n, len(vals), key)
	}
	return vals, nil
}
