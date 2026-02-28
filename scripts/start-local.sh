#!/bin/bash
# Start INDUS Tester locally for development/testing

set -e

echo "🚀 Starting INDUS Tester local environment..."

# Build binaries
echo "📦 Building binaries..."
make build

# Kill any existing processes
echo "🧹 Cleaning up existing processes..."
pkill -f "bin/controller" || true
pkill -f "bin/agent" || true
sleep 1

# Start agents
echo "🤖 Starting agents..."
./bin/agent --id=agent-1 --grpc-addr=:50052 --metrics-addr=:9091 > logs/agent-1.log 2>&1 &
AGENT1_PID=$!
echo "  Agent 1 started (PID: $AGENT1_PID)"

./bin/agent --id=agent-2 --grpc-addr=:50053 --metrics-addr=:9092 > logs/agent-2.log 2>&1 &
AGENT2_PID=$!
echo "  Agent 2 started (PID: $AGENT2_PID)"

# Wait for agents to be ready
sleep 2

# Start controller
echo "🎮 Starting controller..."
./bin/controller --grpc-addr=:50051 --metrics-addr=:9090 --agents=localhost:50052,localhost:50053 > logs/controller.log 2>&1 &
CONTROLLER_PID=$!
echo "  Controller started (PID: $CONTROLLER_PID)"

# Wait for controller to be ready
sleep 2

echo ""
echo "✅ INDUS Tester is running!"
echo ""
echo "📊 Metrics endpoints:"
echo "  Controller: http://localhost:9090/metrics"
echo "  Agent 1:    http://localhost:9091/metrics"
echo "  Agent 2:    http://localhost:9092/metrics"
echo ""
echo "🧪 Run a test:"
echo "  ./bin/indus-tester --controller=localhost:50051 run examples/basic.yaml"
echo ""
echo "📝 Logs:"
echo "  Controller: tail -f logs/controller.log"
echo "  Agent 1:    tail -f logs/agent-1.log"
echo "  Agent 2:    tail -f logs/agent-2.log"
echo ""
echo "🛑 Stop all:"
echo "  ./scripts/stop-local.sh"
echo ""

# Save PIDs for cleanup
mkdir -p .pids
echo $CONTROLLER_PID > .pids/controller.pid
echo $AGENT1_PID > .pids/agent-1.pid
echo $AGENT2_PID > .pids/agent-2.pid
