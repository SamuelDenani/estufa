// Package telemetry parses and validates the schema 1 payload that
// sensor-nodes publish on greenhouse/<node_id>/telemetry.
package telemetry

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"time"
)

// SchemaVersion is the only payload schema this core accepts.
const SchemaVersion = 1

// Metric names stored in the readings table.
const (
	AirTempC = "air_temp_c"
	AirRHPct = "air_rh_pct"
	SoilRaw  = "soil_raw"
	SoilPct  = "soil_pct"
	LightRaw = "light_raw"
	RSSIDBm  = "rssi_dbm"
	UptimeS  = "uptime_s"
)

// Metrics lists every metric in payload order.
var Metrics = []string{AirTempC, AirRHPct, SoilRaw, SoilPct, LightRaw, RSSIDBm, UptimeS}

// Physical limits per metric. A value outside them is a sensor glitch: the
// metric is dropped and the rest of the payload is kept.
var limits = map[string][2]float64{
	AirTempC: {-40, 85},
	AirRHPct: {0, 100},
	SoilRaw:  {0, 4095},
	SoilPct:  {0, 100},
	LightRaw: {0, 4095},
	RSSIDBm:  {-127, 0},
	UptimeS:  {0, math.MaxUint32},
}

var nodeIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)

// ValidNodeID reports whether id is a usable node id (lowercase, digits, -).
func ValidNodeID(id string) bool { return nodeIDPattern.MatchString(id) }

// Reading is a validated telemetry message.
type Reading struct {
	NodeID string
	// TS is the node time, or the arrival time when the node had no clock
	// (ts null) or sent a time too far from the arrival time.
	TS time.Time
	// Values holds only the metrics that came with a value; null fields are
	// absent.
	Values map[string]float64
	// Dropped lists metrics left out for being outside physical limits.
	Dropped []string
}

// ErrInvalid wraps every validation error.
var ErrInvalid = errors.New("invalid telemetry")

// maxClockSkew is how far the node clock may be from the arrival time before
// the arrival time is used instead.
const maxClockSkew = 24 * time.Hour

type payload struct {
	Schema   *int             `json:"schema"`
	NodeID   *string          `json:"node_id"`
	TS       *json.RawMessage `json:"ts"`
	AirTempC *json.RawMessage `json:"air_temp_c"`
	AirRHPct *json.RawMessage `json:"air_rh_pct"`
	SoilRaw  *json.RawMessage `json:"soil_raw"`
	SoilPct  *json.RawMessage `json:"soil_pct"`
	LightRaw *json.RawMessage `json:"light_raw"`
	RSSIDBm  *json.RawMessage `json:"rssi_dbm"`
	UptimeS  *json.RawMessage `json:"uptime_s"`
}

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, args...))
}

// Parse validates a payload received on the topic of topicNodeID at arrival.
func Parse(topicNodeID string, data []byte, arrival time.Time) (Reading, error) {
	var p payload
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		return Reading{}, invalid("bad json: %v", err)
	}
	if p.Schema == nil {
		return Reading{}, invalid("missing schema")
	}
	if *p.Schema != SchemaVersion {
		return Reading{}, invalid("unsupported schema %d", *p.Schema)
	}
	if p.NodeID == nil || !ValidNodeID(*p.NodeID) {
		return Reading{}, invalid("missing or bad node_id")
	}
	if *p.NodeID != topicNodeID {
		return Reading{}, invalid("node_id %q does not match topic node %q", *p.NodeID, topicNodeID)
	}

	r := Reading{NodeID: *p.NodeID, TS: arrival.UTC(), Values: map[string]float64{}}

	ts, ok, err := number(p.TS, true)
	if err != nil {
		return Reading{}, invalid("ts: %v", err)
	}
	if ok {
		nodeTime := time.Unix(int64(ts), 0).UTC()
		if d := nodeTime.Sub(arrival); d < maxClockSkew && d > -maxClockSkew {
			r.TS = nodeTime
		}
	}

	fields := []struct {
		name    string
		raw     *json.RawMessage
		integer bool
	}{
		{AirTempC, p.AirTempC, false},
		{AirRHPct, p.AirRHPct, false},
		{SoilRaw, p.SoilRaw, true},
		{SoilPct, p.SoilPct, false},
		{LightRaw, p.LightRaw, true},
		{RSSIDBm, p.RSSIDBm, true},
		{UptimeS, p.UptimeS, true},
	}
	for _, f := range fields {
		v, ok, err := number(f.raw, f.integer)
		if err != nil {
			return Reading{}, invalid("%s: %v", f.name, err)
		}
		if !ok {
			continue
		}
		lim := limits[f.name]
		if v < lim[0] || v > lim[1] {
			r.Dropped = append(r.Dropped, f.name)
			continue
		}
		r.Values[f.name] = v
	}
	return r, nil
}

// number decodes a JSON number. A missing field or null gives ok=false.
func number(raw *json.RawMessage, integer bool) (float64, bool, error) {
	if raw == nil || string(*raw) == "null" {
		return 0, false, nil
	}
	var v float64
	if err := json.Unmarshal(*raw, &v); err != nil {
		return 0, false, errors.New("not a number")
	}
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false, errors.New("not finite")
	}
	if integer && v != math.Trunc(v) {
		return 0, false, errors.New("not an integer")
	}
	return v, true, nil
}
