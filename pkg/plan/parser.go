package plan

import (
	"fmt"
	"os"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// LoadFile reads and parses a YAML plan file.
func LoadFile(path string) (*Plan, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading plan file %s: %w", path, err)
	}
	return Parse(data)
}

// Parse parses raw YAML bytes into a Plan.
func Parse(data []byte) (*Plan, error) {
	var p Plan
	if err := yaml.Unmarshal(data, &p); err != nil {
		return nil, fmt.Errorf("parsing plan YAML: %w", err)
	}
	if err := Validate(&p); err != nil {
		return nil, err
	}
	return &p, nil
}

// Validate checks structural correctness and parses durations.
func Validate(p *Plan) error {
	if p.Name == "" {
		return fmt.Errorf("plan: name is required")
	}
	if len(p.Scenarios) == 0 {
		return fmt.Errorf("plan %q: at least one scenario is required", p.Name)
	}

	for name, sc := range p.Scenarios {
		if err := validateScenario(name, sc); err != nil {
			return err
		}
	}

	for i, th := range p.Thresholds {
		if err := validateThreshold(i, th, p); err != nil {
			return err
		}
	}

	return nil
}

func validateScenario(name string, sc *Scenario) error {
	prefix := fmt.Sprintf("scenario %q", name)

	dur, err := time.ParseDuration(sc.Duration)
	if err != nil || dur <= 0 {
		return fmt.Errorf("%s: invalid duration %q", prefix, sc.Duration)
	}
	sc.Parsed.Duration = dur

	if sc.ThinkTime != "" {
		tt, err := time.ParseDuration(sc.ThinkTime)
		if err != nil || tt < 0 {
			return fmt.Errorf("%s: invalid think_time %q", prefix, sc.ThinkTime)
		}
		sc.Parsed.ThinkTime = tt
	}

	if err := validateProfile(prefix, sc.Profile, dur); err != nil {
		return err
	}

	if len(sc.Steps) == 0 {
		return fmt.Errorf("%s: at least one step is required", prefix)
	}
	for i, step := range sc.Steps {
		if step.Name == "" {
			return fmt.Errorf("%s step[%d]: name is required", prefix, i)
		}
		if step.URL == "" {
			return fmt.Errorf("%s step %q: url is required", prefix, step.Name)
		}
		method := strings.ToUpper(step.Method)
		if method == "" {
			method = "GET"
		}
		sc.Steps[i].Method = method

		if step.Timeout != "" {
			if _, err := time.ParseDuration(step.Timeout); err != nil {
				return fmt.Errorf("%s step %q: invalid timeout %q", prefix, step.Name, step.Timeout)
			}
		}
	}

	return nil
}

func validateProfile(prefix string, ps ProfileSpec, dur time.Duration) error {
	switch ps.Type {
	case ProfileConstant:
		if ps.VUs <= 0 {
			return fmt.Errorf("%s profile: constant requires vus > 0", prefix)
		}
	case ProfileRampUp:
		if ps.StartVU < 0 || ps.EndVU <= 0 {
			return fmt.Errorf("%s profile: ramp_up requires start_vus >= 0 and end_vus > 0", prefix)
		}
	case ProfileRampDown:
		if ps.StartVU <= 0 || ps.EndVU < 0 {
			return fmt.Errorf("%s profile: ramp_down requires start_vus > 0 and end_vus >= 0", prefix)
		}
	case ProfileStep:
		if ps.StartVU < 0 || ps.StepVUs <= 0 {
			return fmt.Errorf("%s profile: step requires start_vus >= 0 and step_vus > 0", prefix)
		}
		if ps.StepDuration != "" {
			if _, err := time.ParseDuration(ps.StepDuration); err != nil {
				return fmt.Errorf("%s profile: invalid step_duration %q", prefix, ps.StepDuration)
			}
		}
	case ProfileSpike:
		if ps.BaseVUs <= 0 || ps.SpikeVUs <= 0 {
			return fmt.Errorf("%s profile: spike requires base_vus > 0 and spike_vus > 0", prefix)
		}
	default:
		return fmt.Errorf("%s profile: unknown type %q (must be constant|ramp_up|ramp_down|step|spike)", prefix, ps.Type)
	}
	return nil
}

func validateThreshold(i int, th Threshold, p *Plan) error {
	prefix := fmt.Sprintf("threshold[%d]", i)
	validMetrics := map[string]bool{
		"p50": true, "p90": true, "p95": true, "p99": true,
		"error_ratio": true, "rps": true,
	}
	if !validMetrics[th.Metric] {
		return fmt.Errorf("%s: unknown metric %q", prefix, th.Metric)
	}
	validConds := map[string]bool{"<": true, ">": true, "<=": true, ">=": true}
	if !validConds[th.Condition] {
		return fmt.Errorf("%s: invalid condition %q", prefix, th.Condition)
	}
	if th.Scenario != "" {
		if _, ok := p.Scenarios[th.Scenario]; !ok {
			return fmt.Errorf("%s: references unknown scenario %q", prefix, th.Scenario)
		}
	}
	return nil
}
