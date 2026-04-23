package main

import (
	"math/rand/v2"
	"time"
)

// Scenario defines a traffic pattern for the simulator.
type Scenario string

const (
	// ScenarioNominal simulates healthy traffic well within SLO.
	ScenarioNominal Scenario = "nominal"
	// ScenarioDegraded simulates slow burn — slightly above SLO threshold.
	ScenarioDegraded Scenario = "degraded"
	// ScenarioIncident simulates a fast-burn incident with high error rate.
	ScenarioIncident Scenario = "incident"
	// ScenarioRecovery simulates error rate returning to nominal after an incident.
	ScenarioRecovery Scenario = "recovery"
)

// ScenarioConfig defines the error rate and latency multiplier for a scenario.
type ScenarioConfig struct {
	// ErrorRate is the fraction of requests that return 5xx (0.0–1.0).
	ErrorRate float64
	// LatencyMultiplier scales the baseline 50ms latency.
	LatencyMultiplier float64
	// BurnRate is the approximate burn rate multiple for this scenario.
	// BurnRate = errorRate / (1 - SLOTarget). At SLO=99.9%, 1% errors → burn rate 10.
	BurnRate float64
}

var scenarioConfigs = map[Scenario]ScenarioConfig{
	ScenarioNominal:  {ErrorRate: 0.0001, LatencyMultiplier: 1.0, BurnRate: 0.1},
	ScenarioDegraded: {ErrorRate: 0.005, LatencyMultiplier: 2.0, BurnRate: 5.0},
	ScenarioIncident: {ErrorRate: 0.05, LatencyMultiplier: 4.0, BurnRate: 50.0},
	ScenarioRecovery: {ErrorRate: 0.0003, LatencyMultiplier: 1.2, BurnRate: 0.3},
}

// ConfigForScenario returns the ScenarioConfig for the given scenario name.
// Unknown scenarios fall back to ScenarioNominal.
func ConfigForScenario(s Scenario) ScenarioConfig {
	cfg, ok := scenarioConfigs[s]
	if !ok {
		return scenarioConfigs[ScenarioNominal]
	}
	return cfg
}

// Generator drives synthetic traffic against the Metrics instruments.
type Generator struct {
	metrics  *Metrics
	scenario Scenario
	rps      int // requests per second
}

// NewGenerator creates a Generator with the given scenario and request rate.
func NewGenerator(m *Metrics, scenario Scenario, rps int) *Generator {
	if rps <= 0 {
		rps = 100
	}
	return &Generator{metrics: m, scenario: scenario, rps: rps}
}

// Run emits synthetic metrics until stop is closed.
func (g *Generator) Run(stop <-chan struct{}) {
	cfg := ConfigForScenario(g.scenario)
	ticker := time.NewTicker(time.Second / time.Duration(g.rps))
	defer ticker.Stop()

	// Simulate a 30-day error budget consumed so far.
	var requestsSent, errorsEmitted float64

	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			g.emitRequest(cfg, &requestsSent, &errorsEmitted)
		}
	}
}

func (g *Generator) emitRequest(cfg ScenarioConfig, sent, errs *float64) {
	route := pickRoute()
	latency := baseLatency(route) * cfg.LatencyMultiplier * (0.8 + 0.4*rand.Float64())

	*sent++
	if rand.Float64() < cfg.ErrorRate {
		*errs++
		g.metrics.RequestsTotal.WithLabelValues("5xx", route).Inc()
	} else {
		g.metrics.RequestsTotal.WithLabelValues("2xx", route).Inc()
	}

	g.metrics.RequestDuration.WithLabelValues(route).Observe(latency)
	g.metrics.BurnRate.Set(cfg.BurnRate)

	// Error budget: monthly budget = (1 - SLOTarget) requests.
	// For SLO=99.9%, budget = 0.001 of all requests per 30 days.
	// Approximate remaining budget from recent window.
	if *sent > 0 {
		recentErrorRate := *errs / *sent
		sloTarget := 0.999
		monthlyBudget := 1 - sloTarget
		if monthlyBudget > 0 {
			remaining := 1 - (recentErrorRate / monthlyBudget)
			if remaining < 0 {
				remaining = 0
			}
			g.metrics.ErrorBudgetRemaining.Set(remaining)
		}
	}
}

func pickRoute() string {
	routes := []string{"/api/v1/orders", "/api/v1/payments", "/api/v1/users", "/health"}
	return routes[rand.IntN(len(routes))]
}

func baseLatency(route string) float64 {
	switch route {
	case "/api/v1/payments":
		return 0.12
	case "/api/v1/orders":
		return 0.08
	case "/health":
		return 0.002
	default:
		return 0.05
	}
}
