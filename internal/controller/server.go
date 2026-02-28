// Package controller implements the INDUS Tester controller service.
// It coordinates distributed test runs across agents, aggregates metrics,
// evaluates thresholds, and serves the CLI API.
package controller

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/prometheus/client_golang/prometheus"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/keepalive"

	pb "github.com/indus-tester/indus-tester/internal/proto"
	"github.com/indus-tester/indus-tester/pkg/metrics"
	"github.com/indus-tester/indus-tester/pkg/observability"
	"github.com/indus-tester/indus-tester/pkg/plan"
	"github.com/indus-tester/indus-tester/pkg/report"
	"github.com/indus-tester/indus-tester/pkg/scheduler"
	"github.com/indus-tester/indus-tester/pkg/threshold"
)

// Config configures the controller.
type Config struct {
	GRPCAddr    string   // e.g. ":50051"
	MetricsAddr string   // e.g. ":9090"
	AgentAddrs  []string // e.g. ["agent1:50052", "agent2:50052"]
}

// Server is the controller gRPC server.
type Server struct {
	cfg     Config
	logger  *slog.Logger
	promMet *observability.Metrics
	grpcSrv *grpc.Server
	httpSrv *http.Server

	// Agent connections
	agentMu    sync.RWMutex
	agents     map[string]*agentConn
	agentOrder []string

	// Runs
	runMu sync.RWMutex
	runs  map[string]*runState

	// Progress subscribers
	progressMu   sync.Mutex
	progressSubs map[string][]chan *pb.RunProgress
}

type agentConn struct {
	id       string
	addr     string
	conn     *grpc.ClientConn
	client   *pb.AgentClient
	state    pb.AgentState
	vus      atomic.Int32
	lastSeen time.Time
}

type runState struct {
	mu         sync.RWMutex
	runID      string
	plan       *plan.Plan
	state      pb.RunState
	startTime  time.Time
	endTime    time.Time
	aggregator *metrics.Aggregator
	threshEng  *threshold.Engine
	threshRes  []threshold.Result
	allPassed  bool
	agentStats map[string]*agentRunStats
	timeSeries []report.TimeSeriesPoint
	cancel     context.CancelFunc
}

type agentRunStats struct {
	agentID   string
	totalReqs atomic.Int64
	totalErrs atomic.Int64
	activeVUs atomic.Int32
}

// NewServer creates a new controller server.
func NewServer(cfg Config) *Server {
	logger := observability.NewLogger("controller", "")
	reg := prometheus.DefaultRegisterer
	promMet := observability.NewMetrics(reg, "controller")

	return &Server{
		cfg:          cfg,
		logger:       logger,
		promMet:      promMet,
		agents:       make(map[string]*agentConn),
		runs:         make(map[string]*runState),
		progressSubs: make(map[string][]chan *pb.RunProgress),
	}
}

// Run starts the controller. Blocks until ctx is cancelled.
func (s *Server) Run(ctx context.Context) error {
	// Connect to agents
	if err := s.connectAgents(ctx); err != nil {
		return fmt.Errorf("connecting to agents: %w", err)
	}

	s.grpcSrv = grpc.NewServer(
		grpc.KeepaliveParams(keepalive.ServerParameters{
			Time:    10 * time.Second,
			Timeout: 5 * time.Second,
		}),
		grpc.MaxRecvMsgSize(16<<20),
	)
	pb.RegisterControllerServer(s.grpcSrv, s)

	lis, err := net.Listen("tcp", s.cfg.GRPCAddr)
	if err != nil {
		return fmt.Errorf("controller listen %s: %w", s.cfg.GRPCAddr, err)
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
		s.logger.Info("controller gRPC server starting", "addr", s.cfg.GRPCAddr)
		if err := s.grpcSrv.Serve(lis); err != nil {
			errCh <- fmt.Errorf("gRPC serve: %w", err)
		}
	}()
	go func() {
		s.logger.Info("controller metrics server starting", "addr", s.cfg.MetricsAddr)
		if err := s.httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			errCh <- fmt.Errorf("metrics serve: %w", err)
		}
	}()

	// Heartbeat loop
	go s.heartbeatLoop(ctx)

	select {
	case <-ctx.Done():
		s.logger.Info("controller shutting down")
		s.grpcSrv.GracefulStop()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = s.httpSrv.Shutdown(shutdownCtx)
		s.closeAgents()
		return nil
	case err := <-errCh:
		return err
	}
}

// ─── Agent management ───────────────────────────────────────────────────────

