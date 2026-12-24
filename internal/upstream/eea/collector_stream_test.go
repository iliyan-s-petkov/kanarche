package eea_test

import (
	"bytes"
	"context"
	"log/slog"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/parquet-go/parquet-go"
	"github.com/parquet-go/parquet-go/deprecated"

	"kanarche.eu/internal/config"
	"kanarche.eu/internal/quality"
	"kanarche.eu/internal/store"
	"kanarche.eu/internal/testsupport"
	"kanarche.eu/internal/upstream/eea"
)

const (
	pointA       = "BG/SPO-BG0070A_06001_100"
	pointB       = "BG/SPO-BG0081A_00005_100"
	pointUnknown = "BG/SPO-UNKNOWN"
)

type obs struct {
	point    string
	hour     int
	validity int32
}

// parquetFile writes one EEA-shaped file, every value 10 µg/m³, on 2020-01-01.
func parquetFile(t *testing.T, observations ...obs) []byte {
	t.Helper()
	return parquetFileOf(t, func(obs) int64 { return 10 }, observations...)
}

func parquetFileOf(t *testing.T, valueOf func(obs) int64, observations ...obs) []byte {
	t.Helper()
	const julianDay2020 = 2458850
	rows := make([]eea.FileRowForTesting, 0, len(observations))
	for _, o := range observations {
		point, unit, agg, pollutant := o.point, "ug.m-3", "hour", int32(6001)
		if o.point == pointB {
			pollutant = 5
		}
		var value [16]byte
		new(big.Int).Mul(big.NewInt(valueOf(o)), big.NewInt(1e18)).FillBytes(value[:])
		nanos := uint64(time.Duration(o.hour) * time.Hour)
		at := deprecated.Int96{uint32(nanos), uint32(nanos >> 32), julianDay2020}
		rows = append(rows, eea.FileRowForTesting{
			Samplingpoint: &point, Pollutant: &pollutant, Start: at, End: at,
			Value: &value, Unit: &unit, AggType: &agg, Validity: o.validity, Verification: 1,
		})
	}
	var buf bytes.Buffer
	if err := parquet.Write(&buf, rows); err != nil {
		t.Fatalf("write parquet: %v", err)
	}
	return buf.Bytes()
}

// collectorAt runs with a fixed clock, so the fixture rows count as recent.
func collectorAt(now time.Time, cfg config.EEA, s *store.Store, scorer *quality.Scorer) *eea.Collector {
	c := eea.NewCollector(cfg, s, scorer)
	c.SetClockForTesting(func() time.Time { return now })
	return c
}

var day2020 = time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)

// twoFileServer lists a.parquet then b.parquet; serve handles the file requests.
func twoFileServer(t *testing.T, serve http.HandlerFunc) *httptest.Server {
	t.Helper()
	metadata, err := os.ReadFile("testdata/metadata_extract.csv")
	if err != nil {
		t.Fatal(err)
	}
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ParquetFile/urls":
			_, _ = w.Write([]byte(srv.URL + "/a.parquet\n" + srv.URL + "/b.parquet\n"))
		case "/metadata.csv":
			_, _ = w.Write(metadata)
		default:
			serve(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return &buf
}

func TestRunOnceSumsCountersAcrossFiles(t *testing.T) {
	a := parquetFile(t, obs{pointA, 1, 1}, obs{pointA, 2, -1}, obs{pointUnknown, 1, 1})
	b := parquetFile(t, obs{pointB, 3, 1}, obs{pointB, 4, -1}, obs{pointUnknown, 2, 1})
	srv := twoFileServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/a.parquet" {
			_, _ = w.Write(a)
			return
		}
		_, _ = w.Write(b)
	})
	ctx, s := newStoreForCollector(t)
	cfg := testConfig(srv.URL, srv.URL+"/metadata.csv")
	cfg.MetadataCache = t.TempDir()
	logs := captureLogs(t)

	st, err := collectorAt(day2020, cfg, s, shippedScorer(t)).RunOnce(ctx)
	if err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	if st.Files != 2 || st.Rows != 6 || st.Written != 4 || st.Invalid != 2 || st.Unplaceable != 1 {
		t.Errorf("stats = %+v, want Files 2, Rows 6, Written 4, Invalid 2, Unplaceable 1", st)
	}
	if want := time.Date(2020, 1, 1, 3, 0, 0, 0, time.UTC); !st.NewestRow.Equal(want) {
		t.Errorf("NewestRow = %v, want %v", st.NewestRow, want)
	}
	if n := strings.Count(logs.String(), "has no coordinates"); n != 1 {
		t.Errorf("unplaceable warnings = %d, want 1", n)
	}
}

