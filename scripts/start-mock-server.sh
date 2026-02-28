#!/bin/bash
# Start the mock HTTP server for testing

set -e

echo "🎭 Starting mock HTTP server..."

go run scripts/mock-server.go
