// Package store keeps the greenhouse state in SQLite. The database is the
// source of truth: notifications and screens are projections of it.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"time"

	_ "modernc.org/sqlite" // pure Go driver, no cgo, cross-compiles for the Pi
)

// Store wraps the SQLite database.
type Store struct {
	db *sql.DB
}

// Open opens (or creates) the database at path in WAL mode and applies the
// migrations. Use ":memory:" only in tests that open a single connection.
func Open(ctx context.Context, path string) (*Store, error) {
	dsn := fmt.Sprintf("file:%s?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)", path)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	// One writer keeps SQLite simple and is plenty for one reading a minute.
	db.SetMaxOpenConns(1)
	s := &Store{db: db}
	if err := s.migrate(ctx); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

// DB exposes the handle to other packages that own their tables.
func (s *Store) DB() *sql.DB { return s.db }

// migrations run in order; the index is stored in PRAGMA user_version.
var migrations = []string{
	`CREATE TABLE nodes (
		id        TEXT PRIMARY KEY,
		last_seen INTEGER NOT NULL,
		status    TEXT NOT NULL DEFAULT 'unknown'
	);
	CREATE TABLE readings (
		node_id TEXT NOT NULL REFERENCES nodes(id),
		ts      INTEGER NOT NULL,
		metric  TEXT NOT NULL,
		value   REAL NOT NULL
	);
	CREATE INDEX readings_node_metric_ts ON readings(node_id, metric, ts);
	CREATE INDEX readings_ts ON readings(ts);
	CREATE TABLE readings_hourly (
		node_id TEXT NOT NULL,
		hour    INTEGER NOT NULL,
		metric  TEXT NOT NULL,
		count   INTEGER NOT NULL,
		sum     REAL NOT NULL,
		min     REAL NOT NULL,
		max     REAL NOT NULL,
		PRIMARY KEY (node_id, hour, metric)
	);`,
	`CREATE TABLE plant_profiles (
		id             TEXT PRIMARY KEY,
		name           TEXT NOT NULL,
		min_air_rh     REAL NOT NULL,
		max_air_rh     REAL NOT NULL,
		min_soil_pct   REAL NOT NULL,
		max_soil_pct   REAL NOT NULL,
		min_air_temp_c REAL NOT NULL,
		max_air_temp_c REAL NOT NULL
	);
	INSERT INTO plant_profiles VALUES ('generic', 'Genérico', 40, 85, 30, 85, 10, 32);
	CREATE TABLE pots (
		id         INTEGER PRIMARY KEY AUTOINCREMENT,
		node_id    TEXT NOT NULL UNIQUE REFERENCES nodes(id),
		profile_id TEXT NOT NULL REFERENCES plant_profiles(id)
	);
	CREATE TABLE requests (
		id        INTEGER PRIMARY KEY AUTOINCREMENT,
		rule      TEXT NOT NULL,
		node_id   TEXT NOT NULL,
		opened_at INTEGER NOT NULL,
		closed_at INTEGER,
		state     TEXT NOT NULL CHECK (state IN ('open', 'done', 'dismissed')),
		text      TEXT NOT NULL
	);
	CREATE UNIQUE INDEX requests_one_open ON requests(rule, node_id) WHERE state = 'open';
	CREATE INDEX requests_state ON requests(state, opened_at);
	CREATE TABLE rule_state (
		rule       TEXT NOT NULL,
		node_id    TEXT NOT NULL,
		out_since  INTEGER,
		suppressed INTEGER NOT NULL DEFAULT 0,
		PRIMARY KEY (rule, node_id)
	);`,
	`CREATE TABLE action_tokens (
		request_id INTEGER PRIMARY KEY REFERENCES requests(id),
		token_hash TEXT NOT NULL,
		expires_at INTEGER NOT NULL,
		used_at    INTEGER
	);`,
	`CREATE TABLE photos (
		id      INTEGER PRIMARY KEY AUTOINCREMENT,
		node_id TEXT NOT NULL,
		ts      INTEGER NOT NULL,
		path    TEXT NOT NULL UNIQUE
	);
	CREATE INDEX photos_node_ts ON photos(node_id, ts);`,
}

func (s *Store) migrate(ctx context.Context) error {
	var version int
	if err := s.db.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&version); err != nil {
		return err
	}
	for i := version; i < len(migrations); i++ {
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, migrations[i]); err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %d: %w", i+1, err)
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf(`PRAGMA user_version = %d`, i+1)); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

// TouchNode records that a node was heard from at seen.
func (s *Store) TouchNode(ctx context.Context, nodeID string, seen time.Time) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO nodes(id, last_seen, status) VALUES (?, ?, 'online')
		ON CONFLICT(id) DO UPDATE SET last_seen = excluded.last_seen, status = 'online'`,
		nodeID, seen.Unix())
	return err
}

// SetNodeStatus stores the last status message (online or offline).
func (s *Store) SetNodeStatus(ctx context.Context, nodeID, status string, seen time.Time) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO nodes(id, last_seen, status) VALUES (?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET status = excluded.status,
			last_seen = CASE WHEN excluded.status = 'online' THEN excluded.last_seen ELSE nodes.last_seen END`,
		nodeID, seen.Unix(), status)
	return err
}

