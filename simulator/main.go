package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// Burn rate math (printed at startup):
//
//	SLO target:    99.9% availability (error budget = 0.1% of requests)
//	Monthly budget: 43.8 minutes of downtime = 0.001 * 30d * 24h * 60m
//
//	Multi-window burn rate thresholds (Google SRE Workbook):
//	  Fast:   burn_rate > 14.4  AND measured over 1h + 5m  → page immediately
//	          14.4 × 0.001 × 1h/720h = 2% of monthly budget consumed in 1h
//	  Medium: burn_rate > 6     AND measured over 6h + 30m → page (less urgent)
//	          6   × 0.001 × 6h/720h = 5% of monthly budget consumed in 6h
//	  Slow:   burn_rate > 3     AND measured over 3d + 6h  → create ticket
//
// Why multi-window?
//
//	A single long window catches slow burns but reacts slowly to fast incidents.
//	A single short window fires quickly but produces false positives on spikes.
//	The combination of a long window (signal) and a short window (reset) gives
//	both precision and recall.
func main() {
	addr := flag.String("addr", ":9090", "metrics server address")
	scenarioFlag := flag.String("scenario", "nominal", "traffic scenario: nominal|degraded|incident|recovery")
	rps := flag.Int("rps", 200, "simulated requests per second")
	flag.Parse()

	scenario := Scenario(*scenarioFlag)
	cfg := ConfigForScenario(scenario)

	fmt.Printf("╔══════════════════════════════════════════════════════════╗\n")
	fmt.Printf("║          SLO Burn Rate Alert Simulator                   ║\n")
	fmt.Printf("╠══════════════════════════════════════════════════════════╣\n")
	fmt.Printf("║  SLO target:      99.9%% availability                    ║\n")
	fmt.Printf("║  Monthly budget:  43.8 min (0.1%% of 30d)                ║\n")
	fmt.Printf("║                                                          ║\n")
	fmt.Printf("║  Alert thresholds (multi-window, Google SRE Workbook):   ║\n")
	fmt.Printf("║    CRITICAL  burn_rate > 14.4  (1h + 5m windows)        ║\n")
	fmt.Printf("║    WARNING   burn_rate > 6     (6h + 30m windows)       ║\n")
	fmt.Printf("║    INFO      burn_rate > 3     (3d + 6h windows)        ║\n")
	fmt.Printf("╠══════════════════════════════════════════════════════════╣\n")
	fmt.Printf("║  Scenario:        %-20s               ║\n", scenario)
	fmt.Printf("║  Error rate:      %.4f (%.1f%%)                        ║\n", cfg.ErrorRate, cfg.ErrorRate*100)
	fmt.Printf("║  Burn rate:       %.1fx                                  ║\n", cfg.BurnRate)
	fmt.Printf("║  Metrics:         http://%s/metrics               ║\n", *addr)
	fmt.Printf("╚══════════════════════════════════════════════════════════╝\n\n")

	reg := prometheus.NewRegistry()
	metrics := NewMetrics(reg)
	gen := NewGenerator(metrics, scenario, *rps)
	srv := NewServer(*addr, reg)

	stop := make(chan struct{})
	go gen.Run(stop)

	go func() {
		log.Printf("metrics server listening on %s", *addr)
		if err := srv.ListenAndServe(); err != nil {
			log.Printf("server stopped: %v", err)
		}
	}()

	// Log burn rate every 10 seconds
	go func() {
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				sloTarget := 0.999
				budgetFraction := (1 - sloTarget)
				log.Printf("scenario=%s burn_rate=%.1fx error_rate=%.4f%% budget_threshold_fast=%.4f%% budget_threshold_medium=%.4f%%",
					scenario,
					cfg.BurnRate,
					cfg.ErrorRate*100,
					14.4*budgetFraction*100,
					6*budgetFraction*100,
				)
			}
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	close(stop)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
	fmt.Println("\nSimulator stopped.")
}
