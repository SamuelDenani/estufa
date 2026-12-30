package rules

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/SamuelDenani/estufa/server/core/internal/events"
	"github.com/SamuelDenani/estufa/server/core/internal/telemetry"
)

// Request states.
const (
	StateOpen      = "open"
	StateDone      = "done"
	StateDismissed = "dismissed"
)

// Request is one row of the requests table.
type Request struct {
	ID       int64      `json:"id"`
	Rule     string     `json:"rule"`
	NodeID   string     `json:"node_id"`
	OpenedAt time.Time  `json:"opened_at"`
	ClosedAt *time.Time `json:"closed_at"`
	State    string     `json:"state"`
	Text     string     `json:"text"`
}

// Notifier is told about every new request (phone push in #9).
type Notifier interface {
	RequestOpened(ctx context.Context, r Request) error
}

// Engine evaluates rules and keeps the requests table.
type Engine struct {
	DB       *sql.DB
	Rules    []Rule
	Log      *slog.Logger
	Notifier Notifier
	Events   *events.Hub

	mu sync.Mutex
}

// Profile is one plant profile.
type Profile struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	MinAirRH    float64 `json:"min_air_rh"`
	MaxAirRH    float64 `json:"max_air_rh"`
	MinSoilPct  float64 `json:"min_soil_pct"`
	MaxSoilPct  float64 `json:"max_soil_pct"`
	MinAirTempC float64 `json:"min_air_temp_c"`
	MaxAirTempC float64 `json:"max_air_temp_c"`
}

func (p Profile) field(name string) (float64, bool) {
	switch name {
	case "min_air_rh":
		return p.MinAirRH, true
	case "max_air_rh":
		return p.MaxAirRH, true
	case "min_soil_pct":
		return p.MinSoilPct, true
	case "max_soil_pct":
		return p.MaxSoilPct, true
	case "min_air_temp_c":
		return p.MinAirTempC, true
	case "max_air_temp_c":
		return p.MaxAirTempC, true
	}
	return 0, false
}

// Pot ties a node to a plant profile.
type Pot struct {
	ID        int64  `json:"id"`
	NodeID    string `json:"node_id"`
	ProfileID string `json:"profile_id"`
}

// DefaultProfile is given to a pot created for a new node.
const DefaultProfile = "generic"

// ErrNotFound is returned for unknown ids.
var ErrNotFound = errors.New("not found")

// ErrNotOpen is returned when closing a request that is already closed.
var ErrNotOpen = errors.New("request is not open")

type queryer interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// potFor returns the pot of a node, creating it with the default profile.
func potFor(ctx context.Context, q queryer, nodeID string) (Pot, Profile, error) {
	if _, err := q.ExecContext(ctx,
		`INSERT INTO pots(node_id, profile_id) VALUES (?, ?) ON CONFLICT(node_id) DO NOTHING`,
		nodeID, DefaultProfile); err != nil {
		return Pot{}, Profile{}, err
	}
	var pot Pot
	var p Profile
	err := q.QueryRowContext(ctx, `
		SELECT pots.id, pots.node_id, pots.profile_id, p.id, p.name, p.min_air_rh, p.max_air_rh,
		       p.min_soil_pct, p.max_soil_pct, p.min_air_temp_c, p.max_air_temp_c
		FROM pots JOIN plant_profiles p ON p.id = pots.profile_id
		WHERE pots.node_id = ?`, nodeID).Scan(&pot.ID, &pot.NodeID, &pot.ProfileID, &p.ID, &p.Name,
		&p.MinAirRH, &p.MaxAirRH, &p.MinSoilPct, &p.MaxSoilPct, &p.MinAirTempC, &p.MaxAirTempC)
	return pot, p, err
}

type ruleState struct {
	outSince   *time.Time
	suppressed bool
}

func loadState(ctx context.Context, q queryer, rule, nodeID string) (ruleState, error) {
	var out sql.NullInt64
	var suppressed int
	err := q.QueryRowContext(ctx,
		`SELECT out_since, suppressed FROM rule_state WHERE rule = ? AND node_id = ?`, rule, nodeID).
		Scan(&out, &suppressed)
	if errors.Is(err, sql.ErrNoRows) {
		return ruleState{}, nil
	}
	if err != nil {
		return ruleState{}, err
	}
	st := ruleState{suppressed: suppressed != 0}
	if out.Valid {
		t := time.Unix(out.Int64, 0).UTC()
		st.outSince = &t
	}
	return st, nil
}

