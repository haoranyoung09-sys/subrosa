package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"subrosa/internal/config"
	"subrosa/internal/server"
	"subrosa/internal/store"
	"subrosa/internal/webembed"
)

func main() {
	cfg, err := config.LoadFromEnv()
	if err != nil {
		fmt.Fprintf(os.Stderr, "subrosa config error: %v\n", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var st store.Store
	switch cfg.StoreBackend {
	case "redis":
		dialCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		st, err = store.NewRedisStore(dialCtx, cfg.RedisAddr, cfg.RedisPassword, cfg.RedisDB)
		cancel()
		if err != nil {
			fmt.Fprintf(os.Stderr, "subrosa redis init error: %v\n", err)
			os.Exit(1)
		}
	default:
		st = store.NewMemoryStore()
	}
	defer func() { _ = st.Close() }()

	distFS, err := webembed.DistFS()
	if err != nil {
		fmt.Fprintf(os.Stderr, "subrosa embedded assets error: %v\n", err)
		os.Exit(1)
	}

	srv := server.New(cfg, st, server.Options{
		StaticFS: distFS,
		LogOut:   io.Discard,
	})

	httpServer := &http.Server{
		Addr:              cfg.Addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
		ErrorLog:          log.New(io.Discard, "", 0),
	}

	errCh := make(chan error, 1)
	go func() {
		fmt.Printf("subrosa blind relay listening on %s (store=%s, access_log=disabled)\n", cfg.Addr, cfg.StoreBackend)
		if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			errCh <- err
		}
	}()

	select {
	case <-ctx.Done():
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpServer.Shutdown(shutCtx)
	case err := <-errCh:
		fmt.Fprintf(os.Stderr, "subrosa server error: %v\n", err)
		os.Exit(1)
	}
}
