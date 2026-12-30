package api

import (
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/SamuelDenani/estufa/server/core/internal/store"
	"github.com/SamuelDenani/estufa/server/core/internal/telemetry"
)

// heartbeat keeps proxies from closing a quiet event stream.
const heartbeat = 25 * time.Second

type seriesResponse struct {
	NodeID string        `json:"node_id"`
	Metric string        `json:"metric"`
	From   time.Time     `json:"from"`
	To     time.Time     `json:"to"`
	StepS  int64         `json:"step_s"`
	Points []store.Point `json:"points"`
}

// readings serves GET /api/readings?node_id=&metric=&from=&to=. The times are
// epoch seconds; to defaults to now and from to 24 h before it. from=0 means
// since the first reading.
func (s *Server) readings(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	nodeID, metric := q.Get("node_id"), q.Get("metric")
	if !telemetry.ValidNodeID(nodeID) || !slices.Contains(telemetry.Metrics, metric) {
		writeError(w, http.StatusBadRequest, "node_id and a known metric are required")
		return
	}
	now := s.Now()
	to, okTo := epoch(q.Get("to"), now)
	from, okFrom := epoch(q.Get("from"), to.Add(-24*time.Hour))
	if !okTo || !okFrom || !from.Before(to) {
		writeError(w, http.StatusBadRequest, "from and to must be epoch seconds, from before to")
		return
	}
	series, err := s.Store.Series(r.Context(), nodeID, metric, from, to, now)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, seriesResponse{NodeID: nodeID, Metric: metric, From: series.From, To: series.To,
		StepS: int64(series.Step / time.Second), Points: series.Points})
}

func epoch(raw string, fallback time.Time) (time.Time, bool) {
	if raw == "" {
		return fallback, true
	}
	sec, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || sec < 0 || sec > 1<<40 {
		return time.Time{}, false
	}
	return time.Unix(sec, 0), true
}

// events serves GET /api/events as server-sent events. It never touches the
// database: a client reads the current state after it connects, and again
// whenever it reconnects.
func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	stream, stop := s.Events.Subscribe()
	defer stop()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	rc := http.NewResponseController(w)
	// The first bytes tell the client that it is connected.
	send := func(format string, args ...any) bool {
		// A client that stopped reading must not hold this goroutine for good.
		_ = rc.SetWriteDeadline(time.Now().Add(10 * time.Second))
		_, err := fmt.Fprintf(w, format, args...)
		return err == nil && rc.Flush() == nil
	}
	if !send("retry: 3000\nevent: ready\ndata: {}\n\n") {
		return
	}
	ticker := time.NewTicker(heartbeat)
	defer ticker.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-ticker.C:
			if !send(": still here\n\n") {
				return
			}
		case ev, open := <-stream:
			if !open || !send("event: %s\ndata: %s\n\n", ev.Type, ev.Data) {
				return
			}
		}
	}
}
