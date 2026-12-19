package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/SamuelDenani/estufa/server/core/internal/testutil"
)

func TestStatus(t *testing.T) {
	st := testutil.Store(t)
	ts := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	if err := st.InsertReadings(context.Background(), "bench-1", ts, ts, map[string]float64{"soil_pct": 42.5}); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer((&Server{Store: st, Log: testutil.Logger(t)}).Handler())
	defer srv.Close()

	res, err := http.Get(srv.URL + "/api/status")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var body struct {
		Nodes []struct {
			ID       string `json:"id"`
			LastSeen string `json:"last_seen"`
			Metrics  map[string]struct {
				Value float64 `json:"value"`
			} `json:"metrics"`
		} `json:"nodes"`
	}
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if len(body.Nodes) != 1 || body.Nodes[0].ID != "bench-1" || body.Nodes[0].Metrics["soil_pct"].Value != 42.5 {
		t.Fatalf("body = %+v", body)
	}
	if body.Nodes[0].LastSeen != "2026-12-19T12:00:00Z" {
		t.Errorf("last_seen = %s", body.Nodes[0].LastSeen)
	}
}

func TestStatusEmpty(t *testing.T) {
	srv := httptest.NewServer((&Server{Store: testutil.Store(t), Log: testutil.Logger(t)}).Handler())
	defer srv.Close()
	res, err := http.Get(srv.URL + "/api/status")
	if err != nil {
		t.Fatal(err)
	}
	var body map[string][]any
	json.NewDecoder(res.Body).Decode(&body)
	if body["nodes"] == nil {
		t.Error("nodes should be an empty list, not null")
	}
}
