#!/bin/bash
# Run an example test against a mock HTTP server

set -e

EXAMPLE=${1:-basic}

echo "🧪 Running example: $EXAMPLE"
echo ""

# Check if example exists
if [ ! -f "examples/${EXAMPLE}.yaml" ]; then
    echo "❌ Example not found: examples/${EXAMPLE}.yaml"
    echo ""
    echo "Available examples:"
    ls -1 examples/*.yaml | xargs -n1 basename | sed 's/.yaml//'
    exit 1
fi

# Check if INDUS is running
if ! curl -s http://localhost:9090/healthz > /dev/null 2>&1; then
    echo "❌ Controller not running. Start it with:"
    echo "   ./scripts/start-local.sh"
    exit 1
fi

# Run the test
./bin/indus-tester --controller=localhost:50051 run "examples/${EXAMPLE}.yaml"
