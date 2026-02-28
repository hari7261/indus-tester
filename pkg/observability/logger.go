package observability

import (
	"log/slog"
	"os"
)

// NewLogger creates a structured JSON logger with run_id and component labels.
func NewLogger(component string, runID string) *slog.Logger {
	opts := &slog.HandlerOptions{
		Level: slog.LevelInfo,
	}
	handler := slog.NewJSONHandler(os.Stderr, opts)
	logger := slog.New(handler).With(
		slog.String("component", component),
	)
	if runID != "" {
		logger = logger.With(slog.String("run_id", runID))
	}
	return logger
}
