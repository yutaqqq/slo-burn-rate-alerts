// Package main implements a Prometheus metrics server that exposes
// SLO-relevant metrics for an HTTP service, allowing local testing of
// burn rate alert rules without a real workload.
package main

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// Metrics holds all Prometheus instruments for the simulated service.
type Metrics struct {
	// RequestsTotal counts HTTP requests by status class (2xx, 5xx, etc.).
	RequestsTotal *prometheus.CounterVec
	// RequestDuration observes HTTP request duration in seconds.
	RequestDuration *prometheus.HistogramVec
	// ErrorBudgetRemaining tracks the remaining error budget (0.0–1.0).
	ErrorBudgetRemaining prometheus.Gauge
	// BurnRate tracks the current simulated burn rate.
	BurnRate prometheus.Gauge
}

// NewMetrics registers all metrics with reg and returns the Metrics struct.
func NewMetrics(reg prometheus.Registerer) *Metrics {
	return &Metrics{
		RequestsTotal: promauto.With(reg).NewCounterVec(prometheus.CounterOpts{
			Namespace: "slo",
			Subsystem: "http",
			Name:      "requests_total",
			Help:      "Total HTTP requests partitioned by status class.",
		}, []string{"status_class", "route"}),

		RequestDuration: promauto.With(reg).NewHistogramVec(prometheus.HistogramOpts{
			Namespace: "slo",
			Subsystem: "http",
			Name:      "request_duration_seconds",
			Help:      "HTTP request duration in seconds.",
			Buckets:   []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5},
		}, []string{"route"}),

		ErrorBudgetRemaining: promauto.With(reg).NewGauge(prometheus.GaugeOpts{
			Namespace: "slo",
			Name:      "error_budget_remaining_ratio",
			Help:      "Remaining error budget as a ratio of the monthly budget (1.0 = full, 0.0 = exhausted).",
		}),

		BurnRate: promauto.With(reg).NewGauge(prometheus.GaugeOpts{
			Namespace: "slo",
			Name:      "burn_rate_current",
			Help:      "Current burn rate multiple relative to SLO target (1.0 = on pace, 14.4 = fast-burn threshold).",
		}),
	}
}
