// Package rules watches readings and opens requests ("pedidos") when a value
// stays out of the range of the pot's plant profile, or when a node stops
// sending. It never acts on hardware.
package rules

import (
	"errors"
	"fmt"
	"os"
	"time"

	"gopkg.in/yaml.v3"
)

// Rule kinds.
const (
	KindRange   = "range"
	KindSilence = "silence"
)

// Directions of a range rule.
const (
	Below = "below"
	Above = "above"
)

// Profile fields a range rule can use as its limit.
var profileFields = map[string]bool{
	"min_air_rh": true, "max_air_rh": true,
	"min_soil_pct": true, "max_soil_pct": true,
	"min_air_temp_c": true, "max_air_temp_c": true,
}

// Rule is one entry of rules.yaml.
type Rule struct {
	ID         string        `yaml:"id"`
	Kind       string        `yaml:"kind"`
	Metric     string        `yaml:"metric"`
	Limit      string        `yaml:"limit"`
	Direction  string        `yaml:"direction"`
	Hysteresis float64       `yaml:"hysteresis"`
	For        time.Duration `yaml:"for"`
	Text       string        `yaml:"text"`
}

type file struct {
	Rules []Rule `yaml:"rules"`
}

// Parse reads and validates rules from YAML.
func Parse(data []byte) ([]Rule, error) {
	var f file
	if err := yaml.Unmarshal(data, &f); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for i := range f.Rules {
		r := &f.Rules[i]
		if r.Kind == "" {
			r.Kind = KindRange
		}
		if r.ID == "" || seen[r.ID] {
			return nil, fmt.Errorf("rule %d: missing or duplicate id %q", i, r.ID)
		}
		seen[r.ID] = true
		if r.Text == "" {
			return nil, fmt.Errorf("rule %s: missing text", r.ID)
		}
		if r.For < 0 || r.Hysteresis < 0 {
			return nil, fmt.Errorf("rule %s: negative for or hysteresis", r.ID)
		}
		switch r.Kind {
		case KindRange:
			if r.Metric == "" {
				return nil, fmt.Errorf("rule %s: missing metric", r.ID)
			}
			if !profileFields[r.Limit] {
				return nil, fmt.Errorf("rule %s: limit %q is not a profile field", r.ID, r.Limit)
			}
			if r.Direction != Below && r.Direction != Above {
				return nil, fmt.Errorf("rule %s: direction must be below or above", r.ID)
			}
		case KindSilence:
			if r.For <= 0 {
				return nil, fmt.Errorf("rule %s: silence needs a positive for", r.ID)
			}
		default:
			return nil, fmt.Errorf("rule %s: unknown kind %q", r.ID, r.Kind)
		}
	}
	if len(f.Rules) == 0 {
		return nil, errors.New("no rules")
	}
	return f.Rules, nil
}

// Load reads rules from a file.
func Load(path string) ([]Rule, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return Parse(data)
}
