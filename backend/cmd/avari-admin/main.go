// avari-admin serves the minimal launch management API over existing Gate nodes.
package main

import (
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/admin"
)

func main() {
	configPath := flag.String("config", "", "path to admin service JSON configuration")
	flag.Parse()
	if err := run(*configPath); err != nil {
		log.Fatal(err)
	}
}

func run(path string) error {
	if path == "" {
		return errors.New("admin config path required")
	}
	cfg, err := admin.LoadConfig(path)
	if err != nil {
		return err
	}
	svc, err := admin.New(cfg)
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		return errors.New("admin listen failed")
	}
	server := &http.Server{
		Handler:           svc.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       20 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	done := make(chan error, 1)
	go func() {
		if cfg.TLSCert != "" {
			server.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12}
			done <- server.ServeTLS(ln, cfg.TLSCert, cfg.TLSKey)
			return
		}
		done <- server.Serve(ln)
	}()
	log.Printf("avari-admin listening on %s tls=%t nodes=%d", cfg.Listen, cfg.TLSCert != "", len(cfg.Nodes))
	select {
	case err := <-done:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdown); err != nil {
		server.Close()
	}
	return nil
}