func (s *Server) connectAgents(ctx context.Context) error {
	for i, addr := range s.cfg.AgentAddrs {
		agentID := fmt.Sprintf("agent-%d", i)
		conn, err := grpc.DialContext(ctx, addr,
			grpc.WithTransportCredentials(insecure.NewCredentials()),
			grpc.WithDefaultCallOptions(grpc.ForceCodec(pb.JSONCodec{})),
			grpc.WithKeepaliveParams(keepalive.ClientParameters{
				Time:    10 * time.Second,
				Timeout: 5 * time.Second,
			}),
		)
		if err != nil {
			s.logger.Warn("failed to connect to agent", "addr", addr, "error", err)
			continue
		}

		ac := &agentConn{
			id:       agentID,
			addr:     addr,
			conn:     conn,
			client:   pb.NewAgentClient(conn),
			state:    pb.AgentState_AGENT_IDLE,
			lastSeen: time.Now(),
		}

		s.agentMu.Lock()
		s.agents[agentID] = ac
		s.agentOrder = append(s.agentOrder, agentID)
		s.agentMu.Unlock()

		s.promMet.AgentsConnected.Inc()
		s.logger.Info("connected to agent", "agent_id", agentID, "addr", addr)
	}
	return nil
}

func (s *Server) closeAgents() {
	s.agentMu.Lock()
	defer s.agentMu.Unlock()
	for _, ac := range s.agents {
		_ = ac.conn.Close()
	}
}

func (s *Server) heartbeatLoop(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.agentMu.RLock()
			agents := make([]*agentConn, 0, len(s.agents))
			for _, ac := range s.agents {
				agents = append(agents, ac)
			}
			s.agentMu.RUnlock()

			for _, ac := range agents {
				hbCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
				_, err := ac.client.Heartbeat(hbCtx, &pb.HeartbeatRequest{
					AgentID:   ac.id,
					State:     ac.state,
					ActiveVUs: ac.vus.Load(),
				})
				cancel()

				if err != nil {
					s.logger.Warn("agent heartbeat failed", "agent_id", ac.id, "error", err)
					ac.state = pb.AgentState_AGENT_DISCONNECTED
					s.promMet.AgentsConnected.Dec()
				} else {
					if ac.state == pb.AgentState_AGENT_DISCONNECTED {
						s.promMet.AgentsConnected.Inc()
					}
					ac.lastSeen = time.Now()
					if ac.vus.Load() > 0 {
						ac.state = pb.AgentState_AGENT_RUNNING
					} else {
						ac.state = pb.AgentState_AGENT_IDLE
					}
				}
			}
		}
	}
}

// ─── gRPC: CLI API ─────────────────────────────────────────────────────────

func (s *Server) StartRun(ctx context.Context, req *pb.StartRunRequest) (*pb.StartRunResponse, error) {
	// Parse and validate the plan
	p, err := plan.Parse([]byte(req.PlanYAML))
	if err != nil {
		return &pb.StartRunResponse{
			State: pb.RunState_RUN_FAILED,
			Error: err.Error(),
		}, nil
	}

	runID := uuid.New().String()[:8]
	s.logger.Info("starting run", "run_id", runID, "plan", p.Name)

	agg := metrics.NewAggregator()
	threshEng := threshold.NewEngine(p.Thresholds)

	runCtx, runCancel := context.WithCancel(context.Background())

	rs := &runState{
		runID:      runID,
		plan:       p,
		state:      pb.RunState_RUN_RUNNING,
		startTime:  time.Now(),
		aggregator: agg,
		threshEng:  threshEng,
		agentStats: make(map[string]*agentRunStats),
		cancel:     runCancel,
	}

	s.runMu.Lock()
	s.runs[runID] = rs
	s.runMu.Unlock()

	s.promMet.RunState.WithLabelValues(runID).Set(float64(pb.RunState_RUN_RUNNING))

	// Launch distributed execution
	go s.executeRun(runCtx, rs)

	return &pb.StartRunResponse{
		RunID: runID,
		State: pb.RunState_RUN_RUNNING,
	}, nil
}

func (s *Server) GetRunStatus(ctx context.Context, req *pb.RunStatusRequest) (*pb.RunStatusResponse, error) {
	s.runMu.RLock()
	rs, ok := s.runs[req.RunID]
	s.runMu.RUnlock()

	if !ok {
		return nil, fmt.Errorf("run %s not found", req.RunID)
	}

	snap := rs.aggregator.Snapshot()
	rs.mu.RLock()
	defer rs.mu.RUnlock()

	resp := &pb.RunStatusResponse{
		RunID:      rs.runID,
		State:      rs.state,
		ActiveVUs:  snap.ActiveVUs,
		RPS:        snap.RPS,
		P95Ms:      float64(snap.P95Ns) / 1e6,
		ErrorRatio: snap.ErrorRatio,
		Elapsed:    time.Since(rs.startTime).Round(time.Second).String(),
	}

	for _, tr := range rs.threshRes {
		resp.Thresholds = append(resp.Thresholds, &pb.ThresholdResult{
			Metric:    tr.Metric,
			Condition: tr.Condition,
			Value:     tr.Actual,
			Passed:    tr.Passed,
		})
	}

	return resp, nil
}

