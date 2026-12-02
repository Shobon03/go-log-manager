package main

import (
	"context"
	"errors"
	"fmt"
	"go-log-manager/internal/config"
	"go-log-manager/internal/ingest"
	"go-log-manager/internal/storage"
	handler "go-log-manager/internal/transport/http"
	"log"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatal(err)
	}

	dbCtx, dbCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer dbCancel()

	db, err := storage.NewDB(dbCtx, cfg)
	if err != nil {
		log.Fatal(err)
	}

	defer db.Close()

	repo := storage.NewLogRepository(db)
	ingestor := ingest.NewIngestor(repo, 50_000, 4, 2_000, 500*time.Millisecond)
	ingestor.Start()

	h := handler.NewHandler(ingestor, repo)

	server := &http.Server{
		Addr:         fmt.Sprintf(":%d", cfg.Port),
		Handler:      h.Routes(),
		ReadTimeout:  5 * time.Second,
		WriteTimeout: 10 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	signalCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go func() {
		slog.Info("server running", "addr", server.Addr)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("http server error", "err", err)
			stop()
		}
	}()
	<-signalCtx.Done()

	slog.Info("shutting down...")

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()

	if err := server.Shutdown(shutdownCtx); err != nil {
		slog.Error("server shutdown failed", "err", err)
	}

	ingestor.Shutdown()

	slog.Info("shutdown complete")
}
