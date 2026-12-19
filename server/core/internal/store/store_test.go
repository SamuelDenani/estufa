package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func openTest(t *testing.T) *Store {
	t.Helper()
	s, err := Open(context.Background(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestOpenIsWALAndIdempotent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	ctx := context.Background()
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	var mode string
	if err := s.DB().QueryRow(`PRAGMA journal_mode`).Scan(&mode); err != nil {
		t.Fatal(err)
	}
	if mode != "wal" {
		t.Errorf("journal_mode = %s", mode)
	}
	s.Close()
	s, err = Open(ctx, path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	s.Close()
}

func TestStatusReturnsLatestPerMetric(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	t0 := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	must(t, s.InsertReadings(ctx, "bench-1", t0, t0, map[string]float64{"soil_pct": 40, "air_temp_c": 20}))
	must(t, s.InsertReadings(ctx, "bench-1", t0.Add(time.Minute), t0.Add(time.Minute), map[string]float64{"soil_pct": 41}))

	nodes, err := s.Status(ctx)
	must(t, err)
	if len(nodes) != 1 {
		t.Fatalf("nodes = %d", len(nodes))
	}
	n := nodes[0]
	if n.Status != "online" || !n.LastSeen.Equal(t0.Add(time.Minute)) {
		t.Errorf("node = %+v", n)
	}
	if n.Metrics["soil_pct"].Value != 41 || n.Metrics["air_temp_c"].Value != 20 {
		t.Errorf("metrics = %+v", n.Metrics)
	}

	must(t, s.SetNodeStatus(ctx, "bench-1", "offline", t0.Add(2*time.Minute)))
	nodes, _ = s.Status(ctx)
	if nodes[0].Status != "offline" || !nodes[0].LastSeen.Equal(t0.Add(time.Minute)) {
		t.Errorf("offline should keep last_seen: %+v", nodes[0])
	}
}

func TestCompactWith31DaysOfData(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 31, 12, 30, 0, 0, time.UTC)
	start := now.Add(-31 * 24 * time.Hour)

	// One reading every 10 minutes for 31 days: value = hour of day.
	var total int64
	for ts := start; ts.Before(now); ts = ts.Add(10 * time.Minute) {
		must(t, s.InsertReadings(ctx, "bench-1", ts, ts, map[string]float64{"soil_pct": float64(ts.Hour())}))
		total++
	}

	removed, err := s.Compact(ctx, now)
	must(t, err)

	cutoff := now.Add(-RawRetention).Truncate(time.Hour)
	var wantRemoved int64
	for ts := start; ts.Before(cutoff); ts = ts.Add(10 * time.Minute) {
		wantRemoved++
	}
	if removed != wantRemoved {
		t.Fatalf("removed %d, want %d", removed, wantRemoved)
	}
	left, _ := s.CountRaw(ctx)
	if left != total-wantRemoved {
		t.Errorf("left %d, want %d", left, total-wantRemoved)
	}

	var oldest int64
	must(t, s.DB().QueryRow(`SELECT MIN(ts) FROM readings`).Scan(&oldest))
	if oldest < cutoff.Unix() {
		t.Errorf("raw reading older than cutoff left: %v", time.Unix(oldest, 0))
	}

	points, err := s.Hourly(ctx, "bench-1", "soil_pct")
	must(t, err)
	if len(points) == 0 {
		t.Fatal("no hourly points")
	}
	var counted int
	for _, p := range points {
		counted += p.Count
		if p.Avg != float64(p.Hour.Hour()) || p.Min != p.Max {
			t.Errorf("hour %v: avg %v min %v max %v", p.Hour, p.Avg, p.Min, p.Max)
		}
	}
	if int64(counted) != wantRemoved {
		t.Errorf("hourly counts %d, want %d", counted, wantRemoved)
	}

	// Running again the same day changes nothing.
	removed, err = s.Compact(ctx, now)
	must(t, err)
	if removed != 0 {
		t.Errorf("second run removed %d", removed)
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
