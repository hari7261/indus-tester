// Package metrics implements lock-free online metric aggregation with HDR histograms.
package metrics

import (
	"sync"
	"sync/atomic"
	"time"
)

// Sample represents a single request measurement.
type Sample struct {
	Scenario   string
	Step       string
	StartTime  time.Time
	DurationNs int64
	StatusCode int
	IsError    bool
	Tags       map[string]string
}

// Collector receives metric samples.
type Collector interface {
	Record(s Sample)
}

// Snapshot is a point-in-time aggregated view of metrics.
type Snapshot struct {
	Timestamp  time.Time          `json:"timestamp"`
	Duration   time.Duration      `json:"duration"`
	TotalReqs  int64              `json:"total_requests"`
	TotalErrs  int64              `json:"total_errors"`
	ActiveVUs  int32              `json:"active_vus"`
	RPS        float64            `json:"rps"`
	ErrorRatio float64            `json:"error_ratio"`
	P50Ns      int64              `json:"p50_ns"`
	P90Ns      int64              `json:"p90_ns"`
	P95Ns      int64              `json:"p95_ns"`
	P99Ns      int64              `json:"p99_ns"`
	MinNs      int64              `json:"min_ns"`
	MaxNs      int64              `json:"max_ns"`
	MeanNs     int64              `json:"mean_ns"`
	ByScenario map[string]*Bucket `json:"by_scenario,omitempty"`
	ByStep     map[string]*Bucket `json:"by_step,omitempty"`
}

// Bucket is per-scenario or per-step stats.
type Bucket struct {
	TotalReqs  int64   `json:"total_requests"`
	TotalErrs  int64   `json:"total_errors"`
	RPS        float64 `json:"rps"`
	ErrorRatio float64 `json:"error_ratio"`
	P50Ns      int64   `json:"p50_ns"`
	P90Ns      int64   `json:"p90_ns"`
	P95Ns      int64   `json:"p95_ns"`
	P99Ns      int64   `json:"p99_ns"`
	MinNs      int64   `json:"min_ns"`
	MaxNs      int64   `json:"max_ns"`
	MeanNs     int64   `json:"mean_ns"`
}

// Aggregator collects samples and provides snapshots.
// It uses per-bucket HDR histograms and atomic counters for hot-path performance.
type Aggregator struct {
	startTime time.Time
	activeVUs atomic.Int32

	// Global counters (atomic, no lock on hot path)
	totalReqs atomic.Int64
	totalErrs atomic.Int64

	// Histogram for overall latency
	globalHist *hdrHistogram

	// Per-scenario and per-step histograms
	mu            sync.RWMutex
	scenarioHists map[string]*bucketAgg
	stepHists     map[string]*bucketAgg

	// Rolling window (1s buckets)
	windowMu     sync.Mutex
	windowSlots  []*windowSlot
	windowCursor int

	// Buffered channel for lock-free ingestion
	samples chan Sample
	done    chan struct{}
}

type bucketAgg struct {
	reqs atomic.Int64
	errs atomic.Int64
	hist *hdrHistogram
}

type windowSlot struct {
	timestamp time.Time
	reqs      int64
	errs      int64
}

const (
	windowSize    = 60 // 60 seconds of 1s slots
	sampleBufSize = 65536
)

// NewAggregator creates a new metric aggregator.
func NewAggregator() *Aggregator {
	slots := make([]*windowSlot, windowSize)
	for i := range slots {
		slots[i] = &windowSlot{}
	}

	a := &Aggregator{
		startTime:     time.Now(),
		globalHist:    newHDRHistogram(1, 60_000_000_000, 3), // 1ns to 60s, 3 sig figs
		scenarioHists: make(map[string]*bucketAgg),
		stepHists:     make(map[string]*bucketAgg),
		windowSlots:   slots,
		samples:       make(chan Sample, sampleBufSize),
		done:          make(chan struct{}),
	}

	go a.processLoop()
	return a
}

// Record submits a sample for processing (non-blocking with backpressure).
func (a *Aggregator) Record(s Sample) {
	select {
	case a.samples <- s:
	default:
		// Backpressure: drop sample rather than block the VU.
		// In production, this would increment a dropped counter.
		a.totalReqs.Add(1)
		if s.IsError {
			a.totalErrs.Add(1)
		}
	}
}

// SetActiveVUs updates the active VU gauge.
func (a *Aggregator) SetActiveVUs(n int32) {
	a.activeVUs.Store(n)
}

