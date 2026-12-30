package store

import (
	"context"
	"math"
	"testing"
	"time"
)

var saoPaulo = time.FixedZone("-03", -3*3600)

func TestSeriesIsTheSameBeforeAndAfterCompaction(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 31, 12, 30, 0, 0, saoPaulo)
	for ts, i := now.Add(-40*24*time.Hour), 0; ts.Before(now); ts, i = ts.Add(10*time.Minute), i+1 {
		must(t, s.InsertReadings(ctx, "bench-1", ts, ts, map[string]float64{"soil_pct": float64(30 + i%17)}))
	}
	from := now.Add(-40 * 24 * time.Hour).Truncate(time.Hour)
	before, err := s.Series(ctx, "bench-1", "soil_pct", from, now, now)
	must(t, err)
	removed, err := s.Compact(ctx, now)
	must(t, err)
	if removed == 0 {
		t.Fatal("nothing was compacted, the test proves nothing")
	}
	after, err := s.Series(ctx, "bench-1", "soil_pct", from, now, now)
	must(t, err)
	if len(before.Points) == 0 || len(before.Points) != len(after.Points) || before.Step != after.Step {
		t.Fatalf("before %d points of %v, after %d of %v", len(before.Points), before.Step, len(after.Points), after.Step)
	}
	for i := range before.Points {
		a, b := before.Points[i], after.Points[i]
		if !a.TS.Equal(b.TS) || a.Min != b.Min || a.Max != b.Max || math.Abs(a.Avg-b.Avg) > 1e-9 {
			t.Errorf("point %d: %+v became %+v", i, a, b)
		}
	}
}

func TestSeriesNeverPassesMaxPoints(t *testing.T) {
	now := time.Date(2026, 12, 31, 12, 34, 56, 0, time.UTC)
	for _, c := range []struct {
		span time.Duration
		want time.Duration
	}{
		{time.Hour, time.Minute},
		{24 * time.Hour, 5 * time.Minute},
		{7 * 24 * time.Hour, time.Hour},
		{30 * 24 * time.Hour, 3 * time.Hour},
		{365 * 24 * time.Hour, 24 * time.Hour},
		{5 * 365 * 24 * time.Hour, 7 * 24 * time.Hour},
	} {
		got := stepFor(now.Add(-c.span), now, now)
		if got != c.want {
			t.Errorf("%v: step %v, want %v", c.span, got, c.want)
		}
		if points := c.span/got + 2; points > MaxPoints {
			t.Errorf("%v: %d points", c.span, points)
		}
	}
	// A short range in the hourly part has no minutes to show.
	old := now.Add(-40 * 24 * time.Hour)
	if got := stepFor(old, old.Add(2*time.Hour), now); got != time.Hour {
		t.Errorf("old range: step %v", got)
	}
}

func TestSeriesDaysFollowTheLocalClock(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 31, 23, 0, 0, 0, saoPaulo)
	// 22h in São Paulo is already the next day in UTC.
	late := time.Date(2026, 9, 1, 22, 0, 0, 0, saoPaulo)
	must(t, s.InsertReadings(ctx, "bench-1", late, late, map[string]float64{"soil_pct": 40}))
	must(t, s.InsertReadings(ctx, "bench-1", now, now, map[string]float64{"soil_pct": 50}))
	got, err := s.Series(ctx, "bench-1", "soil_pct", time.Unix(0, 0), now.Add(time.Minute), now)
	must(t, err)
	if got.Step != 24*time.Hour || len(got.Points) != 2 {
		t.Fatalf("series = %+v", got)
	}
	if want := time.Date(2026, 9, 1, 0, 0, 0, 0, saoPaulo); !got.Points[0].TS.Equal(want) {
		t.Errorf("first day starts %v, want %v", got.Points[0].TS.In(saoPaulo), want)
	}
	if !got.From.Equal(late) {
		t.Errorf("from = %v, want the first reading", got.From)
	}
}

func TestSeriesOfNothingIsEmpty(t *testing.T) {
	s := openTest(t)
	now := time.Now()
	got, err := s.Series(context.Background(), "bench-1", "soil_pct", now.Add(-time.Hour), now, now)
	must(t, err)
	if got.Points == nil || len(got.Points) != 0 {
		t.Errorf("points = %#v, want an empty list", got.Points)
	}
}
