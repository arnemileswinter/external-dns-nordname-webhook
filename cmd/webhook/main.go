// Copyright The external-dns-nordname-webhook Authors
// SPDX-License-Identifier: Apache-2.0

// Command webhook is an ExternalDNS webhook provider for NordName DNS.
//
// It runs as a sidecar of ExternalDNS. The provider API listens on localhost only
// (default 127.0.0.1:8888); the health endpoints listen on all interfaces (default :8080).
package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	log "github.com/sirupsen/logrus"
	"sigs.k8s.io/external-dns/provider/webhook/api"

	"github.com/arnemileswinter/external-dns-nordname-webhook/internal/config"
	"github.com/arnemileswinter/external-dns-nordname-webhook/internal/nordname"
	"github.com/arnemileswinter/external-dns-nordname-webhook/internal/provider"
)

// Set by the release build.
var (
	version = "dev"
	commit  = "none"
)

func main() {
	if len(os.Args) > 1 && (os.Args[1] == "--version" || os.Args[1] == "version") {
		fmt.Printf("%s (%s)\n", version, commit)
		return
	}
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	cfg, err := config.FromEnv(os.Getenv, os.ReadFile)
	if err != nil {
		return err
	}
	if err := setupLogging(cfg.LogLevel, cfg.LogFormat); err != nil {
		return err
	}
	client, err := nordname.New(cfg.APIURL, cfg.APIKey, nil)
	if err != nil {
		return err
	}
	p, err := provider.New(client, provider.Config{
		Zones: cfg.Zones, TTLMin: cfg.TTLMin, TTLMax: cfg.TTLMax, DryRun: cfg.DryRun,
	})
	if err != nil {
		return err
	}
	log.Infof("external-dns-nordname-webhook %s (%s): zones %s, provider API %s, health %s, dry run %t",
		version, commit, strings.Join(cfg.Zones, ","), cfg.ProviderAddr, cfg.HealthAddr, cfg.DryRun)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	started := make(chan struct{}, 1)
	go api.StartHTTPApi(api.ServerOptions{
		Provider:          p,
		StartedChan:       started,
		ProviderPort:      cfg.ProviderAddr,
		ReadTimeout:       cfg.ReadTimeout,
		WriteTimeout:      cfg.WriteTimeout,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxBodySize:       8 << 20,
	})

	health := &http.Server{
		Addr:              cfg.HealthAddr,
		Handler:           healthHandler(started),
		ReadHeaderTimeout: 5 * time.Second,
	}
	errc := make(chan error, 1)
	go func() {
		if err := health.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errc <- err
		}
	}()

	select {
	case <-ctx.Done():
		log.Info("shutting down")
	case err := <-errc:
		return err
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return health.Shutdown(shutdownCtx)
}

// healthHandler serves /healthz (process is up) and /readyz (provider API is listening).
func healthHandler(started <-chan struct{}) http.Handler {
	ready := make(chan struct{})
	go func() {
		<-started
		close(ready)
	}()
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	mux.HandleFunc("/readyz", func(w http.ResponseWriter, _ *http.Request) {
		select {
		case <-ready:
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("ok"))
		default:
			http.Error(w, "starting", http.StatusServiceUnavailable)
		}
	})
	return mux
}

func setupLogging(level, format string) error {
	l, err := log.ParseLevel(level)
	if err != nil {
		return fmt.Errorf("LOG_LEVEL: %w", err)
	}
	log.SetLevel(l)
	switch format {
	case "text":
		log.SetFormatter(&log.TextFormatter{FullTimestamp: true})
	case "json":
		log.SetFormatter(&log.JSONFormatter{})
	default:
		return fmt.Errorf("LOG_FORMAT: %q is not text or json", format)
	}
	return nil
}
