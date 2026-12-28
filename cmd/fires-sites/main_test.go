package main

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const header = "latitude,longitude,acq_date,type\n"

// rows is n identical detections of one type.
func rows(n int, lat, lon float64, kind string) string {
	line := strconv.FormatFloat(lat, 'f', 5, 64) + "," + strconv.FormatFloat(lon, 'f', 5, 64) + ",2025-01-01," + kind + "\n"
	return strings.Repeat(line, n)
}

func write(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "in.csv")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func generate(t *testing.T, bodies ...string) []string {
	t.Helper()
	var paths []string
	for _, b := range bodies {
		paths = append(paths, write(t, header+b))
	}
	got, err := sites(paths)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, s := range got {
		out = append(out, s.String())
	}
	return out
}

// 0.01 degrees of latitude is 1.11 km.
func TestSites(t *testing.T) {
	for _, c := range []struct {
		name, in string
		want     []string
	}{
		{"only type 2", rows(20, 42, 25, "0") + rows(20, 43, 25, "3"), nil},
		{"9 hits", rows(9, 42, 25, "2"), nil},
		{"10 hits", rows(10, 42, 25, "2"), []string{"42.0000,25.0000"}},
		{"1.4 km apart is one cluster", rows(6, 42, 25, "2") + rows(4, 42+1.4/111.195, 25, "2"), []string{"42.0050,25.0000"}},
		{"1.6 km apart is two", rows(6, 42, 25, "2") + rows(4, 42+1.6/111.195, 25, "2"), nil},
		{"outside the area", rows(20, 39.9, 25, "2") + rows(20, 42, 30, "2"), nil},
		{"sorted by latitude then longitude", rows(30, 43, 23, "2") + rows(10, 42, 27, "2") + rows(20, 42, 24, "2"),
			[]string{"42.0000,24.0000", "42.0000,27.0000", "43.0000,23.0000"}},
	} {
		if got := generate(t, c.in); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

func TestSitesDoNotDependOnInputOrder(t *testing.T) {
	// A chain of points 1 km apart has more than one possible clustering.
	var parts []string
	for i := range 6 {
		parts = append(parts, rows(5+i%2, 42+float64(i)/111.195, 25, "2"))
	}
	want := generate(t, parts...)
	slices.Reverse(parts)
	if got := generate(t, parts...); len(want) == 0 || !slices.Equal(got, want) {
		t.Errorf("reversed input gives %v, want %v", got, want)
	}
}

func TestSitesRejectsWhatIsNotTheArchive(t *testing.T) {
	for name, body := range map[string]string{
		"html":      "<!DOCTYPE html>\n",
		"no type":   "latitude,longitude\n42,25\n",
		"cut short": header + "42,25,2025-01-01,2\n42,2",
		"bad value": header + "x,25,2025-01-01,2\n",
	} {
		if got, err := sites([]string{write(t, body)}); err == nil {
			t.Errorf("%s: %v, want an error", name, got)
		}
	}
}
