# Getting Started with INDUS Tester

This guide will walk you through running your first load test with INDUS Tester.

## Prerequisites

- Go 1.21 or later
- Make (optional, but recommended)

## Step 1: Build

```bash
# Clone the repository (if not already done)
git clone <repo-url>
cd indus-tester

# Install dependencies and build
make deps
make build
```

This creates three binaries in `bin/`:
- `controller` - Coordinates test execution
- `agent` - Executes virtual users
- `indus-tester` - CLI for running tests

## Step 2: Start the System

### Option A: Using the helper script (recommended)

```bash
# Create logs directory
mkdir -p logs

# Make scripts executable
chmod +x scripts/*.sh

# Start everything
./scripts/start-local.sh
```

This starts:
- Controller on `:50051` (gRPC) and `:9090` (metrics)
- Agent 1 on `:50052` (gRPC) and `:9091` (metrics)
- Agent 2 on `:50053` (gRPC) and `:9092` (metrics)

### Option B: Manual start

```bash
# Terminal 1: Start agent 1
./bin/agent --id=agent-1 --grpc-addr=:50052 --metrics-addr=:9091

# Terminal 2: Start agent 2
./bin/agent --id=agent-2 --grpc-addr=:50053 --metrics-addr=:9092

# Terminal 3: Start controller
./bin/controller --grpc-addr=:50051 --metrics-addr=:9090 \
  --agents=localhost:50052,localhost:50053
```

## Step 3: Start a Mock Target Server

In a new terminal:

```bash
chmod +x scripts/start-mock-server.sh
./scripts/start-mock-server.sh
```

This starts a mock HTTP API on `http://localhost:8080` with various endpoints.

## Step 4: Run Your First Test

```bash
./bin/indus-tester --controller=localhost:50051 run examples/basic.yaml
```

You should see live progress:

```
Run started: abc123 (state: running)

STATE      ELAPSED    VUs        RPS    p95(ms)    ERRORS
────────── ────────── ──────── ────────── ────────── ──────────
running    5s              10       45.2      125.3      0.50%
running    10s             10       48.1      118.7      0.45%
...
```

## Step 5: View Results

### Check final status
```bash
./bin/indus-tester --controller=localhost:50051 status <run-id>
```

### Generate HTML report
```bash
./bin/indus-tester --controller=localhost:50051 report <run-id> \
  --format=html -o report.html

# Open in browser
open report.html  # macOS
xdg-open report.html  # Linux
```

### Generate JSON report
```bash
./bin/indus-tester --controller=localhost:50051 report <run-id> \
  --format=json -o report.json
```

## Step 6: View Metrics

### Prometheus metrics
- Controller: http://localhost:9090/metrics
- Agent 1: http://localhost:9091/metrics
- Agent 2: http://localhost:9092/metrics

### Health checks
- Controller: http://localhost:9090/healthz
- Agent 1: http://localhost:9091/healthz
- Agent 2: http://localhost:9092/healthz

## Step 7: Try Different Load Profiles

### Constant load
```bash
./bin/indus-tester run examples/basic.yaml
```

### Ramp-up stress test
```bash
./bin/indus-tester run examples/ramp-stress.yaml
```

### Step load
```bash
./bin/indus-tester run examples/step-load.yaml
```

### Multi-scenario with spike
```bash
./bin/indus-tester run examples/multi-scenario-spike.yaml
```

## Step 8: Create Your Own Test Plan

Create `my-test.yaml`:

```yaml
name: "my-first-test"

scenarios:
  api-load:
    duration: "30s"
    think_time: "500ms"
    profile:
      type: constant
      vus: 20
    steps:
      - name: "health-check"
        method: GET
        url: "http://localhost:8080/healthz"
        timeout: "5s"

thresholds:
  - metric: p95
    condition: "<"
    value: 200  # 200ms
  - metric: error_ratio
    condition: "<"
    value: 0.01  # 1%
```

Run it:
```bash
./bin/indus-tester run my-test.yaml
```

## Understanding Results

### Metrics Explained

- **RPS**: Requests per second (throughput)
- **p50/p90/p95/p99**: Latency percentiles in milliseconds
- **Error Ratio**: Percentage of failed requests (0.01 = 1%)
- **Active VUs**: Current number of virtual users

### Threshold Results

- ✓ PASS: Threshold condition met
- ✗ FAIL: Threshold violated (test exits with code 1)

### Exit Codes

- `0`: All thresholds passed
- `1`: One or more thresholds failed or error occurred

## Cleanup

```bash
# Stop all services
./scripts/stop-local.sh

# Or manually
pkill -f "bin/controller"
pkill -f "bin/agent"
```

## Next Steps

1. **Integrate with CI/CD**: Add load tests to your pipeline
2. **Monitor with Prometheus**: Set up Prometheus + Grafana
3. **Scale agents**: Add more agents for higher load
4. **Custom scenarios**: Create realistic user journeys
5. **Tune thresholds**: Set SLOs based on your requirements

## Troubleshooting

### Controller can't connect to agents
- Check agents are running: `ps aux | grep agent`
- Verify addresses: `--agents=localhost:50052,localhost:50053`
- Check logs: `tail -f logs/controller.log`

### High error rates
- Check target server is running
- Verify URLs in test plan
- Check target server logs
- Reduce VU count or increase timeouts

### CLI can't connect to controller
- Verify controller is running: `curl http://localhost:9090/healthz`
- Check controller address: `--controller=localhost:50051`
- Check firewall rules

### Metrics not updating
- Check Prometheus endpoints are accessible
- Verify no port conflicts
- Check logs for errors

## Advanced Usage

### Custom HTTP headers
```yaml
steps:
  - name: "authenticated-request"
    method: GET
    url: "http://api.example.com/private"
    headers:
      Authorization: "Bearer token123"
      X-Custom-Header: "value"
```

### POST requests with body
```yaml
steps:
  - name: "create-user"
    method: POST
    url: "http://api.example.com/users"
    headers:
      Content-Type: "application/json"
    body: '{"name": "Alice", "email": "alice@example.com"}'
```

### Scenario-specific thresholds
```yaml
thresholds:
  - metric: p95
    scenario: "checkout"
    condition: "<"
    value: 1000
```

### Tags for filtering
```yaml
steps:
  - name: "critical-endpoint"
    method: GET
    url: "http://api.example.com/critical"
    tags:
      priority: "high"
      team: "platform"
```

## Resources

- [README.md](README.md) - Full documentation
- [examples/](examples/) - Example test plans
- [Architecture](#) - System design details
- [API Reference](#) - gRPC API documentation

## Support

For issues, questions, or contributions, please open an issue on GitHub.
