// Package fires holds the satellite heat detections from NASA FIRMS.
package fires

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The box is Bulgaria plus a border strip.
const (
	minLat, maxLat = 40.5, 45.0
	minLon, maxLon = 21.5, 29.5
)

// StaticRadiusKM is how close to a repeating source a detection is flagged as static.
// cmd/fires-sites clusters with the same distance.
const StaticRadiusKM = 1.5

// InArea reports whether a detection is inside the kept box.
func InArea(lat, lon float64) bool {
	return lat >= minLat && lat <= maxLat && lon >= minLon && lon <= maxLon
}

// DistanceKM is the haversine distance.
func DistanceKM(lat1, lon1, lat2, lon2 float64) float64 {
	const rad = math.Pi / 180
	h := math.Pow(math.Sin((lat2-lat1)*rad/2), 2) +
		math.Cos(lat1*rad)*math.Cos(lat2*rad)*math.Pow(math.Sin((lon2-lon1)*rad/2), 2)
	return 2 * 6371 * math.Asin(math.Sqrt(h))
}

//go:embed static_sites.csv
var staticCSV string

var staticSites = func() (out [][2]float64) {
	for _, line := range strings.Split(strings.TrimSpace(staticCSV), "\n")[1:] {
		a, b, _ := strings.Cut(strings.TrimSpace(line), ",")
		lat, errLat := strconv.ParseFloat(a, 64)
		lon, errLon := strconv.ParseFloat(b, 64)
		if errLat != nil || errLon != nil {
			panic("fires: bad static_sites.csv line " + line)
		}
		out = append(out, [2]float64{lat, lon})
	}
	return out
}()

// isStatic reports whether a static site is within StaticRadiusKM.
func isStatic(lat, lon float64) bool {
	for _, s := range staticSites {
		if DistanceKM(lat, lon, s[0], s[1]) <= StaticRadiusKM {
			return true
		}
	}
	return false
}

var errNotModified = errors.New("fires: not modified")

// fetch downloads one satellite's file. since is the Last-Modified of the data
// already held, zero without any.
func (c *Collector) fetch(ctx context.Context, name string, since time.Time) ([]Fire, time.Time, error) {
	var zero time.Time
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.cfg.URLs[name], nil)
	if err != nil {
		return nil, zero, err
	}
	req.Header.Set("User-Agent", c.cfg.UserAgent)
	if !since.IsZero() {
		req.Header.Set("If-Modified-Since", since.UTC().Format(http.TimeFormat))
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, zero, fmt.Errorf("fires: fetch: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotModified {
		return nil, zero, errNotModified
	}
	if resp.StatusCode != http.StatusOK {
		return nil, zero, fmt.Errorf("fires: status %d", resp.StatusCode)
	}
	modified, err := http.ParseTime(resp.Header.Get("Last-Modified"))
	if err != nil {
		return nil, zero, fmt.Errorf("fires: Last-Modified: %w", err)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, c.cfg.MaxPayloadBytes+1))
	if err != nil {
		return nil, zero, fmt.Errorf("fires: read body: %w", err)
	}
	if int64(len(body)) > c.cfg.MaxPayloadBytes {
		return nil, zero, fmt.Errorf("fires: body is over %d bytes", c.cfg.MaxPayloadBytes)
	}
	out, err := parse(body, name)
	return out, modified, err
}

// parse reads a FIRMS VIIRS CSV. The files quote nothing, so lines are split
// on commas and one broken line cannot swallow the next.
func parse(body []byte, satellite string) ([]Fire, error) {
	lines := strings.Split(strings.TrimSpace(string(body)), "\n")
	col := map[string]int{}
	header := strings.Split(strings.TrimSpace(lines[0]), ",")
	for i, name := range header {
		col[name] = i
	}
	for _, name := range []string{"latitude", "longitude", "acq_date", "acq_time", "confidence", "frp"} {
		if _, ok := col[name]; !ok {
			return nil, fmt.Errorf("fires: no %s column", name)
		}
	}

	var out []Fire
	valid := 0
	for _, line := range lines[1:] {
		f := strings.Split(strings.TrimSpace(line), ",")
		if len(f) != len(header) {
			continue
		}
		lat, errLat := strconv.ParseFloat(f[col["latitude"]], 64)
		lon, errLon := strconv.ParseFloat(f[col["longitude"]], 64)
		frp, errFRP := strconv.ParseFloat(f[col["frp"]], 64)
		// acq_time is HHMM in UTC, possibly without the leading zeros.
		hhmm := f[col["acq_time"]]
		hhmm = strings.Repeat("0", max(0, 4-len(hhmm))) + hhmm
		detected, errTime := time.Parse("2006-01-02 1504", f[col["acq_date"]]+" "+hhmm)
		confidence := f[col["confidence"]]
		if errLat != nil || errLon != nil || errFRP != nil || errTime != nil ||
			math.IsNaN(frp) || math.IsInf(frp, 0) ||
			!slices.Contains([]string{"low", "nominal", "high"}, confidence) {
			continue
		}
		valid++
		if confidence == "low" || !InArea(lat, lon) {
			continue
		}
		out = append(out, Fire{Lat: lat, Lon: lon, Detected: detected, Satellite: satellite,
			Confidence: confidence, FRP: frp, Static: isStatic(lat, lon)})
	}
	// Rows that all fail mean the format changed. That is not "no fires".
	if valid == 0 && len(lines) > 1 {
		return nil, errors.New("fires: no row can be read")
	}
	return out, nil
}
