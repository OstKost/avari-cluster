// avari-probe runs local/remote checks and sends observations to Collector
// using a bounded local queue. Probe credentials only allow report delivery.
package main

import (
	"context"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/monitoring"
)

func main() {
	id := flag.String("id", "", "probe ID")
	nodeID := flag.String("node-id", "", "node ID")
	point := flag.String("point", "local", "observation point: local, remote, entry, external")
	collectorURL := flag.String("collector-url", "", "collector base URL")
	tokenFile := flag.String("token-file", "", "0600 file with probe bearer token")
	checkURL := flag.String("check-url", "", "optional HTTP URL to probe")
	interval := flag.Duration("interval", 15*time.Second, "check interval")
	timeout := flag.Duration("timeout", 3*time.Second, "single check timeout")
	queue := flag.Int("queue", 100, "bounded observation queue")
	flag.Parse()
	if *id == "" || *collectorURL == "" || *tokenFile == "" {
		log.Fatal("id, collector-url and token-file are required")
	}
	token, err := readToken(*tokenFile)
	if err != nil {
		log.Fatal(err)
	}
	probe, err := monitoring.NewProbe(monitoring.ProbeConfig{ID: *id, NodeID: *nodeID, Point: *point, CollectorURL: *collectorURL, Token: token, QueueSize: *queue})
	if err != nil {
		log.Fatal(err)
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	client := &http.Client{Timeout: *timeout}
	ticker := time.NewTicker(*interval)
	defer ticker.Stop()
	check := func() {
		now := time.Now().UTC()
		if err := probe.Heartbeat(ctx); err != nil && ctx.Err() == nil {
			log.Printf("collector heartbeat unavailable: %v", err)
		}
		if *checkURL == "" {
			probe.Observe(ctx, monitoring.Observation{CheckType: "probe", Status: monitoring.StatusUp, ObservedAt: now})
			return
		}
		start := time.Now()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, *checkURL, nil)
		if err != nil {
			probe.Observe(ctx, monitoring.Observation{CheckType: "http", Target: *checkURL, Status: monitoring.StatusUnknown, ObservedAt: now, Detail: "invalid target"})
			return
		}
		resp, err := client.Do(req)
		latency := time.Since(start).Milliseconds()
		if err != nil {
			probe.Observe(ctx, monitoring.Observation{CheckType: "http", Target: *checkURL, Status: monitoring.StatusDown, ObservedAt: now, LatencyMS: &latency, Detail: "request failed"})
			return
		}
		resp.Body.Close()
		status := monitoring.StatusDown
		if resp.StatusCode >= 200 && resp.StatusCode < 400 {
			status = monitoring.StatusUp
		}
		probe.Observe(ctx, monitoring.Observation{CheckType: "http", Target: *checkURL, Status: status, ObservedAt: now, LatencyMS: &latency, Detail: "http status"})
	}
	check()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			check()
		}
	}
}

func readToken(path string) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return "", os.ErrPermission
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	token := strings.TrimSpace(string(b))
	if token == "" || len(token) > 4096 {
		return "", os.ErrInvalid
	}
	return token, nil
}
