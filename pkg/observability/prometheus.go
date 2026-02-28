// Package observability provides Prometheus metrics and structured logging.
package observability

import (
	"net/http"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// Metrics holds all Prometheus metrics for the system.
type Metrics struct {
	RequestsTotal    *prometheus.CounterVec
	RequestDuration  *prometheus.HistogramVec
	ErrorsTotal      *prometheus.CounterVec
	ActiveVUs        *prometheus.GaugeVec
	AgentsConnected  prometheus.Gauge
	RunState         *prometheus.GaugeVec
	ThresholdsPassed prometheus.Gauge
	ThresholdsFailed prometheus.Gauge
}

// NewMetrics registers and returns Prometheus metrics.
func NewMetrics(reg prometheus.Registerer, subsystem string) *Metrics {
	m := &Metrics{
		RequestsTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: "indus",
			Subsystem: subsystem,
			Name:      "requests_total",
			Help:      "Total number of requests executed.",
		}, []string{"scenario", "step", "status"}),
		RequestDuration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Namespace: "indus",
			Subsystem: subsystem,
			Name:      "request_duration_seconds",
			Help:      "Request duration in seconds.",
			Buckets:   prometheus.ExponentialBuckets(0.001, 2, 15), // 1ms to ~16s
		}, []string{"scenario", "step"}),
		ErrorsTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: "indus",
			Subsystem: subsystem,
			Name:      "errors_total",
			Help:      "Total number of errors.",
		}, []string{"scenario", "step"}),
		ActiveVUs: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Namespace: "indus",
			Subsystem: subsystem,
			Name:      "active_vus",
			Help:      "Number of currently active virtual users.",
		}, []string{"scenario"}),
		AgentsConnected: prometheus.NewGauge(prometheus.GaugeOpts{
			Namespace: "indus",
			Subsystem: subsystem,
			Name:      "agents_connected",
			Help:      "Number of connected agents.",
		}),
		RunState: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Namespace: "indus",
			Subsystem: subsystem,
			Name:      "run_state",
			Help:      "Current run state (0=pending, 1=running, 2=finished, 3=failed, 4=aborted).",
		}, []string{"run_id"}),
		ThresholdsPassed: prometheus.NewGauge(prometheus.GaugeOpts{
			Namespace: "indus",
			Subsystem: subsystem,
			Name:      "thresholds_passed",
			Help:      "Number of passed thresholds.",
		}),
		ThresholdsFailed: prometheus.NewGauge(prometheus.GaugeOpts{
			Namespace: "indus",
			Subsystem: subsystem,
			Name:      "thresholds_failed",
			Help:      "Number of failed thresholds.",
		}),
	}

	reg.MustRegister(
		m.RequestsTotal,
		m.RequestDuration,
		m.ErrorsTotal,
		m.ActiveVUs,
		m.AgentsConnected,
		m.RunState,
		m.ThresholdsPassed,
		m.ThresholdsFailed,
	)

	return m
}

// Handler returns an HTTP handler serving /metrics.
func Handler() http.Handler {
	return promhttp.Handler()
}
