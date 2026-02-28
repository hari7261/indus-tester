package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/indus-tester/indus-tester/internal/controller"
)

func main() {
	grpcAddr := flag.String("grpc-addr", ":50051", "gRPC listen address")
	metricsAddr := flag.String("metrics-addr", ":9090", "Prometheus metrics listen address")
	agentAddrs := flag.String("agents", "", "Comma-separated agent gRPC addresses (e.g. localhost:50052,localhost:50053)")
	flag.Parse()

	if *agentAddrs == "" {
		fmt.Fprintln(os.Stderr, "error: --agents flag is required")
		os.Exit(1)
	}

	agents := strings.Split(*agentAddrs, ",")
	for i := range agents {
		agents[i] = strings.TrimSpace(agents[i])
	}

	cfg := controller.Config{
		GRPCAddr:    *grpcAddr,
		MetricsAddr: *metricsAddr,
		AgentAddrs:  agents,
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	srv := controller.NewServer(cfg)
	if err := srv.Run(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "controller error: %v\n", err)
		os.Exit(1)
	}
}
