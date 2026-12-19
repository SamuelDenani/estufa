package ingest

import (
	"context"
	"testing"
	"time"

	"github.com/SamuelDenani/estufa/server/core/internal/testutil"
)

var now = time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)

func newHandler(t *testing.T) *Handler {
	return &Handler{Store: testutil.Store(t), Log: testutil.Logger(t), Now: func() time.Time { return now }}
}

func TestValidTelemetryIsStored(t *testing.T) {
	h := newHandler(t)
	ctx := context.Background()
	h.Handle(ctx, "greenhouse/bench-1/telemetry", []byte(`{"schema":1,"node_id":"bench-1","ts":null,"air_temp_c":24.1,"air_rh_pct":61,"soil_raw":2310,"soil_pct":42.5,"light_raw":null,"rssi_dbm":-63,"uptime_s":60}`))
	nodes, err := h.Store.Status(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(nodes) != 1 || nodes[0].Metrics["soil_pct"].Value != 42.5 {
		t.Fatalf("nodes = %+v", nodes)
	}
	if _, ok := nodes[0].Metrics["light_raw"]; ok {
		t.Error("null light_raw should not be stored")
	}
	if len(nodes[0].Metrics) != 6 {
		t.Errorf("metrics = %d, want 6", len(nodes[0].Metrics))
	}
}

func TestBrokenTelemetryIsNotStored(t *testing.T) {
	h := newHandler(t)
	ctx := context.Background()
	for _, p := range []string{`{"schema":1,`, `{"schema":9,"node_id":"bench-1"}`, `{"schema":1,"node_id":"other"}`} {
		h.Handle(ctx, "greenhouse/bench-1/telemetry", []byte(p))
	}
	h.Handle(ctx, "greenhouse/Bad Node/telemetry", []byte(`{"schema":1,"node_id":"bench-1"}`))
	n, _ := h.Store.CountRaw(ctx)
	nodes, _ := h.Store.Status(ctx)
	if n != 0 || len(nodes) != 0 {
		t.Fatalf("stored %d readings and %d nodes", n, len(nodes))
	}
}

func TestStatusMessages(t *testing.T) {
	h := newHandler(t)
	ctx := context.Background()
	h.Handle(ctx, "greenhouse/bench-1/status", []byte("online"))
	h.Handle(ctx, "greenhouse/bench-1/status", []byte("offline"))
	h.Handle(ctx, "greenhouse/bench-1/status", []byte("dancing"))
	nodes, _ := h.Store.Status(ctx)
	if len(nodes) != 1 || nodes[0].Status != "offline" {
		t.Fatalf("nodes = %+v", nodes)
	}
}
