package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/spf13/cobra"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	pb "github.com/indus-tester/indus-tester/internal/proto"
)

var controllerAddr string

func main() {
	rootCmd := &cobra.Command{
		Use:   "indus-tester",
		Short: "INDUS Tester — distributed load testing platform",
		Long: `INDUS Tester is a production-grade, Go-native distributed load-testing platform.
It supports time-driven load modeling, scenario-based execution, distributed runners,
real statistical aggregation, and threshold-based pass/fail logic.`,
	}

	rootCmd.PersistentFlags().StringVar(&controllerAddr, "controller", "localhost:50051", "Controller gRPC address")

	rootCmd.AddCommand(runCmd())
	rootCmd.AddCommand(statusCmd())
	rootCmd.AddCommand(agentsCmd())
	rootCmd.AddCommand(reportCmd())

	if err := rootCmd.Execute(); err != nil {
		os.Exit(1)
	}
}

func dial() (*grpc.ClientConn, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return grpc.DialContext(ctx, controllerAddr,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithDefaultCallOptions(grpc.ForceCodec(pb.JSONCodec{})),
		grpc.WithBlock(),
	)
}

// ─── run ────────────────────────────────────────────────────────────────────

func runCmd() *cobra.Command {
	var noStream bool

	cmd := &cobra.Command{
		Use:   "run <plan.yaml>",
		Short: "Execute a load test plan",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			planFile := args[0]
			data, err := os.ReadFile(planFile)
			if err != nil {
				return fmt.Errorf("reading plan file: %w", err)
			}

			conn, err := dial()
			if err != nil {
				return fmt.Errorf("connecting to controller: %w", err)
			}
			defer conn.Close()

			client := pb.NewControllerClient(conn)

			// Start the run
			resp, err := client.StartRun(context.Background(), &pb.StartRunRequest{
				PlanYAML: string(data),
			})
			if err != nil {
				return fmt.Errorf("starting run: %w", err)
			}
			if resp.Error != "" {
				fmt.Fprintf(os.Stderr, "Error: %s\n", resp.Error)
				os.Exit(1)
			}

			fmt.Printf("Run started: %s (state: %s)\n", resp.RunID, resp.State.String())

			if noStream {
				return nil
			}

			// Stream live progress
			return streamProgress(client, resp.RunID)
		},
	}

	cmd.Flags().BoolVar(&noStream, "no-stream", false, "Don't stream live progress")
	return cmd
}

func streamProgress(client *pb.ControllerClient, runID string) error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	stream, err := client.StreamProgress(ctx, &pb.StreamProgressRequest{RunID: runID})
	if err != nil {
		// Fallback to polling
		return pollProgress(client, runID)
	}

	fmt.Println()
	fmt.Printf("%-10s %-10s %8s %10s %10s %10s\n", "STATE", "ELAPSED", "VUs", "RPS", "p95(ms)", "ERRORS")
	fmt.Println("────────── ────────── ──────── ────────── ────────── ──────────")

	for {
		p, err := stream.Recv()
		if err == io.EOF {
			break
		}
		if err != nil {
			break
		}

		fmt.Printf("\r%-10s %-10s %8d %10.1f %10.2f %9.2f%%",
			p.State.String(),
			p.Elapsed,
			p.ActiveVUs,
			p.RPS,
			p.P95Ms,
			p.ErrorRatio*100,
		)

		if p.State == pb.RunState_RUN_FINISHED || p.State == pb.RunState_RUN_FAILED || p.State == pb.RunState_RUN_ABORTED {
			fmt.Println()
			fmt.Printf("\nRun %s completed: %s\n", runID, p.State.String())
			if p.State == pb.RunState_RUN_FAILED {
				os.Exit(1)
			}
			return nil
		}
	}

	// Check final status
	return checkFinalStatus(client, runID)
}

func pollProgress(client *pb.ControllerClient, runID string) error {
	fmt.Println()
	fmt.Printf("%-10s %-10s %8s %10s %10s %10s\n", "STATE", "ELAPSED", "VUs", "RPS", "p95(ms)", "ERRORS")
	fmt.Println("────────── ────────── ──────── ────────── ────────── ──────────")

	for {
		time.Sleep(time.Second)

		resp, err := client.GetRunStatus(context.Background(), &pb.RunStatusRequest{RunID: runID})
		if err != nil {
			fmt.Fprintf(os.Stderr, "\nWarning: lost connection to controller: %v\n", err)
			return fmt.Errorf("connection lost: %w", err)
		}

		fmt.Printf("\r%-10s %-10s %8d %10.1f %10.2f %9.2f%%",
			resp.State.String(),
			resp.Elapsed,
			resp.ActiveVUs,
			resp.RPS,
			resp.P95Ms,
			resp.ErrorRatio*100,
		)

		if resp.State == pb.RunState_RUN_FINISHED || resp.State == pb.RunState_RUN_FAILED || resp.State == pb.RunState_RUN_ABORTED {
			fmt.Println()
			printThresholds(resp.Thresholds)
			fmt.Printf("\nRun %s completed: %s\n", runID, resp.State.String())
			if resp.State == pb.RunState_RUN_FAILED {
				os.Exit(1)
			}
			return nil
		}
	}
}