func (s *Server) ListAgents(ctx context.Context, req *pb.ListAgentsRequest) (*pb.ListAgentsResponse, error) {
	s.agentMu.RLock()
	defer s.agentMu.RUnlock()

	resp := &pb.ListAgentsResponse{}
	for _, id := range s.agentOrder {
		ac := s.agents[id]
		resp.Agents = append(resp.Agents, &pb.AgentInfo{
			AgentID:   ac.id,
			Address:   ac.addr,
			State:     ac.state,
			ActiveVUs: ac.vus.Load(),
		})
	}
	return resp, nil
}

func (s *Server) GetReport(ctx context.Context, req *pb.ReportRequest) (*pb.ReportResponse, error) {
	s.runMu.RLock()
	rs, ok := s.runs[req.RunID]
	s.runMu.RUnlock()

	if !ok {
		return nil, fmt.Errorf("run %s not found", req.RunID)
	}

	rs.mu.RLock()
	defer rs.mu.RUnlock()

	snap := rs.aggregator.Snapshot()

	r := &report.Report{
		RunID:      rs.runID,
		PlanName:   rs.plan.Name,
		State:      rs.state.String(),
		StartTime:  rs.startTime,
		EndTime:    rs.endTime,
		Duration:   time.Since(rs.startTime).Round(time.Second).String(),
		Summary:    snap,
		Thresholds: rs.threshRes,
		TimeSeries: rs.timeSeries,
	}

	for _, as := range rs.agentStats {
		r.Agents = append(r.Agents, report.AgentContribution{
			AgentID:   as.agentID,
			TotalReqs: as.totalReqs.Load(),
			TotalErrs: as.totalErrs.Load(),
			ActiveVUs: as.activeVUs.Load(),
		})
	}

	var buf bytes.Buffer
	format := req.Format
	if format == "" {
		format = "json"
	}

	switch format {
	case "html":
		if err := report.WriteHTML(&buf, r); err != nil {
			return nil, fmt.Errorf("generating HTML report: %w", err)
		}
	default:
		if err := report.WriteJSON(&buf, r); err != nil {
			return nil, fmt.Errorf("generating JSON report: %w", err)
		}
	}

	return &pb.ReportResponse{
		RunID:   rs.runID,
		Content: buf.Bytes(),
		Format:  format,
	}, nil
}

func (s *Server) StreamProgress(req *pb.StreamProgressRequest, stream pb.IndusController_StreamProgressServer) error {
	ch := make(chan *pb.RunProgress, 64)

	s.progressMu.Lock()
	s.progressSubs[req.RunID] = append(s.progressSubs[req.RunID], ch)
	s.progressMu.Unlock()

	defer func() {
		s.progressMu.Lock()
		subs := s.progressSubs[req.RunID]
		for i, sub := range subs {
			if sub == ch {
				s.progressSubs[req.RunID] = append(subs[:i], subs[i+1:]...)
				break
			}
		}
		s.progressMu.Unlock()
	}()

	for {
		select {
		case <-stream.Context().Done():
			return nil
		case p, ok := <-ch:
			if !ok {
				return nil
			}
			if err := stream.Send(p); err != nil {
				return err
			}
		}
	}
}

// ─── Distributed execution ─────────────────────────────────────────────────

