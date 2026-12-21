// avari-collector is the independent Monitoring Collector service.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/monitoring"
)

func main() {
	listen := flag.String("listen", "127.0.0.1:8091", "listen address")
	dbPath := flag.String("db", "", "collector SQLite path")
	probeTokensFile := flag.String("probe-tokens-file", "", "0600 JSON file {probe_id: token}")
	apiTokenFile := flag.String("api-token-file", "", "0600 file with read API bearer token")
	retention := flag.Duration("retention", 24*time.Hour, "observation retention")
	staleAfter := flag.Duration("stale-after", 2*time.Minute, "freshness threshold")
	gapAfter := flag.Duration("gap-after", 4*time.Minute, "history gap threshold")
	alertThreshold := flag.Int("alert-threshold", 3, "consecutive Down observations before alert")
	flag.Parse()
	if *dbPath == "" || *probeTokensFile == "" || *apiTokenFile == "" {
		log.Fatal("db, probe-tokens-file and api-token-file are required")
	}
	probeTokens, err := readProbeTokens(*probeTokensFile)
	if err != nil {
		log.Fatal(err)
	}
	apiToken, err := readSecret(*apiTokenFile)
	if err != nil {
		log.Fatal(err)
	}
	collector, err := monitoring.Open(*dbPath, monitoring.Config{Retention: *retention, StaleAfter: *staleAfter, GapAfter: *gapAfter, AlertThreshold: *alertThreshold})
	if err != nil {
		log.Fatal(err)
	}
	defer collector.Close()
	handler := &monitoring.Handler{Collector: collector, ProbeTokens: probeTokens, APIToken: string(apiToken)}
	server := &http.Server{Addr: *listen, Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: 30 * time.Second}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	go func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if _, err := collector.Prune(ctx); err != nil && ctx.Err() == nil {
					log.Printf("collector prune failed: %v", err)
				}
			}
		}
	}()
	go func() {
		<-ctx.Done()
		shutdown, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		_ = server.Shutdown(shutdown)
	}()
	log.Printf("collector started listen=%s db=%s", *listen, *dbPath)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}

func readSecret(path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("secret file must be a private regular file")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(b) == 0 || len(b) > 4096 {
		return nil, errors.New("invalid secret file")
	}
	return []byte(trimSpace(string(b))), nil
}

func trimSpace(s string) string {
	for len(s) > 0 && (s[0] == ' ' || s[0] == '\n' || s[0] == '\r' || s[0] == '\t') {
		s = s[1:]
	}
	for len(s) > 0 && (s[len(s)-1] == ' ' || s[len(s)-1] == '\n' || s[len(s)-1] == '\r' || s[len(s)-1] == '\t') {
		s = s[:len(s)-1]
	}
	return s
}

func readProbeTokens(path string) (map[string]string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("probe token file must be a private regular file")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var out map[string]string
	if err := json.Unmarshal(b, &out); err != nil || len(out) == 0 {
		return nil, errors.New("invalid probe token file")
	}
	for id, token := range out {
		if id == "" || token == "" {
			return nil, errors.New("invalid probe token entry")
		}
	}
	return out, nil
}
