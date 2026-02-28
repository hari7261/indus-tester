// Package agent implements the INDUS Tester agent service.
// The agent receives scenario assignments from the controller,
// runs local VU schedulers, and streams metrics back.
package agent

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"google.golang.org/grpc"
	"google.golang.org/grpc/keepalive"

	pb "github.com/indus-tester/indus-tester/internal/proto"
	"github.com/indus-tester/indus-tester/pkg/executor"
	"github.com/indus-tester/indus-tester/pkg/metrics"
	"github.com/indus-tester/indus-tester/pkg/observability"
	"github.com/indus-tester/indus-tester/pkg/plan"
	"github.com/indus-tester/indus-tester/pkg/vu"
)

// Config configures the agent.
type Config struct {
	AgentID     string
	GRPCAddr    string // e.g. ":50052"
	MetricsAddr string // e.g. ":9091"
}

// Server is the agent gRPC server.
type Server struct {
	cfg     Config
	logger  *slog.Logger
	promMet *observability.Metrics
	grpcSrv *grpc.Server
	httpSrv *http.Server

	mu        sync.Mutex
	scenarios map[string]*scenarioRunner
	activeVUs atomic.Int32
}

type scenarioRunner struct {
	pool      *vu.Pool
	agg       *metrics.Aggregator
	cancel    context.CancelFunc
	startTime time.Time
	duration  time.Duration
}

// NewServer creates a new agent server.
func NewServer(cfg Config) *Server {
	logger := observability.NewLogger("agent", "").With(slog.String("agent_id", cfg.AgentID))
	reg := prometheus.DefaultRegisterer
	promMet := observability.NewMetrics(reg, "agent")

	return &Server{
		cfg:       cfg,
		logger:    logger,
		promMet:   promMet,
		scenarios: make(map[string]*scenarioRunner),
	}
}

// Run starts the agent gRPC and metrics servers. Blocks until ctx is cancelled.
func (s *Server) Run(ctx context.Context) error {
	s.grpcSrv = grpc.NewServer(
		grpc.KeepaliveParams(keepalive.ServerParameters{
			Time:    10 * time.Second,
			Timeout: 5 * time.Second,
		}),
		grpc.MaxRecvMsgSize(16<<20),
	)
	pb.RegisterAgentServer(s.grpcSrv, s)

	lis, err := net.Listen("tcp", s.cfg.GRPCAddr)
	if err != nil {
		return fmt.Errorf("agent listen %s: %w", s.cfg.GRPCAddr, err)
	}

	// Metrics HTTP server
	mux := http.NewServeMux()
	mux.Handle("/metrics", observability.Handler())
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	s.httpSrv = &http.Server{Addr: s.cfg.MetricsAddr, Handler: mux}

	errCh := make(chan error, 2)

	go func() {
		s.logger.Info("agent gRPC server starting", "addr", s.cfg.GRPCAddr)
		if err := s.grpcSrv.Serve(lis); err != nil {
			errCh <- fmt.Errorf("gRPC serve: %w", err)
		}
	}()

	go func() {
		s.logger.Info("agent metrics server starting", "addr", s.cfg.MetricsAddr)
		if err := s.httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			errCh <- fmt.Errorf("metrics serve: %w", err)
		}
	}()

	select {
	case <-ctx.Done():
		s.logger.Info("agent shutting down")
		s.grpcSrv.GracefulStop()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = s.httpSrv.Shutdown(shutdownCtx)
		s.stopAllScenarios()
		return nil
	case err := <-errCh:
		return err
	}
}

// ─── gRPC: RunScenario (bidirectional stream) ───────────────────────────────

