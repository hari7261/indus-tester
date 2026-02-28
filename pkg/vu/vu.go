// Package vu implements the virtual user model.
package vu

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/indus-tester/indus-tester/pkg/executor"
	"github.com/indus-tester/indus-tester/pkg/metrics"
	"github.com/indus-tester/indus-tester/pkg/plan"
)

// VirtualUser represents a single virtual user executing steps in a loop.
type VirtualUser struct {
	ID        int
	Scenario  string
	Steps     []plan.Step
	ThinkTime time.Duration
	Executor  executor.Executor
	Collector metrics.Collector
	cancel    context.CancelFunc
	done      chan struct{}
}

// New creates a new VirtualUser.
func New(id int, scenario string, steps []plan.Step, thinkTime time.Duration, exec executor.Executor, collector metrics.Collector) *VirtualUser {
	return &VirtualUser{
		ID:        id,
		Scenario:  scenario,
		Steps:     steps,
		ThinkTime: thinkTime,
		Executor:  exec,
		Collector: collector,
		done:      make(chan struct{}),
	}
}

// Start begins the VU's execution loop in a goroutine.
func (v *VirtualUser) Start(ctx context.Context) {
	ctx, v.cancel = context.WithCancel(ctx)
	go v.run(ctx)
}

// Stop cancels the VU and waits for it to finish.
func (v *VirtualUser) Stop() {
	if v.cancel != nil {
		v.cancel()
	}
	<-v.done
}

func (v *VirtualUser) run(ctx context.Context) {
	defer close(v.done)
	for {
		for _, step := range v.Steps {
			if ctx.Err() != nil {
				return
			}
			result := v.Executor.Execute(ctx, step)
			v.Collector.Record(metrics.Sample{
				Scenario:   v.Scenario,
				Step:       step.Name,
				StartTime:  result.StartTime,
				DurationNs: result.Duration.Nanoseconds(),
				StatusCode: result.StatusCode,
				IsError:    result.IsError,
				Tags:       step.Tags,
			})
		}
		// Think time between iterations
		if v.ThinkTime > 0 {
			select {
			case <-ctx.Done():
				return
			case <-time.After(v.ThinkTime):
			}
		}
	}
}

// Pool manages a dynamic set of VUs for a scenario.
type Pool struct {
	mu        sync.Mutex
	scenario  string
	steps     []plan.Step
	thinkTime time.Duration
	exec      executor.Executor
	collector metrics.Collector
	vus       []*VirtualUser
	nextID    int
	active    atomic.Int32
	ctx       context.Context
	cancel    context.CancelFunc
}

// NewPool creates a VU pool.
func NewPool(ctx context.Context, scenario string, steps []plan.Step, thinkTime time.Duration, exec executor.Executor, collector metrics.Collector) *Pool {
	ctx, cancel := context.WithCancel(ctx)
	return &Pool{
		scenario:  scenario,
		steps:     steps,
		thinkTime: thinkTime,
		exec:      exec,
		collector: collector,
		ctx:       ctx,
		cancel:    cancel,
	}
}

// SetTarget adjusts the number of running VUs to the target.
func (p *Pool) SetTarget(target int) {
	p.mu.Lock()
	defer p.mu.Unlock()

	current := len(p.vus)
	if target > current {
		// Scale up
		for i := current; i < target; i++ {
			v := New(p.nextID, p.scenario, p.steps, p.thinkTime, p.exec, p.collector)
			p.nextID++
			v.Start(p.ctx)
			p.vus = append(p.vus, v)
			p.active.Add(1)
		}
	} else if target < current {
		// Scale down - stop excess VUs from the end
		toStop := p.vus[target:]
		p.vus = p.vus[:target]
		for _, v := range toStop {
			go func(vu *VirtualUser) {
				vu.Stop()
				p.active.Add(-1)
			}(v)
		}
	}
}

// ActiveVUs returns the count of currently running VUs.
func (p *Pool) ActiveVUs() int {
	return int(p.active.Load())
}

// StopAll stops all running VUs.
func (p *Pool) StopAll() {
	p.cancel()
	p.mu.Lock()
	vus := p.vus
	p.vus = nil
	p.mu.Unlock()
	for _, v := range vus {
		v.Stop()
		p.active.Add(-1)
	}
}
