package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/indus-tester/indus-tester/internal/agent"
)

func main() {
	agentID := flag.String("id", "agent-0", "Unique agent identifier")
	grpcAddr := flag.String("grpc-addr", ":50052", "gRPC listen address")
	metricsAddr := flag.String("metrics-addr", ":9091", "Prometheus metrics listen address")
	flag.Parse()

	cfg := agent.Config{
		AgentID:     *agentID,
		GRPCAddr:    *grpcAddr,
		MetricsAddr: *metricsAddr,
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	srv := agent.NewServer(cfg)
	if err := srv.Run(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "agent error: %v\n", err)
		os.Exit(1)
	}
}