// Snapshot returns the current aggregate state.
func (a *Aggregator) Snapshot() Snapshot {
	elapsed := time.Since(a.startTime)
	totalReqs := a.totalReqs.Load()
	totalErrs := a.totalErrs.Load()

	var rps float64
	if elapsed > 0 {
		rps = float64(totalReqs) / elapsed.Seconds()
	}
	var errorRatio float64
	if totalReqs > 0 {
		errorRatio = float64(totalErrs) / float64(totalReqs)
	}

	snap := Snapshot{
		Timestamp:  time.Now(),
		Duration:   elapsed,
		TotalReqs:  totalReqs,
		TotalErrs:  totalErrs,
		ActiveVUs:  a.activeVUs.Load(),
		RPS:        rps,
		ErrorRatio: errorRatio,
		P50Ns:      a.globalHist.ValueAtPercentile(50),
		P90Ns:      a.globalHist.ValueAtPercentile(90),
		P95Ns:      a.globalHist.ValueAtPercentile(95),
		P99Ns:      a.globalHist.ValueAtPercentile(99),
		MinNs:      a.globalHist.Min(),
		MaxNs:      a.globalHist.Max(),
		MeanNs:     int64(a.globalHist.Mean()),
		ByScenario: make(map[string]*Bucket),
		ByStep:     make(map[string]*Bucket),
	}

	a.mu.RLock()
	defer a.mu.RUnlock()

	for name, b := range a.scenarioHists {
		snap.ByScenario[name] = b.toBucket(elapsed)
	}
	for name, b := range a.stepHists {
		snap.ByStep[name] = b.toBucket(elapsed)
	}

	return snap
}

// Stop drains remaining samples and stops the background processor.
func (a *Aggregator) Stop() {
	close(a.samples)
	<-a.done
}

func (a *Aggregator) processLoop() {
	defer close(a.done)
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()

	var windowReqs, windowErrs int64

	for {
		select {
		case s, ok := <-a.samples:
			if !ok {
				return
			}
			a.ingest(s)
			windowReqs++
			if s.IsError {
				windowErrs++
			}

		case <-ticker.C:
			a.windowMu.Lock()
			slot := a.windowSlots[a.windowCursor]
			slot.timestamp = time.Now()
			slot.reqs = windowReqs
			slot.errs = windowErrs
			a.windowCursor = (a.windowCursor + 1) % windowSize
			a.windowMu.Unlock()
			windowReqs = 0
			windowErrs = 0
		}
	}
}

func (a *Aggregator) ingest(s Sample) {
	a.totalReqs.Add(1)
	if s.IsError {
		a.totalErrs.Add(1)
	}

	a.globalHist.RecordValue(s.DurationNs)

	// Per-scenario
	a.mu.RLock()
	sb, ok := a.scenarioHists[s.Scenario]
	a.mu.RUnlock()
	if !ok {
		a.mu.Lock()
		sb, ok = a.scenarioHists[s.Scenario]
		if !ok {
			sb = newBucketAgg()
			a.scenarioHists[s.Scenario] = sb
		}
		a.mu.Unlock()
	}
	sb.record(s)

	// Per-step  (key = scenario/step)
	stepKey := s.Scenario + "/" + s.Step
	a.mu.RLock()
	stb, ok := a.stepHists[stepKey]
	a.mu.RUnlock()
	if !ok {
		a.mu.Lock()
		stb, ok = a.stepHists[stepKey]
		if !ok {
			stb = newBucketAgg()
			a.stepHists[stepKey] = stb
		}
		a.mu.Unlock()
	}
	stb.record(s)
}

func newBucketAgg() *bucketAgg {
	return &bucketAgg{
		hist: newHDRHistogram(1, 60_000_000_000, 3),
	}
}

func (b *bucketAgg) record(s Sample) {
	b.reqs.Add(1)
	if s.IsError {
		b.errs.Add(1)
	}
	b.hist.RecordValue(s.DurationNs)
}

func (b *bucketAgg) toBucket(elapsed time.Duration) *Bucket {
	reqs := b.reqs.Load()
	errs := b.errs.Load()
	var rps, errorRatio float64
	if elapsed > 0 {
		rps = float64(reqs) / elapsed.Seconds()
	}
	if reqs > 0 {
		errorRatio = float64(errs) / float64(reqs)
	}
	return &Bucket{
		TotalReqs:  reqs,
		TotalErrs:  errs,
		RPS:        rps,
		ErrorRatio: errorRatio,
		P50Ns:      b.hist.ValueAtPercentile(50),
		P90Ns:      b.hist.ValueAtPercentile(90),
		P95Ns:      b.hist.ValueAtPercentile(95),
		P99Ns:      b.hist.ValueAtPercentile(99),
		MinNs:      b.hist.Min(),
		MaxNs:      b.hist.Max(),
		MeanNs:     int64(b.hist.Mean()),
	}
}