func (s *Server) RunScenario(stream pb.IndusAgent_RunScenarioServer) error {
	s.logger.Info("RunScenario stream opened")

	ctx := stream.Context()
	metricsCh := make(chan *pb.MetricsBatch, 256)

	// Background sender: stream metric batches back to controller
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for batch := range metricsCh {
			if err := stream.Send(batch); err != nil {
				s.logger.Error("failed to send metrics", "error", err)
				return
			}
		}
	}()

	// Metric flush ticker: collect samples and send batches
	flushDone := make(chan struct{})
	go func() {
		defer close(flushDone)
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.flushMetrics(metricsCh)
			}
		}
	}()

	// Receive commands from controller
	for {
		cmd, err := stream.Recv()
		if err == io.EOF {
			break
		}
		if err != nil {
			s.logger.Error("recv error", "error", err)
			break
		}
		s.handleCommand(ctx, cmd)
	}

	// Cleanup
	s.stopAllScenarios()
	<-flushDone
	// Final flush
	s.flushMetrics(metricsCh)
	close(metricsCh)
	wg.Wait()

	s.logger.Info("RunScenario stream closed")
	return nil
}

// Heartbeat responds to controller heartbeat checks.
func (s *Server) Heartbeat(ctx context.Context, req *pb.HeartbeatRequest) (*pb.HeartbeatResponse, error) {
	return &pb.HeartbeatResponse{Ok: true}, nil
}

// ─── Command handlers ───────────────────────────────────────────────────────

func (s *Server) handleCommand(ctx context.Context, cmd *pb.AgentCommand) {
	if cmd.Assign != nil {
		s.handleAssign(ctx, cmd.Assign)
	}
	if cmd.Adjust != nil {
		s.handleAdjust(cmd.Adjust)
	}
	if cmd.Stop != nil {
		s.handleStop(cmd.Stop)
	}
}

func (s *Server) handleAssign(ctx context.Context, assign *pb.AssignScenario) {
	s.logger.Info("assigning scenario",
		"scenario", assign.ScenarioName,
		"run_id", assign.RunID,
		"target_vus", assign.TargetVUs,
	)

	steps := convertSteps(assign.Spec.Steps)
	thinkTime := parseDuration(assign.Spec.ThinkTime)
	duration := parseDuration(assign.Spec.Duration)

	exec := executor.NewHTTPExecutor()
	agg := metrics.NewAggregator()

	scenarioCtx, cancel := context.WithTimeout(ctx, duration+10*time.Second)

	pool := vu.NewPool(scenarioCtx, assign.ScenarioName, steps, thinkTime, exec, agg)
	pool.SetTarget(int(assign.TargetVUs))

	runner := &scenarioRunner{
		pool:      pool,
		agg:       agg,
		cancel:    cancel,
		startTime: time.Now(),
		duration:  duration,
	}

	s.mu.Lock()
	s.scenarios[assign.ScenarioName] = runner
	s.mu.Unlock()

	s.activeVUs.Add(assign.TargetVUs)
	s.promMet.ActiveVUs.WithLabelValues(assign.ScenarioName).Set(float64(assign.TargetVUs))

	// Schedule automatic stop
	go func() {
		select {
		case <-scenarioCtx.Done():
		case <-time.After(duration):
			s.logger.Info("scenario duration elapsed", "scenario", assign.ScenarioName)
			s.handleStop(&pb.StopScenario{
				RunID:        assign.RunID,
				ScenarioName: assign.ScenarioName,
			})
		}
	}()
}

func (s *Server) handleAdjust(adjust *pb.AdjustVUs) {
	s.logger.Info("adjusting VUs",
		"scenario", adjust.ScenarioName,
		"target_vus", adjust.TargetVUs,
	)

	s.mu.Lock()
	runner, ok := s.scenarios[adjust.ScenarioName]
	s.mu.Unlock()

	if !ok {
		s.logger.Warn("adjust for unknown scenario", "scenario", adjust.ScenarioName)
		return
	}

	oldActive := int32(runner.pool.ActiveVUs())
	runner.pool.SetTarget(int(adjust.TargetVUs))
	s.activeVUs.Add(adjust.TargetVUs - oldActive)
	s.promMet.ActiveVUs.WithLabelValues(adjust.ScenarioName).Set(float64(adjust.TargetVUs))
}

