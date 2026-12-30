// Package photos stores the hourly pictures sent by camera-nodes.
package photos

import (
	"bytes"
	"context"
	"crypto/subtle"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/SamuelDenani/estufa/server/core/internal/telemetry"
)

// Retention is how long photos are kept.
const Retention = 30 * 24 * time.Hour

// MaxSize is the largest upload accepted. An SVGA JPEG is about 30 to 80 KB.
const MaxSize = 2 << 20

// maxClockSkew is how far a camera clock may be from the arrival time.
const maxClockSkew = 24 * time.Hour

// Errors returned by Save.
var (
	ErrUnauthorized = errors.New("unauthorized")
	ErrNotJPEG      = errors.New("not a jpeg")
)

// Photo is one stored picture.
type Photo struct {
	ID     int64     `json:"id"`
	NodeID string    `json:"node_id"`
	TS     time.Time `json:"ts"`
	Path   string    `json:"-"`
}

// Store writes photos to Dir and indexes them in the photos table.
type Store struct {
	DB  *sql.DB
	Dir string
	// Tokens maps a camera node id to its upload token.
	Tokens map[string]string
}

// ParseTokens reads "cam-1:token cam-2:token" (CAMERA_TOKENS).
func ParseTokens(s string) (map[string]string, error) {
	out := map[string]string{}
	for _, pair := range strings.Fields(s) {
		node, token, ok := strings.Cut(pair, ":")
		if !ok || !telemetry.ValidNodeID(node) {
			return nil, fmt.Errorf("bad CAMERA_TOKENS entry for %q", node)
		}
		if token == "" {
			continue // a camera named in the compose file that has no token yet
		}
		out[node] = token
	}
	return out, nil
}

// Authorized reports whether token is the upload token of nodeID.
func (s *Store) Authorized(nodeID, token string) bool {
	want, ok := s.Tokens[nodeID]
	if !ok || token == "" {
		// Compare anyway so timing does not reveal which node ids exist.
		subtle.ConstantTimeCompare([]byte(token), []byte("x"))
		return false
	}
	return subtle.ConstantTimeCompare([]byte(token), []byte(want)) == 1
}

// Save checks the token, writes the JPEG under Dir/<node>/<yyyy>/<mm>/<dd>/
// and records it. nodeTS is the camera clock; zero or far off uses arrival.
func (s *Store) Save(ctx context.Context, nodeID, token string, nodeTS, arrival time.Time, data []byte) (Photo, error) {
	if !telemetry.ValidNodeID(nodeID) || !s.Authorized(nodeID, token) {
		return Photo{}, ErrUnauthorized
	}
	if len(data) < 4 || !bytes.HasPrefix(data, []byte{0xFF, 0xD8, 0xFF}) {
		return Photo{}, ErrNotJPEG
	}
	ts := arrival.UTC()
	if !nodeTS.IsZero() {
		if d := nodeTS.Sub(arrival); d < maxClockSkew && d > -maxClockSkew {
			ts = nodeTS.UTC()
		}
	}
	ts = ts.Truncate(time.Second)

	rel := filepath.Join(nodeID, ts.Format("2006"), ts.Format("01"), ts.Format("02"),
		fmt.Sprintf("%s-%s.jpg", nodeID, ts.Format("20060102T150405Z")))
	full := filepath.Join(s.Dir, rel)
	if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
		return Photo{}, err
	}
	tmp := full + ".part"
	if err := os.WriteFile(tmp, data, 0o640); err != nil {
		return Photo{}, err
	}
	if err := os.Rename(tmp, full); err != nil {
		os.Remove(tmp)
		return Photo{}, err
	}
	var id int64
	if err := s.DB.QueryRowContext(ctx, `
		INSERT INTO photos(node_id, ts, path) VALUES (?, ?, ?)
		ON CONFLICT(path) DO UPDATE SET ts = excluded.ts RETURNING id`, nodeID, ts.Unix(), rel).Scan(&id); err != nil {
		return Photo{}, err
	}
	return Photo{ID: id, NodeID: nodeID, TS: ts, Path: rel}, nil
}

// List returns photos, newest first, optionally for one node and older than
// the photo with id before (0 starts at the newest).
func (s *Store) List(ctx context.Context, nodeID string, before int64, limit int) ([]Photo, error) {
	query := `SELECT id, node_id, ts, path FROM photos WHERE 1 = 1`
	var args []any
	if nodeID != "" {
		query += ` AND node_id = ?`
		args = append(args, nodeID)
	}
	if before > 0 {
		// Two cameras can share a second, so the id breaks the tie.
		query += ` AND (ts, id) < (SELECT ts, id FROM photos WHERE id = ?)`
		args = append(args, before)
	}
	query += ` ORDER BY ts DESC, id DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Photo{}
	for rows.Next() {
		var p Photo
		var ts int64
		if err := rows.Scan(&p.ID, &p.NodeID, &ts, &p.Path); err != nil {
			return nil, err
		}
		p.TS = time.Unix(ts, 0).UTC()
		out = append(out, p)
	}
	return out, rows.Err()
}

// Get returns one photo and its absolute file path.
func (s *Store) Get(ctx context.Context, id int64) (Photo, string, error) {
	var p Photo
	var ts int64
	err := s.DB.QueryRowContext(ctx, `SELECT id, node_id, ts, path FROM photos WHERE id = ?`, id).
		Scan(&p.ID, &p.NodeID, &ts, &p.Path)
	if err != nil {
		return Photo{}, "", err
	}
	p.TS = time.Unix(ts, 0).UTC()
	return p, filepath.Join(s.Dir, p.Path), nil
}

// Neighbors returns a photo with the ones taken just before and just after it
// by the same camera. Either is nil at the ends of the album.
func (s *Store) Neighbors(ctx context.Context, id int64) (photo Photo, older, newer *Photo, err error) {
	if photo, _, err = s.Get(ctx, id); err != nil {
		return Photo{}, nil, nil, err
	}
	next := func(query string) (*Photo, error) {
		var other int64
		err := s.DB.QueryRowContext(ctx, query, photo.NodeID, photo.TS.Unix(), id).Scan(&other)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		p, _, err := s.Get(ctx, other)
		return &p, err
	}
	older, err = next(`SELECT id FROM photos WHERE node_id = ? AND (ts, id) < (?, ?) ORDER BY ts DESC, id DESC LIMIT 1`)
	if err != nil {
		return Photo{}, nil, nil, err
	}
	newer, err = next(`SELECT id FROM photos WHERE node_id = ? AND (ts, id) > (?, ?) ORDER BY ts, id LIMIT 1`)
	return photo, older, newer, err
}

// Prune deletes photos older than the retention window, file and row.
func (s *Store) Prune(ctx context.Context, now time.Time) (int, error) {
	cutoff := now.Add(-Retention).Unix()
	rows, err := s.DB.QueryContext(ctx, `SELECT id, path FROM photos WHERE ts < ?`, cutoff)
	if err != nil {
		return 0, err
	}
	type old struct {
		id   int64
		path string
	}
	var olds []old
	for rows.Next() {
		var o old
		if err := rows.Scan(&o.id, &o.path); err != nil {
			rows.Close()
			return 0, err
		}
		olds = append(olds, o)
	}
	rows.Close()
	removed := 0
	for _, o := range olds {
		if err := os.Remove(filepath.Join(s.Dir, o.path)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return removed, err
		}
		if _, err := s.DB.ExecContext(ctx, `DELETE FROM photos WHERE id = ?`, o.id); err != nil {
			return removed, err
		}
		removed++
	}
	return removed, nil
}
