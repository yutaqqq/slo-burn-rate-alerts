package main

import (
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
)

func TestConfigForScenario_ReturnsCorrectBurnRate(t *testing.T) {
	tests := []struct {
		scenario     Scenario
		minBurnRate  float64
		maxErrorRate float64
	}{
		{ScenarioNominal, 0.0, 0.001},
		{ScenarioDegraded, 1.0, 0.01},
		{ScenarioIncident, 10.0, 0.1},
		{ScenarioRecovery, 0.0, 0.001},
	}

	for _, tt := range tests {
		t.Run(string(tt.scenario), func(t *testing.T) {
			cfg := ConfigForScenario(tt.scenario)
			if cfg.BurnRate < tt.minBurnRate {
				t.Errorf("scenario %s: burn rate %.2f < minimum %.2f", tt.scenario, cfg.BurnRate, tt.minBurnRate)
			}
			if cfg.ErrorRate > tt.maxErrorRate {
				t.Errorf("scenario %s: error rate %.4f > max %.4f", tt.scenario, cfg.ErrorRate, tt.maxErrorRate)
			}
		})
	}
}

func TestConfigForScenario_UnknownFallsBackToNominal(t *testing.T) {
	cfg := ConfigForScenario("nonexistent")
	nominal := ConfigForScenario(ScenarioNominal)
	if cfg.BurnRate != nominal.BurnRate {
		t.Errorf("expected fallback to nominal burn rate %.2f, got %.2f", nominal.BurnRate, cfg.BurnRate)
	}
}

func TestGenerator_EmitsMetrics(t *testing.T) {
	reg := prometheus.NewRegistry()
	metrics := NewMetrics(reg)
	gen := NewGenerator(metrics, ScenarioNominal, 500)

	stop := make(chan struct{})
	go gen.Run(stop)
	time.Sleep(100 * time.Millisecond)
	close(stop)

	// Verify that RequestsTotal has been incremented.
	families, err := reg.Gather()
	if err != nil {
		t.Fatalf("gather metrics: %v", err)
	}

	var found bool
	for _, mf := range families {
		if mf.GetName() == "slo_http_requests_total" {
			found = true
			var total float64
			for _, m := range mf.GetMetric() {
				total += m.GetCounter().GetValue()
			}
			if total == 0 {
				t.Error("expected slo_http_requests_total > 0")
			}
		}
	}
	if !found {
		t.Error("metric slo_http_requests_total not found")
	}
}

func TestGenerator_IncidentScenarioHighErrorRate(t *testing.T) {
	reg := prometheus.NewRegistry()
	metrics := NewMetrics(reg)
	gen := NewGenerator(metrics, ScenarioIncident, 1000)

	stop := make(chan struct{})
	go gen.Run(stop)
	time.Sleep(200 * time.Millisecond)
	close(stop)

	families, err := reg.Gather()
	if err != nil {
		t.Fatalf("gather: %v", err)
	}

	var ok2xx, err5xx float64
	for _, mf := range families {
		if mf.GetName() != "slo_http_requests_total" {
			continue
		}
		for _, m := range mf.GetMetric() {
			class := labelValue(m, "status_class")
			switch class {
			case "2xx":
				ok2xx += m.GetCounter().GetValue()
			case "5xx":
				err5xx += m.GetCounter().GetValue()
			}
		}
	}

	total := ok2xx + err5xx
	if total == 0 {
		t.Fatal("no requests emitted")
	}
	errorRate := err5xx / total
	// Incident scenario error rate should be significantly above 1%.
	if errorRate < 0.02 {
		t.Errorf("incident scenario error rate too low: %.4f (expected >= 0.02)", errorRate)
	}
}

func labelValue(m *dto.Metric, name string) string {
	for _, lp := range m.GetLabel() {
		if lp.GetName() == name {
			return lp.GetValue()
		}
	}
	return ""
}
