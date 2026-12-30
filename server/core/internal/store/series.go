package store

import (
	"context"
	"database/sql"
	"time"
)

// MaxPoints is the most points Series returns, whatever the range.
const MaxPoints = 400

// steps are the bucket sizes a series can have.
var steps = []time.Duration{
	time.Minute, 5 * time.Minute, 15 * time.Minute, time.Hour, 3 * time.Hour, 6 * time.Hour,
	24 * time.Hour, 7 * 24 * time.Hour, 30 * 24 * time.Hour,
}

// Point is one bucket of a series.
type Point struct {
	TS  time.Time `json:"ts"`
	Avg float64   `json:"avg"`
	Min float64   `json:"min"`
	Max float64   `json:"max"`
}

// Series is one metric of one node over a range, in buckets of Step.
type Series struct {
	From   time.Time
	To     time.Time
	Step   time.Duration
	Points []Point
}

// stepFor picks the smallest step that keeps the range within MaxPoints. Where
// only hourly rows are left, a smaller step would draw holes.
func stepFor(from, to, now time.Time) time.Duration {
	onlyHourly := from.Before(now.Add(-RawRetention))
	for _, step := range steps {
		if onlyHourly && step < time.Hour {
			continue
		}
		// One more bucket than the division says, because the first and the last
		// are usually cut by the range.
		if to.Sub(from)/step+2 <= MaxPoints {
			return step
		}
	}
	return steps[len(steps)-1]
}

// Series reads a metric between from (included) and to (excluded), joining the
// raw readings with the hourly rows of older days. A from before the first
// reading moves up to it. Buckets start on the local clock of to, so a day is
// a day where the greenhouse is.
func (s *Store) Series(ctx context.Context, nodeID, metric string, from, to, now time.Time) (Series, error) {
	var first sql.NullInt64
	if err := s.db.QueryRowContext(ctx, `
		SELECT MIN(ts) FROM (
			SELECT MIN(ts) AS ts FROM readings WHERE node_id = ?1 AND metric = ?2
			UNION ALL
			SELECT MIN(hour) FROM readings_hourly WHERE node_id = ?1 AND metric = ?2)`,
		nodeID, metric).Scan(&first); err != nil {
		return Series{}, err
	}
	if first.Valid && from.Unix() < first.Int64 {
		from = time.Unix(first.Int64, 0)
	}
	out := Series{From: from.UTC(), To: to.UTC(), Step: stepFor(from, to, now), Points: []Point{}}
	if !first.Valid || !from.Before(to) {
		return out, nil
	}
	step := int64(out.Step / time.Second)
	_, offset := to.Zone()
	rows, err := s.db.QueryContext(ctx, `
		SELECT bucket, SUM(count), SUM(sum), MIN(min), MAX(max) FROM (
			SELECT ((ts + ?1) / ?2) * ?2 - ?1 AS bucket, 1 AS count, value AS sum, value AS min, value AS max
			FROM readings WHERE node_id = ?3 AND metric = ?4 AND ts >= ?5 AND ts < ?6
			UNION ALL
			SELECT ((hour + ?1) / ?2) * ?2 - ?1, count, sum, min, max
			FROM readings_hourly WHERE node_id = ?3 AND metric = ?4 AND hour >= ?5 AND hour < ?6)
		GROUP BY bucket ORDER BY bucket`,
		offset, step, nodeID, metric, from.Unix(), to.Unix())
	if err != nil {
		return Series{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var bucket, count int64
		var sum float64
		var p Point
		if err := rows.Scan(&bucket, &count, &sum, &p.Min, &p.Max); err != nil {
			return Series{}, err
		}
		p.TS = time.Unix(bucket, 0).UTC()
		p.Avg = sum / float64(count)
		out.Points = append(out.Points, p)
	}
	return out, rows.Err()
}
