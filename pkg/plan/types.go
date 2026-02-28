// Package plan defines the test plan schema and parser.
package plan

import "time"

// Plan is the top-level test plan loaded from YAML.
type Plan struct {
	Name       string               `yaml:"name" json:"name"`
	Scenarios  map[string]*Scenario `yaml:"scenarios" json:"scenarios"`
	Thresholds []Threshold          `yaml:"thresholds" json:"thresholds"`
}

// Scenario describes a single load scenario.
type Scenario struct {
	Duration  string       `yaml:"duration" json:"duration"`
	Profile   ProfileSpec  `yaml:"profile" json:"profile"`
	ThinkTime string       `yaml:"think_time,omitempty" json:"think_time,omitempty"`
	Steps     []Step       `yaml:"steps" json:"steps"`
	Parsed    ParsedTiming `yaml:"-" json:"-"` // filled after validation
}

// ProfileSpec defines the load profile.
type ProfileSpec struct {
	Type    ProfileType `yaml:"type" json:"type"`
	StartVU int         `yaml:"start_vus,omitempty" json:"start_vus,omitempty"`
	EndVU   int         `yaml:"end_vus,omitempty" json:"end_vus,omitempty"`
	VUs     int         `yaml:"vus,omitempty" json:"vus,omitempty"`
	// Step profile fields
	StepVUs      int    `yaml:"step_vus,omitempty" json:"step_vus,omitempty"`
	StepDuration string `yaml:"step_duration,omitempty" json:"step_duration,omitempty"`
	// Spike fields
	SpikeVUs      int    `yaml:"spike_vus,omitempty" json:"spike_vus,omitempty"`
	BaseVUs       int    `yaml:"base_vus,omitempty" json:"base_vus,omitempty"`
	SpikeDuration string `yaml:"spike_duration,omitempty" json:"spike_duration,omitempty"`
	SpikeAt       string `yaml:"spike_at,omitempty" json:"spike_at,omitempty"`
}

// ProfileType enumerates load profile types.
type ProfileType string

const (
	ProfileConstant ProfileType = "constant"
	ProfileRampUp   ProfileType = "ramp_up"
	ProfileRampDown ProfileType = "ramp_down"
	ProfileStep     ProfileType = "step"
	ProfileSpike    ProfileType = "spike"
)

// Step describes one HTTP request step in a scenario.
type Step struct {
	Name    string            `yaml:"name" json:"name"`
	Method  string            `yaml:"method" json:"method"`
	URL     string            `yaml:"url" json:"url"`
	Headers map[string]string `yaml:"headers,omitempty" json:"headers,omitempty"`
	Body    string            `yaml:"body,omitempty" json:"body,omitempty"`
	Timeout string            `yaml:"timeout,omitempty" json:"timeout,omitempty"`
	Tags    map[string]string `yaml:"tags,omitempty" json:"tags,omitempty"`
}

// Threshold defines a pass/fail condition.
type Threshold struct {
	Metric    string  `yaml:"metric" json:"metric"` // e.g. "p95", "error_ratio", "rps"
	Scenario  string  `yaml:"scenario,omitempty" json:"scenario,omitempty"`
	Condition string  `yaml:"condition" json:"condition"` // "<", ">", "<=", ">="
	Value     float64 `yaml:"value" json:"value"`
}

// ParsedTiming holds pre-parsed durations for a scenario.
type ParsedTiming struct {
	Duration  time.Duration
	ThinkTime time.Duration
}
