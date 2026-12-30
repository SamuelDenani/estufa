package api

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/SamuelDenani/estufa/server/core/internal/events"
	"github.com/SamuelDenani/estufa/server/core/internal/ingest"
	"github.com/SamuelDenani/estufa/server/core/internal/photos"
	"github.com/SamuelDenani/estufa/server/core/internal/rules"
	"github.com/SamuelDenani/estufa/server/core/internal/testutil"
)

func TestReadings(t *testing.T) {
	st := testutil.Store(t)
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	for i := range 48 {
		ts := now.Add(-time.Duration(i+1) * 30 * time.Minute)
		if err := st.InsertReadings(context.Background(), "bench-1", ts, ts, map[string]float64{"soil_pct": float64(i)}); err != nil {
			t.Fatal(err)
		}
	}
	srv := httptest.NewServer((&Server{Store: st, Log: testutil.Logger(t),
		Now: func() time.Time { return now }}).PanelHandler(testGuard))
	t.Cleanup(srv.Close)

	var got seriesResponse
	getJSON(t, srv.URL+"/api/readings?node_id=bench-1&metric=soil_pct", &got)
	if len(got.Points) != 48 || got.StepS != 300 || got.Points[47].Avg != 0 {
		t.Errorf("last day: %d points, step %d", len(got.Points), got.StepS)
	}
	getJSON(t, srv.URL+"/api/readings?node_id=nobody&metric=soil_pct", &got)
	if got.Points == nil || len(got.Points) != 0 {
		t.Errorf("unknown node: %+v", got.Points)
	}
	for _, query := range []string{"", "node_id=bench-1", "node_id=bench-1&metric=secrets", "node_id=../x&metric=soil_pct",
		"node_id=bench-1&metric=soil_pct&from=yesterday", "node_id=bench-1&metric=soil_pct&from=10&to=5"} {
		res := get(t, srv.URL+"/api/readings?"+query, gardener)
		res.Body.Close()
		if res.StatusCode != http.StatusBadRequest {
			t.Errorf("%q: %d", query, res.StatusCode)
		}
	}
}

func TestPhotoPagesNeitherSkipNorRepeat(t *testing.T) {
	st := testutil.Store(t)
	ps := &photos.Store{DB: st.DB(), Dir: t.TempDir()}
	for i := range 7 {
		// Pairs share a second, as two cameras on the same hour do.
		if _, err := st.DB().Exec(`INSERT INTO photos(node_id, ts, path) VALUES ('cam-1', ?, ?)`, 1000+i/2, fmt.Sprint(i)); err != nil {
			t.Fatal(err)
		}
	}
	srv := httptest.NewServer((&Server{Store: st, Log: testutil.Logger(t), Photos: ps}).PanelHandler(testGuard))
	t.Cleanup(srv.Close)
	var ids []int64
	url := srv.URL + "/api/photos?limit=3"
	for range 4 {
		var page struct{ Photos []photos.Photo }
		getJSON(t, url, &page)
		if len(page.Photos) == 0 {
			break
		}
		for _, p := range page.Photos {
			ids = append(ids, p.ID)
		}
		url = srv.URL + "/api/photos?limit=3&before=" + itoa(ids[len(ids)-1])
	}
	if fmt.Sprint(ids) != "[7 6 5 4 3 2 1]" {
		t.Errorf("ids = %v", ids)
	}
	for _, query := range []string{"limit=0", "limit=201", "limit=x", "before=-1"} {
		res := get(t, srv.URL+"/api/photos?"+query, gardener)
		res.Body.Close()
		if res.StatusCode != http.StatusBadRequest {
			t.Errorf("%q: %d", query, res.StatusCode)
		}
	}
}

// stream opens /api/events and returns the next event on each call.
func stream(t *testing.T, url string) (next func() (kind, data string)) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, url+"/api/events", nil)
	req.Header.Set(LoginHeader, gardener)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { res.Body.Close() })
	if res.StatusCode != http.StatusOK || res.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("events: %d %s", res.StatusCode, res.Header.Get("Content-Type"))
	}
	lines := bufio.NewScanner(res.Body)
	return func() (kind, data string) {
		t.Helper()
		for lines.Scan() {
			switch line := lines.Text(); {
			case strings.HasPrefix(line, "event: "):
				kind = line[7:]
			case strings.HasPrefix(line, "data: "):
				data = line[6:]
			case line == "" && kind != "":
				return kind, data
			}
		}
		t.Fatalf("stream ended: %v", lines.Err())
		return "", ""
	}
}

