// Package executor defines the request execution interface and HTTP implementation.
package executor

import (
	"context"
	"time"

	"github.com/indus-tester/indus-tester/pkg/plan"
)

// Result is the outcome of executing a single step.
type Result struct {
	StartTime  time.Time
	Duration   time.Duration
	StatusCode int
	IsError    bool
	Error      error
}

// Executor executes a plan step and returns a result.
type Executor interface {
	Execute(ctx context.Context, step plan.Step) Result
}
