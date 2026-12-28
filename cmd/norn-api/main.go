package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/mixtusmax/norn-api/internal/config"
	"github.com/mixtusmax/norn-api/internal/server"
	"github.com/mixtusmax/norn-api/internal/storage"
	"github.com/mixtusmax/norn-api/internal/version"
)

func main() {
	if len(os.Args) > 1 && (os.Args[1] == "--version" || os.Args[1] == "-v" || os.Args[1] == "version") {
		fmt.Printf("norn-api %s (commit=%s built=%s)\n", version.Version, version.Commit, version.BuildDate)
		return
	}

	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("load config: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	store, err := storage.Open(ctx, cfg)
	cancel()
	if err != nil {
		log.Fatalf("open storage: %v", err)
	}
	defer func() { _ = store.Close() }()

	handler, err := server.New(cfg, store)
	if err != nil {
		log.Fatalf("init server: %v", err)
	}

	proberCtx, proberCancel := context.WithCancel(context.Background())
	defer proberCancel()
	handler.StartBackgroundProber(proberCtx)

	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       90 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		log.Printf("norn-api %s listening on %s (dialect=%s, origin=%s)", version.Version, cfg.Addr, store.Dialect(), cfg.PublicOrigin)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			errCh <- err
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	select {
	case err := <-errCh:
		log.Fatalf("http server error: %v", err)
	case sig := <-sigCh:
		log.Printf("received %s, shutting down gracefully...", sig)
		shutCtx, shutCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer shutCancel()
		if err := srv.Shutdown(shutCtx); err != nil {
			log.Printf("shutdown error: %v", err)
		}
	}
}
