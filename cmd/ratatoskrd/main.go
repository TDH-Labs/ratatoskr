package main

import (
	"context"
	"log"
	"os/signal"
	"syscall"
	"time"

	"github.com/tdhlabs/ratatoskr/internal/config"
	"github.com/tdhlabs/ratatoskr/internal/server"
)

// shutdownTimeout bounds how long a SIGINT/SIGTERM waits for in-flight
// requests and node teardown (embedded mode: TUN + multicast) before exiting
// anyway, so a slow embedded Close() can't hang a restart/redeploy forever.
const shutdownTimeout = 10 * time.Second

func main() {
	cfg := config.Load()
	srv, err := server.New(cfg)
	if err != nil {
		log.Fatalf("server: %v", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 1)
	go func() { errCh <- srv.ListenAndServe() }()

	select {
	case err := <-errCh:
		if err != nil {
			log.Fatalf("server: %v", err)
		}
	case <-ctx.Done():
		stop()
		log.Print("shutting down...")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			log.Printf("shutdown: %v", err)
		}
	}
}