func (s *Server) executeRun(ctx context.Context, rs *runState) {
	defer func() {
		rs.mu.Lock()
		rs.endTime = time.Now()
		rs.mu.Unlock()
		rs.aggregator.Stop()
	}()

	s.agentMu.RLock()
	activeAgents := make([]*agentConn, 0)
	for _, id := range s.agentOrder {
		ac := s.agents[id]
		if ac.state != pb.AgentState_AGENT_DISCONNECTED {
			activeAgents = append(activeAgents, ac)
		}
	}
	s.agentMu.RUnlock()

	if len(activeAgents) == 0 {
		s.logger.Error("no agents available", "run_id", rs.runID)
		rs.mu.Lock()
		rs.state = pb.RunState_RUN_FAILED
		rs.mu.Unlock()
		s.promMet.RunState.WithLabelValues(rs.runID).Set(float64(pb.RunState_RUN_FAILED))
		return
	}

	// Open streams to all agents
	var streams []agentStream
	for _, ac := range activeAgents {
		stream, err := ac.client.RunScenario(ctx)
		if err != nil {
			s.logger.Error("failed to open stream to agent", "agent_id", ac.id, "error", err)
			continue
		}
		streams = append(streams, agentStream{ac: ac, stream: stream})
		rs.agentStats[ac.id] = &agentRunStats{agentID: ac.id}
	}

	if len(streams) == 0 {
		rs.mu.Lock()
		rs.state = pb.RunState_RUN_FAILED
		rs.mu.Unlock()
		s.promMet.RunState.WithLabelValues(rs.runID).Set(float64(pb.RunState_RUN_FAILED))
		return
	}

	// Start metric receivers from all agents
	var recvWg sync.WaitGroup
	for _, as := range streams {
		recvWg.Add(1)
		go func(as agentStream) {
			defer recvWg.Done()
			s.receiveMetrics(ctx, rs, as.ac, as.stream)
		}(as)
	}

	// For each scenario, compute schedule and send commands
	var scenarioWg sync.WaitGroup
	for scenarioName, sc := range rs.plan.Scenarios {
		scenarioWg.Add(1)
		go func(name string, sc *plan.Scenario) {
			defer scenarioWg.Done()
			s.runScenario(ctx, rs, name, sc, streams)
		}(scenarioName, sc)
	}

	// Progress reporting
	progressDone := make(chan struct{})
	go func() {
		defer close(progressDone)
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				snap := rs.aggregator.Snapshot()
				rs.mu.Lock()
				rs.timeSeries = append(rs.timeSeries, report.TimeSeriesPoint{
					Timestamp:  time.Now(),
					RPS:        snap.RPS,
					P95Ms:      float64(snap.P95Ns) / 1e6,
					ErrorRatio: snap.ErrorRatio,
					ActiveVUs:  snap.ActiveVUs,
				})

				// Evaluate thresholds continuously
				results, allPassed := rs.threshEng.Evaluate(snap)
				rs.threshRes = results
				rs.allPassed = allPassed
				rs.mu.Unlock()

				// Publish progress
				s.publishProgress(rs, snap)

				// Update Prometheus
				passed := 0
				failed := 0
				for _, r := range results {
					if r.Passed {
						passed++
					} else {
						failed++
					}
				}
				s.promMet.ThresholdsPassed.Set(float64(passed))
				s.promMet.ThresholdsFailed.Set(float64(failed))
			}
		}
	}()

	// Wait for all scenarios to complete
	scenarioWg.Wait()

	// Send stop to all agents
	for _, as := range streams {
		for scenarioName := range rs.plan.Scenarios {
			_ = as.stream.Send(&pb.AgentCommand{
				Stop: &pb.StopScenario{
					RunID:        rs.runID,
					ScenarioName: scenarioName,
				},
			})
		}
		_ = as.stream.CloseSend()
	}

	// Wait for metric receivers to finish
	recvWg.Wait()
	rs.cancel()
	<-progressDone

	// Final threshold evaluation
	snap := rs.aggregator.Snapshot()
	results, allPassed := rs.threshEng.Evaluate(snap)
	rs.mu.Lock()
	rs.threshRes = results
	rs.allPassed = allPassed
	if allPassed {
		rs.state = pb.RunState_RUN_FINISHED
	} else {
		rs.state = pb.RunState_RUN_FAILED
	}
	rs.mu.Unlock()

	s.promMet.RunState.WithLabelValues(rs.runID).Set(float64(rs.state))
	s.logger.Info("run completed",
		"run_id", rs.runID,
		"state", rs.state.String(),
		"thresholds_passed", allPassed,
	)

	// Close progress subscribers
	s.progressMu.Lock()
	for _, ch := range s.progressSubs[rs.runID] {
		close(ch)
	}
	delete(s.progressSubs, rs.runID)
	s.progressMu.Unlock()
}

