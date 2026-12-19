// Command greenhouse-core ingests telemetry, stores it and opens requests.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/SamuelDenani/estufa/server/core/internal/api"
	"github.com/SamuelDenani/estufa/server/core/internal/config"
	"github.com/SamuelDenani/estufa/server/core/internal/ingest"
	"github.com/SamuelDenani/estufa/server/core/internal/store"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(log); err != nil {
		log.Error("exit", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	cfg, err := config.FromEnv()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	st, err := store.Open(ctx, cfg.DBPath)
	if err != nil {
		return err
	}
	defer st.Close()

	handler := &ingest.Handler{Store: st, Log: log, Now: time.Now}
	client, err := ingest.Connect(ctx, ingest.MQTTConfig{
		URL: cfg.MQTTURL, Username: cfg.MQTTUsername, Password: cfg.MQTTPassword, ClientID: "greenhouse-core",
	}, handler)
	if err != nil {
		return err
	}
	defer client.Disconnect(1000)

	go dailyCompaction(ctx, st, log)

	srv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           (&api.Server{Store: st, Log: log}).Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()
	log.Info("http listening", "addr", cfg.HTTPAddr)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// dailyCompaction folds raw readings older than 30 days into hourly rows,
// once at start and then every 24 h.
func dailyCompaction(ctx context.Context, st *store.Store, log *slog.Logger) {
	ticker := time.NewTicker(24 * time.Hour)
	defer ticker.Stop()
	for {
		n, err := st.Compact(ctx, time.Now())
		if err != nil {
			log.Error("compaction failed", "err", err)
		} else {
			log.Info("compaction done", "raw_rows_removed", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