func checkFinalStatus(client *pb.ControllerClient, runID string) error {
	resp, err := client.GetRunStatus(context.Background(), &pb.RunStatusRequest{RunID: runID})
	if err != nil {
		return fmt.Errorf("getting final status: %w", err)
	}

	fmt.Printf("\nRun %s: %s\n", runID, resp.State.String())
	printThresholds(resp.Thresholds)

	if resp.State == pb.RunState_RUN_FAILED {
		os.Exit(1)
	}
	return nil
}

func printThresholds(thresholds []*pb.ThresholdResult) {
	if len(thresholds) == 0 {
		return
	}
	fmt.Println("\nThresholds:")
	for _, t := range thresholds {
		status := "✓ PASS"
		if !t.Passed {
			status = "✗ FAIL"
		}
		fmt.Printf("  %s  %s %s  (actual: %.2f)\n", status, t.Metric, t.Condition, t.Value)
	}
}

// ─── status ─────────────────────────────────────────────────────────────────

func statusCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "status <run-id>",
		Short: "Get the status of a run",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			conn, err := dial()
			if err != nil {
				return fmt.Errorf("connecting to controller: %w", err)
			}
			defer conn.Close()

			client := pb.NewControllerClient(conn)
			resp, err := client.GetRunStatus(context.Background(), &pb.RunStatusRequest{RunID: args[0]})
			if err != nil {
				return err
			}

			fmt.Printf("Run:     %s\n", resp.RunID)
			fmt.Printf("State:   %s\n", resp.State.String())
			fmt.Printf("Elapsed: %s\n", resp.Elapsed)
			fmt.Printf("VUs:     %d\n", resp.ActiveVUs)
			fmt.Printf("RPS:     %.1f\n", resp.RPS)
			fmt.Printf("p95:     %.2f ms\n", resp.P95Ms)
			fmt.Printf("Errors:  %.2f%%\n", resp.ErrorRatio*100)

			printThresholds(resp.Thresholds)
			return nil
		},
	}
}

// ─── agents ─────────────────────────────────────────────────────────────────

func agentsCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "agents",
		Short: "List connected agents",
		RunE: func(cmd *cobra.Command, args []string) error {
			conn, err := dial()
			if err != nil {
				return fmt.Errorf("connecting to controller: %w", err)
			}
			defer conn.Close()

			client := pb.NewControllerClient(conn)
			resp, err := client.ListAgents(context.Background(), &pb.ListAgentsRequest{})
			if err != nil {
				return err
			}

			if len(resp.Agents) == 0 {
				fmt.Println("No agents connected.")
				return nil
			}

			fmt.Printf("%-12s %-25s %-15s %8s\n", "ID", "ADDRESS", "STATE", "VUs")
			fmt.Println("──────────── ───────────────────────── ─────────────── ────────")
			for _, a := range resp.Agents {
				state := "idle"
				switch a.State {
				case pb.AgentState_AGENT_RUNNING:
					state = "running"
				case pb.AgentState_AGENT_DISCONNECTED:
					state = "disconnected"
				}
				fmt.Printf("%-12s %-25s %-15s %8d\n", a.AgentID, a.Address, state, a.ActiveVUs)
			}
			return nil
		},
	}
}

// ─── report ─────────────────────────────────────────────────────────────────

func reportCmd() *cobra.Command {
	var format string
	var output string

	cmd := &cobra.Command{
		Use:   "report <run-id>",
		Short: "Get the report for a completed run",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			conn, err := dial()
			if err != nil {
				return fmt.Errorf("connecting to controller: %w", err)
			}
			defer conn.Close()

			client := pb.NewControllerClient(conn)
			resp, err := client.GetReport(context.Background(), &pb.ReportRequest{
				RunID:  args[0],
				Format: format,
			})
			if err != nil {
				return err
			}

			if output != "" {
				if err := os.WriteFile(output, resp.Content, 0644); err != nil {
					return fmt.Errorf("writing report: %w", err)
				}
				fmt.Printf("Report written to %s\n", output)
			} else {
				_, _ = os.Stdout.Write(resp.Content)
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&format, "format", "json", "Report format: json or html")
	cmd.Flags().StringVarP(&output, "output", "o", "", "Output file path (default: stdout)")
	return cmd
}
