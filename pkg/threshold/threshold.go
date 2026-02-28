// Package threshold evaluates pass/fail conditions against live metrics.
package threshold

import (
	"fmt"

	"github.com/indus-tester/indus-tester/pkg/metrics"
	"github.com/indus-tester/indus-tester/pkg/plan"
)

// Result represents the evaluation result of a single threshold.
type Result struct {
	Metric    string  `json:"metric"`
	Condition string  `json:"condition"`
	Target    float64 `json:"target"`
	Actual    float64 `json:"actual"`
	Passed    bool    `json:"passed"`
	Scenario  string  `json:"scenario,omitempty"`
}

// Engine evaluates thresholds against metrics snapshots.
type Engine struct {
	thresholds []plan.Threshold
}

// NewEngine creates a threshold engine with the given threshold definitions.
func NewEngine(thresholds []plan.Threshold) *Engine {
	return &Engine{thresholds: thresholds}
}

// Evaluate checks all thresholds against the current snapshot.
// Returns all results and whether all thresholds passed.
func (e *Engine) Evaluate(snap metrics.Snapshot) ([]Result, bool) {
	allPassed := true
	results := make([]Result, 0, len(e.thresholds))

	for _, th := range e.thresholds {
		actual := e.extractMetric(th, snap)
		passed := compare(actual, th.Condition, th.Value)
		if !passed {
			allPassed = false
		}
		results = append(results, Result{
			Metric:    th.Metric,
			Condition: fmt.Sprintf("%s %.2f", th.Condition, th.Value),
			Target:    th.Value,
			Actual:    actual,
			Passed:    passed,
			Scenario:  th.Scenario,
		})
	}

	return results, allPassed
}

func (e *Engine) extractMetric(th plan.Threshold, snap metrics.Snapshot) float64 {
	// If scenario-specific, look in ByScenario
	if th.Scenario != "" {
		if b, ok := snap.ByScenario[th.Scenario]; ok {
			return extractFromBucket(th.Metric, b)
		}
		return 0
	}

	// Global metrics
	switch th.Metric {
	case "p50":
		return float64(snap.P50Ns) / 1e6 // convert ns to ms
	case "p90":
		return float64(snap.P90Ns) / 1e6
	case "p95":
		return float64(snap.P95Ns) / 1e6
	case "p99":
		return float64(snap.P99Ns) / 1e6
	case "error_ratio":
		return snap.ErrorRatio
	case "rps":
		return snap.RPS
	default:
		return 0
	}
}

func extractFromBucket(metric string, b *metrics.Bucket) float64 {
	switch metric {
	case "p50":
		return float64(b.P50Ns) / 1e6
	case "p90":
		return float64(b.P90Ns) / 1e6
	case "p95":
		return float64(b.P95Ns) / 1e6
	case "p99":
		return float64(b.P99Ns) / 1e6
	case "error_ratio":
		return b.ErrorRatio
	case "rps":
		return b.RPS
	default:
		return 0
	}
}

func compare(actual float64, condition string, target float64) bool {
	switch condition {
	case "<":
		return actual < target
	case "<=":
		return actual <= target
	case ">":
		return actual > target
	case ">=":
		return actual >= target
	default:
		return false
	}
}