// InsertReadings stores one row per metric, all with the same timestamp, and
// touches the node with seen (the arrival time).
func (s *Store) InsertReadings(ctx context.Context, nodeID string, ts, seen time.Time, values map[string]float64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO nodes(id, last_seen, status) VALUES (?, ?, 'online')
		ON CONFLICT(id) DO UPDATE SET last_seen = excluded.last_seen, status = 'online'`,
		nodeID, seen.Unix()); err != nil {
		return err
	}
	metrics := make([]string, 0, len(values))
	for m := range values {
		metrics = append(metrics, m)
	}
	sort.Strings(metrics)
	for _, m := range metrics {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO readings(node_id, ts, metric, value) VALUES (?, ?, ?, ?)`,
			nodeID, ts.Unix(), m, values[m]); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// MetricValue is the latest value of one metric.
type MetricValue struct {
	Value float64   `json:"value"`
	TS    time.Time `json:"ts"`
}

// NodeStatus is one node with its latest value per metric.
type NodeStatus struct {
	ID       string                 `json:"id"`
	Status   string                 `json:"status"`
	LastSeen time.Time              `json:"last_seen"`
	Metrics  map[string]MetricValue `json:"metrics"`
}

// Status returns every node with the latest reading of each metric.
func (s *Store) Status(ctx context.Context) ([]NodeStatus, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, status, last_seen FROM nodes ORDER BY id`)
	if err != nil {
		return nil, err
	}
	var nodes []NodeStatus
	index := map[string]int{}
	for rows.Next() {
		var n NodeStatus
		var seen int64
		if err := rows.Scan(&n.ID, &n.Status, &seen); err != nil {
			rows.Close()
			return nil, err
		}
		n.LastSeen = time.Unix(seen, 0).UTC()
		n.Metrics = map[string]MetricValue{}
		index[n.ID] = len(nodes)
		nodes = append(nodes, n)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	rows, err = s.db.QueryContext(ctx, `
		SELECT r.node_id, r.metric, r.value, r.ts FROM readings r
		JOIN (SELECT node_id, metric, MAX(ts) AS ts FROM readings GROUP BY node_id, metric) last
		  ON r.node_id = last.node_id AND r.metric = last.metric AND r.ts = last.ts`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var nodeID, metric string
		var value float64
		var ts int64
		if err := rows.Scan(&nodeID, &metric, &value, &ts); err != nil {
			return nil, err
		}
		if i, ok := index[nodeID]; ok {
			nodes[i].Metrics[metric] = MetricValue{Value: value, TS: time.Unix(ts, 0).UTC()}
		}
	}
	return nodes, rows.Err()
}

// Latest returns the newest value of a metric for a node.
func (s *Store) Latest(ctx context.Context, nodeID, metric string) (MetricValue, bool, error) {
	var v float64
	var ts int64
	err := s.db.QueryRowContext(ctx, `
		SELECT value, ts FROM readings WHERE node_id = ? AND metric = ?
		ORDER BY ts DESC LIMIT 1`, nodeID, metric).Scan(&v, &ts)
	if errors.Is(err, sql.ErrNoRows) {
		return MetricValue{}, false, nil
	}
	if err != nil {
		return MetricValue{}, false, err
	}
	return MetricValue{Value: v, TS: time.Unix(ts, 0).UTC()}, true, nil
}

// RawRetention is how long raw readings are kept before only hourly
// aggregates remain.
const RawRetention = 30 * 24 * time.Hour

// Compact folds raw readings older than the retention window into hourly
// aggregates and deletes them. Only whole hours are folded. It returns the
// number of raw rows removed.
func (s *Store) Compact(ctx context.Context, now time.Time) (int64, error) {
	cutoff := now.Add(-RawRetention).Truncate(time.Hour).Unix()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO readings_hourly(node_id, hour, metric, count, sum, min, max)
		SELECT node_id, (ts / 3600) * 3600, metric, COUNT(*), SUM(value), MIN(value), MAX(value)
		FROM readings WHERE ts < ?
		GROUP BY node_id, (ts / 3600) * 3600, metric
		ON CONFLICT(node_id, hour, metric) DO UPDATE SET
			count = readings_hourly.count + excluded.count,
			sum   = readings_hourly.sum + excluded.sum,
			min   = MIN(readings_hourly.min, excluded.min),
			max   = MAX(readings_hourly.max, excluded.max)`, cutoff); err != nil {
		return 0, err
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM readings WHERE ts < ?`, cutoff)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, tx.Commit()
}

// HourlyPoint is one hourly aggregate.
type HourlyPoint struct {
	Hour  time.Time
	Count int
	Avg   float64
	Min   float64
	Max   float64
}

// Hourly returns hourly aggregates for one node and metric, oldest first.
func (s *Store) Hourly(ctx context.Context, nodeID, metric string) ([]HourlyPoint, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT hour, count, sum, min, max FROM readings_hourly
		WHERE node_id = ? AND metric = ? ORDER BY hour`, nodeID, metric)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []HourlyPoint
	for rows.Next() {
		var hour int64
		var p HourlyPoint
		var sum float64
		if err := rows.Scan(&hour, &p.Count, &sum, &p.Min, &p.Max); err != nil {
			return nil, err
		}
		p.Hour = time.Unix(hour, 0).UTC()
		p.Avg = sum / float64(p.Count)
		out = append(out, p)
	}
	return out, rows.Err()
}

// CountRaw returns how many raw readings exist (used by tests and logs).
func (s *Store) CountRaw(ctx context.Context) (int64, error) {
	var n int64
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM readings`).Scan(&n)
	return n, err
}
