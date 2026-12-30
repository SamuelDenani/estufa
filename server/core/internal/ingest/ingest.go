// Package ingest turns MQTT messages into rows in the store.
package ingest

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/SamuelDenani/estufa/server/core/internal/events"
	"github.com/SamuelDenani/estufa/server/core/internal/store"
	"github.com/SamuelDenani/estufa/server/core/internal/telemetry"
)

// Topics the core subscribes to.
const (
	TelemetryTopic = "greenhouse/+/telemetry"
	StatusTopic    = "greenhouse/+/status"
)

// Listener is told about every stored reading, for the rules engine.
type Listener interface {
	OnReading(ctx context.Context, r telemetry.Reading) error
}

// Handler validates messages and writes them to the store.
type Handler struct {
	Store    *store.Store
	Log      *slog.Logger
	Now      func() time.Time
	Listener Listener
	Events   *events.Hub
}

// readingEvent and nodeEvent are what an open screen gets.
type readingEvent struct {
	NodeID string             `json:"node_id"`
	TS     time.Time          `json:"ts"`
	Values map[string]float64 `json:"values"`
}

type nodeEvent struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}

// nodeFromTopic returns <node_id> for greenhouse/<node_id>/<kind>.
func nodeFromTopic(topic, kind string) (string, bool) {
	parts := strings.Split(topic, "/")
	if len(parts) != 3 || parts[0] != "greenhouse" || parts[2] != kind {
		return "", false
	}
	if !telemetry.ValidNodeID(parts[1]) {
		return "", false
	}
	return parts[1], true
}

// Handle routes one message. It never returns an error: bad input is logged
// with the reason and dropped.
func (h *Handler) Handle(ctx context.Context, topic string, payload []byte) {
	switch {
	case strings.HasSuffix(topic, "/telemetry"):
		h.handleTelemetry(ctx, topic, payload)
	case strings.HasSuffix(topic, "/status"):
		h.handleStatus(ctx, topic, payload)
	default:
		h.Log.Debug("ignored topic", "topic", topic)
	}
}

func (h *Handler) handleTelemetry(ctx context.Context, topic string, payload []byte) {
	nodeID, ok := nodeFromTopic(topic, "telemetry")
	if !ok {
		h.Log.Warn("telemetry rejected", "topic", topic, "reason", "bad topic")
		return
	}
	arrival := h.Now().UTC()
	r, err := telemetry.Parse(nodeID, payload, arrival)
	if err != nil {
		h.Log.Warn("telemetry rejected", "topic", topic, "reason", err.Error())
		return
	}
	if len(r.Dropped) > 0 {
		h.Log.Warn("telemetry values out of range dropped", "node", nodeID, "metrics", r.Dropped)
	}
	if err := h.Store.InsertReadings(ctx, nodeID, r.TS, arrival, r.Values); err != nil {
		h.Log.Error("telemetry not stored", "node", nodeID, "err", err)
		return
	}
	h.Events.Publish(events.Reading, readingEvent{NodeID: nodeID, TS: r.TS.UTC(), Values: r.Values})
	if h.Listener != nil {
		if err := h.Listener.OnReading(ctx, r); err != nil {
			h.Log.Error("rules failed", "node", nodeID, "err", err)
		}
	}
}

func (h *Handler) handleStatus(ctx context.Context, topic string, payload []byte) {
	nodeID, ok := nodeFromTopic(topic, "status")
	if !ok {
		h.Log.Warn("status rejected", "topic", topic, "reason", "bad topic")
		return
	}
	status := strings.TrimSpace(string(payload))
	if status != "online" && status != "offline" {
		h.Log.Warn("status rejected", "topic", topic, "reason", "status must be online or offline")
		return
	}
	if err := h.Store.SetNodeStatus(ctx, nodeID, status, h.Now().UTC()); err != nil {
		h.Log.Error("status not stored", "node", nodeID, "err", err)
		return
	}
	h.Events.Publish(events.Node, nodeEvent{ID: nodeID, Status: status})
}
