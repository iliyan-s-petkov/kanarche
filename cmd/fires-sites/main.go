// Command fires-sites writes internal/fires/static_sites.csv to stdout from
// FIRMS yearly country archive files. Steps: internal/fires/README.md.
package main

import (
	"cmp"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"slices"
	"strconv"

	"kanarche.eu/internal/fires"
)

const minHits = 10

type point struct{ lat, lon float64 }

type site struct {
	point
	hits int
}

func (s site) String() string { return fmt.Sprintf("%.4f,%.4f", s.lat, s.lon) }

func byPosition(a, b point) int { return cmp.Or(cmp.Compare(a.lat, b.lat), cmp.Compare(a.lon, b.lon)) }

// read returns the type 2 (static land source) detections inside the kept area.
func read(path string) ([]point, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r := csv.NewReader(f) // every row must have as many fields as the header
	header, err := r.Read()
	if err != nil {
		return nil, err
	}
	latCol, lonCol, typeCol := slices.Index(header, "latitude"), slices.Index(header, "longitude"), slices.Index(header, "type")
	if latCol < 0 || lonCol < 0 || typeCol < 0 {
		return nil, errors.New("no latitude, longitude or type column")
	}
	var out []point
	for {
		row, err := r.Read()
		if errors.Is(err, io.EOF) {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		if row[typeCol] != "2" {
			continue
		}
		lat, errLat := strconv.ParseFloat(row[latCol], 64)
		lon, errLon := strconv.ParseFloat(row[lonCol], 64)
		if err := errors.Join(errLat, errLon); err != nil {
			return nil, err
		}
		if fires.InArea(lat, lon) {
			out = append(out, point{lat, lon})
		}
	}
}

// sites clusters the detections. The point with the most neighbours within the
// static radius takes them as one site at their mean, then the next one does the
// same with what is left, until no point has minHits neighbours.
func sites(paths []string) ([]site, error) {
	var pts []point
	for _, path := range paths {
		p, err := read(path)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		pts = append(pts, p...)
	}
	// Sorted, so ties between seeds do not depend on the order of the files.
	slices.SortFunc(pts, byPosition)

	// shortcut: compares every pair, fine for some 10^4 points.
	near := make([][]int, len(pts))
	for i, a := range pts {
		for j, b := range pts {
			if fires.DistanceKM(a.lat, a.lon, b.lat, b.lon) <= fires.StaticRadiusKM {
				near[i] = append(near[i], j)
			}
		}
	}

	used := make([]bool, len(pts))
	var out []site
	for {
		seed, most := 0, 0
		for i := range pts {
			if used[i] {
				continue
			}
			n := 0
			for _, j := range near[i] {
				if !used[j] {
					n++
				}
			}
			if n > most {
				seed, most = i, n
			}
		}
		if most < minHits {
			break
		}
		var sum point
		for _, j := range near[seed] {
			if !used[j] {
				used[j] = true
				sum.lat += pts[j].lat
				sum.lon += pts[j].lon
			}
		}
		out = append(out, site{point{sum.lat / float64(most), sum.lon / float64(most)}, most})
	}
	slices.SortFunc(out, func(a, b site) int { return byPosition(a.point, b.point) })
	return out, nil
}

func main() {
	log.SetFlags(0)
	if len(os.Args) < 2 {
		log.Fatal("usage: fires-sites archive.csv... > internal/fires/static_sites.csv")
	}
	out, err := sites(os.Args[1:])
	if err != nil {
		log.Fatal(err)
	}
	if len(out) == 0 {
		log.Fatal("no sites found")
	}
	fmt.Println("latitude,longitude")
	for _, s := range out {
		fmt.Println(s)
		fmt.Fprintf(os.Stderr, "%s %d hits\n", s, s.hits)
	}
}