func (s *Server) runScenario(ctx context.Context, rs *runState, name string, sc *plan.Scenario, streams []agentStream) {
	s.logger.Info("running scenario", "run_id", rs.runID, "scenario", name, "duration", sc.Duration)

	numAgents := len(streams)
	schedule := scheduler.ComputeSchedule(sc.Profile, sc.Parsed.Duration)

	// Convert steps to proto format
	protoSteps := make([]*pb.StepSpec, len(sc.Steps))
	for i, step := range sc.Steps {
		protoSteps[i] = &pb.StepSpec{
			Name:    step.Name,
			Method:  step.Method,
			URL:     step.URL,
			Headers: step.Headers,
			Body:    step.Body,
			Timeout: step.Timeout,
			Tags:    step.Tags,
		}
	}

	spec := &pb.ScenarioSpec{
		Duration:  sc.Duration,
		ThinkTime: sc.ThinkTime,
		Steps:     protoSteps,
	}

	// Assign scenario to all agents with initial VU split
	initialSplit := scheduler.SplitVUs(schedule.Entries[0].TargetVU, numAgents)
	for i, as := range streams {
		targetVUs := int32(0)
		if i < len(initialSplit) {
			targetVUs = int32(initialSplit[i])
		}
		_ = as.stream.Send(&pb.AgentCommand{
			Assign: &pb.AssignScenario{
				RunID:        rs.runID,
				ScenarioName: name,
				Spec:         spec,
				TargetVUs:    targetVUs,
			},
		})
	}

	// Follow the schedule, adjusting VUs every second
	startTime := time.Now()
	prevTarget := schedule.Entries[0].TargetVU

	for _, entry := range schedule.Entries[1:] {
		// Wait until we reach this schedule point
		waitUntil := startTime.Add(entry.At)
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Until(waitUntil)):
		}

		// Only send adjust if target changed
		if entry.TargetVU != prevTarget {
			split := scheduler.SplitVUs(entry.TargetVU, numAgents)
			for i, as := range streams {
				targetVUs := int32(0)
				if i < len(split) {
					targetVUs = int32(split[i])
				}
				_ = as.stream.Send(&pb.AgentCommand{
					Adjust: &pb.AdjustVUs{
						RunID:        rs.runID,
						ScenarioName: name,
						TargetVUs:    targetVUs,
					},
				})
			}
			prevTarget = entry.TargetVU
		}

		// Update aggregator VU count
		rs.aggregator.SetActiveVUs(int32(entry.TargetVU))
	}

	s.logger.Info("scenario complete", "run_id", rs.runID, "scenario", name)
}

func (s *Server) receiveMetrics(ctx context.Context, rs *runState, ac *agentConn, stream pb.IndusAgent_RunScenarioClient) {
	for {
		batch, err := stream.Recv()
		if err == io.EOF {
			return
		}
		if err != nil {
			if ctx.Err() != nil {
				return // context cancelled, normal shutdown
			}
			s.logger.Error("error receiving metrics",
				"agent_id", ac.id,
				"error", err,
			)
			ac.state = pb.AgentState_AGENT_DISCONNECTED
			return
		}

		// Timestamp on arrival to avoid clock skew
		arrivalTime := time.Now()
		_ = arrivalTime

		ac.vus.Store(batch.ActiveVUs)
		ac.state = pb.AgentState_AGENT_RUNNING

		// Update agent stats
		stats := rs.agentStats[ac.id]
		if stats != nil {
			stats.activeVUs.Store(batch.ActiveVUs)
		}

		// Ingest metrics into aggregator
		for _, m := range batch.Metrics {
			totalReqs, _ := strconv.ParseInt(m.Tags["total_reqs"], 10, 64)
			totalErrs, _ := strconv.ParseInt(m.Tags["total_errs"], 10, 64)
			if stats != nil {
				stats.totalReqs.Store(totalReqs)
				stats.totalErrs.Store(totalErrs)
			}

			// Record individual metrics
			rs.aggregator.Record(metrics.Sample{
				Scenario:   m.Scenario,
				Step:       m.Step,
				StartTime:  m.StartTime,
				DurationNs: m.DurationNs,
				StatusCode: int(m.StatusCode),
				IsError:    m.IsError,
				Tags:       m.Tags,
			})
		}

		s.promMet.ActiveVUs.WithLabelValues("total").Set(float64(batch.ActiveVUs))
	}
}

func (s *Server) publishProgress(rs *runState, snap metrics.Snapshot) {
	progress := &pb.RunProgress{
		RunID:      rs.runID,
		State:      rs.state,
		ActiveVUs:  snap.ActiveVUs,
		RPS:        snap.RPS,
		P95Ms:      float64(snap.P95Ns) / 1e6,
		ErrorRatio: snap.ErrorRatio,
		Elapsed:    time.Since(rs.startTime).Round(time.Second).String(),
		Timestamp:  time.Now(),
	}

	s.progressMu.Lock()
	subs := s.progressSubs[rs.runID]
	s.progressMu.Unlock()

	for _, ch := range subs {
		select {
		case ch <- progress:
		default:
			// Drop if subscriber is slow
		}
	}
}

// agentStream type for runScenario
type agentStream struct {
	ac     *agentConn
	stream pb.IndusAgent_RunScenarioClient
}