func (s *Server) handleStop(stop *pb.StopScenario) {
	s.logger.Info("stopping scenario", "scenario", stop.ScenarioName)

	s.mu.Lock()
	runner, ok := s.scenarios[stop.ScenarioName]
	if ok {
		delete(s.scenarios, stop.ScenarioName)
	}
	s.mu.Unlock()

	if !ok {
		return
	}

	runner.pool.StopAll()
	runner.agg.Stop()
	runner.cancel()

	s.promMet.ActiveVUs.WithLabelValues(stop.ScenarioName).Set(0)
}

func (s *Server) stopAllScenarios() {
	s.mu.Lock()
	runners := make(map[string]*scenarioRunner)
	for k, v := range s.scenarios {
		runners[k] = v
	}
	s.scenarios = make(map[string]*scenarioRunner)
	s.mu.Unlock()

	for name, runner := range runners {
		runner.pool.StopAll()
		runner.agg.Stop()
		runner.cancel()
		s.promMet.ActiveVUs.WithLabelValues(name).Set(0)
	}
	s.activeVUs.Store(0)
}

func (s *Server) flushMetrics(out chan<- *pb.MetricsBatch) {
	s.mu.Lock()
	runners := make(map[string]*scenarioRunner)
	for k, v := range s.scenarios {
		runners[k] = v
	}
	s.mu.Unlock()

	totalActive := int32(0)
	for _, runner := range runners {
		totalActive += int32(runner.pool.ActiveVUs())
	}

	// Build aggregated snapshot per scenario
	var allMetrics []*pb.RequestMetric
	for scenarioName, runner := range runners {
		snap := runner.agg.Snapshot()
		// Emit a summary metric per scenario as a single RequestMetric
		allMetrics = append(allMetrics, &pb.RequestMetric{
			Scenario:   scenarioName,
			Step:       "__aggregate__",
			StartTime:  snap.Timestamp,
			DurationNs: snap.P95Ns,
			StatusCode: int32(snap.TotalReqs),
			IsError:    snap.ErrorRatio > 0,
			Tags: map[string]string{
				"total_reqs":  fmt.Sprintf("%d", snap.TotalReqs),
				"total_errs":  fmt.Sprintf("%d", snap.TotalErrs),
				"rps":         fmt.Sprintf("%.2f", snap.RPS),
				"error_ratio": fmt.Sprintf("%.4f", snap.ErrorRatio),
				"p50_ns":      fmt.Sprintf("%d", snap.P50Ns),
				"p90_ns":      fmt.Sprintf("%d", snap.P90Ns),
				"p95_ns":      fmt.Sprintf("%d", snap.P95Ns),
				"p99_ns":      fmt.Sprintf("%d", snap.P99Ns),
			},
		})
	}

	if len(allMetrics) > 0 || totalActive > 0 {
		select {
		case out <- &pb.MetricsBatch{
			AgentID:        s.cfg.AgentID,
			Metrics:        allMetrics,
			ActiveVUs:      totalActive,
			AgentTimestamp: time.Now(),
		}:
		default:
			// Backpressure: drop batch
			s.logger.Warn("metric batch dropped (backpressure)")
		}
	}
}

// ─── Helpers ────────────────────────────────────────────────────────────────

func convertSteps(specs []*pb.StepSpec) []plan.Step {
	steps := make([]plan.Step, len(specs))
	for i, sp := range specs {
		steps[i] = plan.Step{
			Name:    sp.Name,
			Method:  sp.Method,
			URL:     sp.URL,
			Headers: sp.Headers,
			Body:    sp.Body,
			Timeout: sp.Timeout,
			Tags:    sp.Tags,
		}
	}
	return steps
}

func parseDuration(s string) time.Duration {
	d, _ := time.ParseDuration(s)
	return d
}