func TestEventsFollowWhatTheGreenhouseDoes(t *testing.T) {
	st := testutil.Store(t)
	hub := &events.Hub{}
	clock := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	engine := &rules.Engine{DB: st.DB(), Rules: []rules.Rule{{ID: "soil_dry", Kind: rules.KindRange, Metric: "soil_pct",
		Limit: "min_soil_pct", Direction: rules.Below, Hysteresis: 5, Text: "seco"}}, Log: testutil.Logger(t), Events: hub}
	in := &ingest.Handler{Store: st, Log: testutil.Logger(t), Now: func() time.Time { return clock }, Listener: engine, Events: hub}
	ps := &photos.Store{DB: st.DB(), Dir: t.TempDir(), Tokens: map[string]string{"cam-1": "camtoken"}}
	server := &Server{Store: st, Rules: engine, Log: testutil.Logger(t), Photos: ps, Events: hub}
	srv := httptest.NewServer(server.PanelHandler(testGuard))
	t.Cleanup(srv.Close)
	nodes := httptest.NewServer(server.NodeHandler())
	t.Cleanup(nodes.Close)

	next := stream(t, srv.URL)
	expect := func(kind, part string) {
		t.Helper()
		if k, d := next(); k != kind || !strings.Contains(d, part) {
			t.Fatalf("event %s %s, want %s with %s", k, d, kind, part)
		}
	}
	reading := func(soil float64) {
		clock = clock.Add(time.Minute)
		in.Handle(context.Background(), "greenhouse/bench-1/telemetry", []byte(fmt.Sprintf(
			`{"schema":1,"node_id":"bench-1","ts":null,"air_temp_c":23.4,"air_rh_pct":55,"soil_raw":2100,"soil_pct":%v,"light_raw":900,"rssi_dbm":-60,"uptime_s":120}`, soil)))
	}
	expect("ready", "{}")
	in.Handle(context.Background(), "greenhouse/bench-1/status", []byte("online"))
	expect("node", `"status":"online"`)
	reading(10)
	expect("reading", `"soil_pct":10`)
	reading(10)
	expect("reading", `"soil_pct":10`)
	expect("request", `"state":"open"`)
	reading(60) // watered: the request closes by itself
	expect("reading", `"soil_pct":60`)
	expect("request", `"state":"done"`)

	req, _ := http.NewRequest(http.MethodPost, nodes.URL+"/api/photos?node_id=cam-1", bytes.NewReader([]byte{0xFF, 0xD8, 0xFF, 0xE0, 0xFF, 0xD9}))
	req.Header.Set("Authorization", "Bearer camtoken")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	expect("photo", `"node_id":"cam-1"`)
}

// SQLite has one connection. A screen that is open and not reading must not
// stop the greenhouse from writing.
func TestAnIdleStreamDoesNotHoldTheDatabase(t *testing.T) {
	st := testutil.Store(t)
	hub := &events.Hub{}
	in := &ingest.Handler{Store: st, Log: testutil.Logger(t), Now: time.Now, Events: hub}
	srv := httptest.NewServer((&Server{Store: st, Log: testutil.Logger(t), Events: hub}).PanelHandler(testGuard))
	t.Cleanup(srv.Close)
	for range 3 {
		stream(t, srv.URL) // connected, and nobody reads
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 200 {
			in.Handle(context.Background(), "greenhouse/bench-1/status", []byte("online"))
		}
		res := get(t, srv.URL+"/api/status", gardener)
		defer res.Body.Close()
		var body statusResponse
		if err := json.NewDecoder(res.Body).Decode(&body); err != nil || len(body.Nodes) != 1 {
			t.Errorf("status = %+v, %v", body, err)
		}
	}()
	select {
	case <-done:
	case <-time.After(8 * time.Second):
		t.Fatal("writes stopped behind an idle stream")
	}
}

func TestShutdownDoesNotWaitForStreams(t *testing.T) {
	ctx, stop := context.WithCancel(context.Background())
	srv := httptest.NewUnstartedServer((&Server{Store: testutil.Store(t), Log: testutil.Logger(t), Events: &events.Hub{}}).PanelHandler(testGuard))
	srv.Config.BaseContext = func(net.Listener) context.Context { return ctx }
	srv.Start()
	next := stream(t, srv.URL)
	next()
	stop()
	limit, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := srv.Config.Shutdown(limit); err != nil {
		t.Errorf("shutdown: %v", err)
	}
}