// collectorWithFailingStore needs no database: its pool points at a closed port, so every write fails.
func collectorWithFailingStore(t *testing.T, baseURL string) *eea.Collector {
	t.Helper()
	pool, err := pgxpool.New(context.Background(), "postgres://u:p@127.0.0.1:1/x?connect_timeout=1")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	cfg := testConfig(baseURL, baseURL+"/metadata.csv")
	cfg.MetadataCache = t.TempDir()
	return eea.NewCollector(cfg, store.New(pool, testsupport.StoreConfig(), time.Second), shippedScorer(t))
}

func TestRunOnceRefetchesAFileWhoseStoreWriteFailed(t *testing.T) {
	a := parquetFile(t, obs{pointA, 1, 1})
	var mu sync.Mutex
	var sinceA []string
	srv := twoFileServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/a.parquet" {
			mu.Lock()
			sinceA = append(sinceA, r.Header.Get("If-Modified-Since"))
			mu.Unlock()
		}
		w.Header().Set("Last-Modified", "Wed, 01 Jan 2020 12:00:00 GMT")
		_, _ = w.Write(a)
	})
	ctx := context.Background()
	c := collectorWithFailingStore(t, srv.URL)
	logs := captureLogs(t)

	for cycle := 1; cycle <= 2; cycle++ {
		if _, err := c.RunOnce(ctx); err == nil {
			t.Fatalf("cycle %d: want a store error", cycle)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if len(sinceA) != 2 || sinceA[1] != "" {
		t.Errorf("If-Modified-Since per request = %q, want two unconditional fetches", sinceA)
	}
	if !strings.Contains(logs.String(), "eea data stale") {
		t.Error("no staleness warning on the store-failure path")
	}
}

// A known file whose write failed counts as not read, Last-Modified included.
func TestRunOnceForgetsAKnownFileWhenAStoreWriteFails(t *testing.T) {
	const older, newer = "Wed, 01 Jan 2020 12:00:00 GMT", "Wed, 01 Jan 2020 13:00:00 GMT"
	empty, changed := parquetFile(t), parquetFile(t, obs{pointA, 1, 1})
	var mu sync.Mutex
	var sinceA []string
	srv := twoFileServer(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.URL.Path == "/a.parquet" {
			sinceA = append(sinceA, r.Header.Get("If-Modified-Since"))
		}
		// The first cycle has no rows, so it succeeds without a store write.
		if len(sinceA) == 1 {
			w.Header().Set("Last-Modified", older)
			_, _ = w.Write(empty)
			return
		}
		w.Header().Set("Last-Modified", newer)
		_, _ = w.Write(changed)
	})
	c := collectorWithFailingStore(t, srv.URL)

	if _, err := c.RunOnce(context.Background()); err != nil {
		t.Fatalf("cycle 1: %v", err)
	}
	for cycle := 2; cycle <= 3; cycle++ {
		if _, err := c.RunOnce(context.Background()); err == nil {
			t.Fatalf("cycle %d: want a store error", cycle)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if want := []string{"", older, ""}; !slices.Equal(sinceA, want) {
		t.Errorf("If-Modified-Since per request = %q, want %q", sinceA, want)
	}
}

// Pins the memory property: a file's rows are stored before the next is fetched.
func TestRunOnceWritesEachFileBeforeFetchingTheNext(t *testing.T) {
	a := parquetFile(t, obs{pointA, 1, 1})
	b := parquetFile(t, obs{pointB, 2, 1})
	ctx, s := newStoreForCollector(t)
	storedAtSecondFetch := -1
	srv := twoFileServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/a.parquet" {
			_, _ = w.Write(a)
			return
		}
		if err := s.Pool().QueryRow(r.Context(), `SELECT count(*) FROM reading`).Scan(&storedAtSecondFetch); err != nil {
			t.Error(err)
		}
		_, _ = w.Write(b)
	})
	cfg := testConfig(srv.URL, srv.URL+"/metadata.csv")
	cfg.MetadataCache = t.TempDir()

	if _, err := collectorAt(day2020, cfg, s, shippedScorer(t)).RunOnce(ctx); err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	if storedAtSecondFetch != 1 {
		t.Errorf("readings stored when b.parquet was requested = %d, want 1", storedAtSecondFetch)
	}
}
