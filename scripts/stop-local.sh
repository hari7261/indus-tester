#!/bin/bash
# Stop INDUS Tester local environment

set -e

echo "🛑 Stopping INDUS Tester..."

if [ -d ".pids" ]; then
    if [ -f ".pids/controller.pid" ]; then
        PID=$(cat .pids/controller.pid)
        kill $PID 2>/dev/null || true
        echo "  Stopped controller (PID: $PID)"
    fi
    
    if [ -f ".pids/agent-1.pid" ]; then
        PID=$(cat .pids/agent-1.pid)
        kill $PID 2>/dev/null || true
        echo "  Stopped agent-1 (PID: $PID)"
    fi
    
    if [ -f ".pids/agent-2.pid" ]; then
        PID=$(cat .pids/agent-2.pid)
        kill $PID 2>/dev/null || true
        echo "  Stopped agent-2 (PID: $PID)"
    fi
    
    rm -rf .pids
fi

# Fallback: kill by name
pkill -f "bin/controller" || true
pkill -f "bin/agent" || true

echo "✅ All processes stopped"
