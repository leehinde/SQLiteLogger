package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"loggineserver/internal/config"
	"loggineserver/internal/httpapi"
	"loggineserver/internal/store"
)

func main() {
	cfg := config.Parse()

	db, err := store.OpenSQLite(cfg.DBPath, cfg.RetentionDays)
	if err != nil {
		log.Fatalf("open sqlite: %v", err)
	}
	defer db.Close()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cleanupRetention(db, cfg.RetentionDays)
	go runRetentionLoop(ctx, db, cfg.RetentionDays)

	api := httpapi.NewServer(db, cfg.APIKey)
	server := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           api.Routes(),
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		log.Printf("4d-log-sink listening on %s", cfg.ListenAddr)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("http server: %v", err)
		}
	}()

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		log.Printf("http shutdown: %v", err)
	}
}

func runRetentionLoop(ctx context.Context, db *store.SQLiteStore, days int) {
	ticker := time.NewTicker(6 * time.Hour)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			cleanupRetention(db, days)
		}
	}
}

func cleanupRetention(db *store.SQLiteStore, days int) {
	deleted, err := db.CleanupRetention(context.Background(), days)
	if err != nil {
		log.Printf("retention cleanup failed: %v", err)
		return
	}
	if deleted > 0 {
		log.Printf("retention cleanup deleted %d rows", deleted)
	}
}
