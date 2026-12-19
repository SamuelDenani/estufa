package telemetry

import (
	"errors"
	"testing"
	"time"
)

var arrival = time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)

const valid = `{"schema":1,"node_id":"bench-1","ts":1797681600,"air_temp_c":24.1,"air_rh_pct":61.0,"soil_raw":2310,"soil_pct":42.5,"light_raw":1800,"rssi_dbm":-63,"uptime_s":3600}`

func TestParseValid(t *testing.T) {
	r, err := Parse("bench-1", []byte(valid), arrival)
	if err != nil {
		t.Fatal(err)
	}
	if r.NodeID != "bench-1" || !r.TS.Equal(time.Unix(1797681600, 0)) {
		t.Fatalf("got %+v", r)
	}
	want := map[string]float64{AirTempC: 24.1, AirRHPct: 61, SoilRaw: 2310, SoilPct: 42.5, LightRaw: 1800, RSSIDBm: -63, UptimeS: 3600}
	for k, v := range want {
		if r.Values[k] != v {
			t.Errorf("%s = %v, want %v", k, r.Values[k], v)
		}
	}
}

func TestParseNullFieldsAreSkipped(t *testing.T) {
	p := `{"schema":1,"node_id":"bench-1","ts":null,"air_temp_c":null,"air_rh_pct":null,"soil_raw":2310,"soil_pct":42.5,"light_raw":null,"rssi_dbm":-63,"uptime_s":10}`
	r, err := Parse("bench-1", []byte(p), arrival)
	if err != nil {
		t.Fatal(err)
	}
	if !r.TS.Equal(arrival) {
		t.Errorf("ts null should use arrival, got %v", r.TS)
	}
	for _, m := range []string{AirTempC, AirRHPct, LightRaw} {
		if _, ok := r.Values[m]; ok {
			t.Errorf("%s should be absent", m)
		}
	}
	if r.Values[SoilRaw] != 2310 {
		t.Errorf("soil_raw missing")
	}
}

func TestParseClockFarOffUsesArrival(t *testing.T) {
	p := `{"schema":1,"node_id":"bench-1","ts":86400,"soil_raw":1}`
	r, err := Parse("bench-1", []byte(p), arrival)
	if err != nil {
		t.Fatal(err)
	}
	if !r.TS.Equal(arrival) {
		t.Errorf("got %v", r.TS)
	}
}

func TestParseOutOfRangeIsDropped(t *testing.T) {
	p := `{"schema":1,"node_id":"bench-1","ts":null,"air_temp_c":250,"soil_pct":101,"soil_raw":2000}`
	r, err := Parse("bench-1", []byte(p), arrival)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Dropped) != 2 || r.Values[SoilRaw] != 2000 {
		t.Errorf("got %+v", r)
	}
}

func TestParseRejects(t *testing.T) {
	cases := map[string]string{
		"not json":       `{"schema":1,`,
		"no schema":      `{"node_id":"bench-1"}`,
		"schema 2":       `{"schema":2,"node_id":"bench-1"}`,
		"no node":        `{"schema":1}`,
		"bad node id":    `{"schema":1,"node_id":"Bench 1"}`,
		"topic mismatch": `{"schema":1,"node_id":"bench-2"}`,
		"string value":   `{"schema":1,"node_id":"bench-1","air_temp_c":"hot"}`,
		"float raw":      `{"schema":1,"node_id":"bench-1","soil_raw":12.5}`,
		"unknown field":  `{"schema":1,"node_id":"bench-1","pump":true}`,
		"string ts":      `{"schema":1,"node_id":"bench-1","ts":"now"}`,
	}
	for name, p := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := Parse("bench-1", []byte(p), arrival)
			if !errors.Is(err, ErrInvalid) {
				t.Fatalf("want ErrInvalid, got %v", err)
			}
		})
	}
}