func saveState(ctx context.Context, q queryer, rule, nodeID string, st ruleState) error {
	var out any
	if st.outSince != nil {
		out = st.outSince.Unix()
	}
	suppressed := 0
	if st.suppressed {
		suppressed = 1
	}
	_, err := q.ExecContext(ctx, `
		INSERT INTO rule_state(rule, node_id, out_since, suppressed) VALUES (?, ?, ?, ?)
		ON CONFLICT(rule, node_id) DO UPDATE SET out_since = excluded.out_since, suppressed = excluded.suppressed`,
		rule, nodeID, out, suppressed)
	return err
}

func openRequestID(ctx context.Context, q queryer, rule, nodeID string) (int64, bool, error) {
	var id int64
	err := q.QueryRowContext(ctx,
		`SELECT id FROM requests WHERE rule = ? AND node_id = ? AND state = 'open'`, rule, nodeID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	return id, err == nil, err
}

func closeRequest(ctx context.Context, q queryer, id int64, state string, at time.Time) error {
	res, err := q.ExecContext(ctx,
		`UPDATE requests SET state = ?, closed_at = ? WHERE id = ? AND state = 'open'`, state, at.Unix(), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotOpen
	}
	return nil
}

func insertRequest(ctx context.Context, q queryer, rule, nodeID, text string, at time.Time) (Request, error) {
	res, err := q.ExecContext(ctx,
		`INSERT INTO requests(rule, node_id, opened_at, state, text) VALUES (?, ?, ?, 'open', ?)`,
		rule, nodeID, at.Unix(), text)
	if err != nil {
		return Request{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Request{}, err
	}
	return Request{ID: id, Rule: rule, NodeID: nodeID, OpenedAt: at.UTC(), State: StateOpen, Text: text}, nil
}

func formatNumber(v float64) string {
	return strings.Replace(strconv.FormatFloat(v, 'f', 1, 64), ".", ",", 1)
}

func render(text string, pot Pot, nodeID string, value, limit float64) string {
	return strings.NewReplacer(
		"{pot}", strconv.FormatInt(pot.ID, 10),
		"{node}", nodeID,
		"{value}", formatNumber(value),
		"{limit}", formatNumber(limit),
	).Replace(text)
}

// OnReading evaluates every rule against a stored reading. It implements
// ingest.Listener.
func (e *Engine) OnReading(ctx context.Context, r telemetry.Reading) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	tx, err := e.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	pot, profile, err := potFor(ctx, tx, r.NodeID)
	if err != nil {
		return fmt.Errorf("pot for %s: %w", r.NodeID, err)
	}

	var opened []Request
	var closed []int64
	for _, rule := range e.Rules {
		switch rule.Kind {
		case KindSilence:
			// A reading means the node is talking again.
			id, ok, err := openRequestID(ctx, tx, rule.ID, r.NodeID)
			if err != nil {
				return err
			}
			if ok {
				if err := closeRequest(ctx, tx, id, StateDone, r.TS); err != nil {
					return err
				}
				closed = append(closed, id)
			}
			if err := saveState(ctx, tx, rule.ID, r.NodeID, ruleState{}); err != nil {
				return err
			}
		case KindRange:
			req, closedID, err := e.evalRange(ctx, tx, rule, pot, profile, r)
			if err != nil {
				return fmt.Errorf("rule %s: %w", rule.ID, err)
			}
			if req != nil {
				opened = append(opened, *req)
			}
			if closedID != 0 {
				closed = append(closed, closedID)
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	e.announceClosed(ctx, closed)
	e.notify(ctx, opened)
	return nil
}

// evalRange returns the request it opened, or the id of the one it closed.
func (e *Engine) evalRange(ctx context.Context, tx *sql.Tx, rule Rule, pot Pot, profile Profile, r telemetry.Reading) (opened *Request, closed int64, err error) {
	value, ok := r.Values[rule.Metric]
	if !ok {
		return nil, 0, nil
	}
	limit, _ := profile.field(rule.Limit)

	var out, back bool
	if rule.Direction == Below {
		out = value < limit
		back = value >= limit+rule.Hysteresis
	} else {
		out = value > limit
		back = value <= limit-rule.Hysteresis
	}

	st, err := loadState(ctx, tx, rule.ID, r.NodeID)
	if err != nil {
		return nil, 0, err
	}
	openID, isOpen, err := openRequestID(ctx, tx, rule.ID, r.NodeID)
	if err != nil {
		return nil, 0, err
	}

	if back {
		if isOpen {
			if err := closeRequest(ctx, tx, openID, StateDone, r.TS); err != nil {
				return nil, 0, err
			}
		}
		return nil, openID, saveState(ctx, tx, rule.ID, r.NodeID, ruleState{})
	}
	if isOpen {
		return nil, 0, nil
	}
	if !out {
		// Between the limit and limit plus hysteresis: not asking, but the
		// "for" timer restarts.
		st.outSince = nil
		return nil, 0, saveState(ctx, tx, rule.ID, r.NodeID, st)
	}
	if st.outSince == nil {
		t := r.TS
		st.outSince = &t
		return nil, 0, saveState(ctx, tx, rule.ID, r.NodeID, st)
	}
	if st.suppressed || r.TS.Sub(*st.outSince) < rule.For {
		return nil, 0, nil
	}
	req, err := insertRequest(ctx, tx, rule.ID, r.NodeID, render(rule.Text, pot, r.NodeID, value, limit), r.TS)
	if err != nil {
		return nil, 0, err
	}
	return &req, 0, nil
}

// CheckSilence opens a request for every node not heard from for longer than
// each silence rule allows. Call it every minute.
func (e *Engine) CheckSilence(ctx context.Context, now time.Time) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	tx, err := e.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	type node struct {
		id       string
		lastSeen time.Time
	}
	rows, err := tx.QueryContext(ctx, `SELECT id, last_seen FROM nodes`)
	if err != nil {
		return err
	}
	var nodes []node
	for rows.Next() {
		var n node
		var seen int64
		if err := rows.Scan(&n.id, &seen); err != nil {
			rows.Close()
			return err
		}
		n.lastSeen = time.Unix(seen, 0).UTC()
		nodes = append(nodes, n)
	}
	rows.Close()

	var opened []Request
	for _, rule := range e.Rules {
		if rule.Kind != KindSilence {
			continue
		}
		for _, n := range nodes {
			if now.Sub(n.lastSeen) < rule.For {
				continue
			}
			if _, ok, err := openRequestID(ctx, tx, rule.ID, n.id); err != nil || ok {
				if err != nil {
					return err
				}
				continue
			}
			st, err := loadState(ctx, tx, rule.ID, n.id)
			if err != nil {
				return err
			}
			if st.suppressed {
				continue
			}
			pot, _, err := potFor(ctx, tx, n.id)
			if err != nil {
				return err
			}
			req, err := insertRequest(ctx, tx, rule.ID, n.id, render(rule.Text, pot, n.id, 0, 0), now)
			if err != nil {
				return err
			}
			opened = append(opened, req)
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	e.notify(ctx, opened)
	return nil
}

// announceClosed tells open screens about requests that closed by themselves.
// Call it after the commit.
func (e *Engine) announceClosed(ctx context.Context, ids []int64) {
	for _, id := range ids {
		r, err := getRequest(ctx, e.DB, id)
		if err != nil {
			e.Log.Error("closed request not announced", "id", id, "err", err)
			continue
		}
		e.Events.Publish(events.Request, r)
	}
}

func (e *Engine) notify(ctx context.Context, opened []Request) {
	for _, r := range opened {
		e.Events.Publish(events.Request, r)
		e.Log.Info("request opened", "id", r.ID, "rule", r.Rule, "node", r.NodeID)
		if e.Notifier == nil {
			continue
		}
		if err := e.Notifier.RequestOpened(ctx, r); err != nil {
			e.Log.Error("notify failed", "id", r.ID, "err", err)
		}
	}
}

// Close marks an open request as done or dismissed by the user. Done restarts
// the "for" timer; dismissed stays quiet until the value is back in range.
func (e *Engine) Close(ctx context.Context, id int64, state string, at time.Time) (Request, error) {
	if state != StateDone && state != StateDismissed {
		return Request{}, fmt.Errorf("bad state %q", state)
	}
	e.mu.Lock()
	defer e.mu.Unlock()

	tx, err := e.DB.BeginTx(ctx, nil)
	if err != nil {
		return Request{}, err
	}
	defer tx.Rollback()

	req, err := getRequest(ctx, tx, id)
	if err != nil {
		return Request{}, err
	}
	if req.State != StateOpen {
		return Request{}, ErrNotOpen
	}
	if err := closeRequest(ctx, tx, id, state, at); err != nil {
		return Request{}, err
	}
	st := ruleState{suppressed: state == StateDismissed}
	if state == StateDismissed {
		prev, err := loadState(ctx, tx, req.Rule, req.NodeID)
		if err != nil {
			return Request{}, err
		}
		st.outSince = prev.outSince
	}
	if err := saveState(ctx, tx, req.Rule, req.NodeID, st); err != nil {
		return Request{}, err
	}
	if err := tx.Commit(); err != nil {
		return Request{}, err
	}
	closed := at.UTC()
	req.State, req.ClosedAt = state, &closed
	e.Events.Publish(events.Request, req)
	return req, nil
}

func getRequest(ctx context.Context, q queryer, id int64) (Request, error) {
	var r Request
	var opened int64
	var closed sql.NullInt64
	err := q.QueryRowContext(ctx,
		`SELECT id, rule, node_id, opened_at, closed_at, state, text FROM requests WHERE id = ?`, id).
		Scan(&r.ID, &r.Rule, &r.NodeID, &opened, &closed, &r.State, &r.Text)
	if errors.Is(err, sql.ErrNoRows) {
		return Request{}, ErrNotFound
	}
	if err != nil {
		return Request{}, err
	}
	r.OpenedAt = time.Unix(opened, 0).UTC()
	if closed.Valid {
		t := time.Unix(closed.Int64, 0).UTC()
		r.ClosedAt = &t
	}
	return r, nil
}

// Get returns one request.
func (e *Engine) Get(ctx context.Context, id int64) (Request, error) {
	return getRequest(ctx, e.DB, id)
}

// List returns requests, newest first, optionally filtered by state.
func (e *Engine) List(ctx context.Context, state string) ([]Request, error) {
	query := `SELECT id, rule, node_id, opened_at, closed_at, state, text FROM requests`
	var args []any
	if state != "" {
		query += ` WHERE state = ?`
		args = append(args, state)
	}
	query += ` ORDER BY opened_at DESC, id DESC LIMIT 200`
	rows, err := e.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Request{}
	for rows.Next() {
		var r Request
		var opened int64
		var closed sql.NullInt64
		if err := rows.Scan(&r.ID, &r.Rule, &r.NodeID, &opened, &closed, &r.State, &r.Text); err != nil {
			return nil, err
		}
		r.OpenedAt = time.Unix(opened, 0).UTC()
		if closed.Valid {
			t := time.Unix(closed.Int64, 0).UTC()
			r.ClosedAt = &t
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// SetPotProfile changes the plant profile of a pot.
func (e *Engine) SetPotProfile(ctx context.Context, potID int64, profileID string) (Pot, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	var exists int
	if err := e.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM plant_profiles WHERE id = ?`, profileID).Scan(&exists); err != nil {
		return Pot{}, err
	}
	if exists == 0 {
		return Pot{}, fmt.Errorf("profile %q: %w", profileID, ErrNotFound)
	}
	res, err := e.DB.ExecContext(ctx, `UPDATE pots SET profile_id = ? WHERE id = ?`, profileID, potID)
	if err != nil {
		return Pot{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Pot{}, fmt.Errorf("pot %d: %w", potID, ErrNotFound)
	}
	var p Pot
	err = e.DB.QueryRowContext(ctx, `SELECT id, node_id, profile_id FROM pots WHERE id = ?`, potID).
		Scan(&p.ID, &p.NodeID, &p.ProfileID)
	return p, err
}

// Pots lists every pot.
func (e *Engine) Pots(ctx context.Context) ([]Pot, error) {
	rows, err := e.DB.QueryContext(ctx, `SELECT id, node_id, profile_id FROM pots ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Pot{}
	for rows.Next() {
		var p Pot
		if err := rows.Scan(&p.ID, &p.NodeID, &p.ProfileID); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// Profiles lists every plant profile.
func (e *Engine) Profiles(ctx context.Context) ([]Profile, error) {
	rows, err := e.DB.QueryContext(ctx, `SELECT id, name, min_air_rh, max_air_rh, min_soil_pct, max_soil_pct,
		min_air_temp_c, max_air_temp_c FROM plant_profiles ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Profile{}
	for rows.Next() {
		var p Profile
		if err := rows.Scan(&p.ID, &p.Name, &p.MinAirRH, &p.MaxAirRH, &p.MinSoilPct, &p.MaxSoilPct,
			&p.MinAirTempC, &p.MaxAirTempC); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
