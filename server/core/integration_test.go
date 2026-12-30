package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"

	"github.com/SamuelDenani/estufa/server/core/internal/api"
	"github.com/SamuelDenani/estufa/server/core/internal/ingest"
	"github.com/SamuelDenani/estufa/server/core/internal/testutil"
)

// Needs a real broker. CI starts Mosquitto with the deploy config and sets
// MQTT_TEST_URL, MQTT_PASSWORD_CORE and MQTT_PASSWORD_BENCH_1.
func brokerEnv(t *testing.T) (url, corePw, nodePw string) {
	url = os.Getenv("MQTT_TEST_URL")
	if url == "" {
		t.Skip("MQTT_TEST_URL not set")
	}
	return url, os.Getenv("MQTT_PASSWORD_CORE"), os.Getenv("MQTT_PASSWORD_BENCH_1")
}

func TestIngestThroughBrokerShowsInStatus(t *testing.T) {
	url, corePw, nodePw := brokerEnv(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	st := testutil.Store(t)
	h := &ingest.Handler{Store: st, Log: testutil.Logger(t), Now: time.Now}
	core := ingest.Connect(ctx, ingest.MQTTConfig{
		URL: url, Username: "greenhouse-core", Password: corePw, ClientID: fmt.Sprintf("core-test-%d", time.Now().UnixNano()),
	}, h)
	defer core.Disconnect(100)
	for !core.IsConnectionOpen() {
		if ctx.Err() != nil {
			t.Fatal("the core did not reach the broker")
		}
		time.Sleep(50 * time.Millisecond)
	}
	time.Sleep(500 * time.Millisecond) // let the subscription land

	node := mqtt.NewClient(mqtt.NewClientOptions().AddBroker(url).
		SetClientID("bench-1-test").SetUsername("bench-1").SetPassword(nodePw))
	if tok := node.Connect(); tok.Wait() && tok.Error() != nil {
		t.Fatal(tok.Error())
	}
	defer node.Disconnect(100)
	payload := `{"schema":1,"node_id":"bench-1","ts":null,"air_temp_c":23.4,"air_rh_pct":55,"soil_raw":2100,"soil_pct":51.2,"light_raw":900,"rssi_dbm":-60,"uptime_s":120}`
	if tok := node.Publish("greenhouse/bench-1/telemetry", 1, false, payload); tok.Wait() && tok.Error() != nil {
		t.Fatal(tok.Error())
	}

	srv := httptest.NewServer((&api.Server{Store: st, Log: testutil.Logger(t)}).PanelHandler(api.Guard{Login: "gardener"}))
	defer srv.Close()

	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		req, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/status", nil)
		req.Header.Set(api.LoginHeader, "gardener")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		var body struct {
			Nodes []struct {
				ID      string                             `json:"id"`
				Metrics map[string]struct{ Value float64 } `json:"metrics"`
			} `json:"nodes"`
		}
		json.NewDecoder(res.Body).Decode(&body)
		res.Body.Close()
		if len(body.Nodes) == 1 && body.Nodes[0].Metrics["soil_pct"].Value == 51.2 {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatal("reading did not show up in /api/status")
}
