// Command greenhouse-core ingests telemetry, stores it and opens requests.
package main

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/SamuelDenani/estufa/server/core/internal/api"
	"github.com/SamuelDenani/estufa/server/core/internal/config"
	"github.com/SamuelDenani/estufa/server/core/internal/events"
	"github.com/SamuelDenani/estufa/server/core/internal/ingest"
	"github.com/SamuelDenani/estufa/server/core/internal/notify"
	"github.com/SamuelDenani/estufa/server/core/internal/photos"
	"github.com/SamuelDenani/estufa/server/core/internal/rules"
	"github.com/SamuelDenani/estufa/server/core/internal/store"
)

//go:embed rules.yaml
var defaultRules []byte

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

	ruleSet, err := loadRules(cfg.RulesPath)
	if err != nil {
		return err
	}
	hub := &events.Hub{}
	engine := &rules.Engine{DB: st.DB(), Rules: ruleSet, Log: log, Events: hub}
	tokens := &notify.Tokens{DB: st.DB()}
	if cfg.NTFYURL != "" {
		engine.Notifier = &notify.Ntfy{URL: cfg.NTFYURL, Topic: cfg.NTFYTopic, Token: cfg.NTFYToken,
			PublicBaseURL: cfg.PublicBaseURL, PanelURL: cfg.PanelURL, Tokens: tokens}
	} else {
		log.Warn("NTFY_URL not set, phone notifications are off")
	}

	handler := &ingest.Handler{Store: st, Log: log, Now: time.Now, Listener: engine, Events: hub}
	client := ingest.Connect(ctx, ingest.MQTTConfig{
		URL: cfg.MQTTURL, Username: cfg.MQTTUsername, Password: cfg.MQTTPassword, ClientID: "greenhouse-core",
	}, handler)
	defer client.Disconnect(1000)

	cameraTokens, err := photos.ParseTokens(cfg.CameraTokens)
	if err != nil {
		return err
	}
	photoStore := &photos.Store{DB: st.DB(), Dir: cfg.PhotosDir, Tokens: cameraTokens}

	go dailyCleanup(ctx, st, photoStore, log)
	go silenceCheck(ctx, engine, log)

	server := &api.Server{Store: st, Rules: engine, Log: log, Tokens: tokens, Photos: photoStore, Events: hub}
	if cfg.TailnetLogin == "" {
		log.Warn("TAILNET_LOGIN not set, the panel refuses everyone")
	}
	nodes, err := net.Listen("tcp", cfg.HTTPAddr)
	if err != nil {
		return err
	}
	defer nodes.Close()
	panel, err := listenPanel(cfg)
	if err != nil {
		return err
	}
	defer panel.Close()
	return serve(ctx, log, map[net.Listener]http.Handler{
		nodes: server.NodeHandler(),
		panel: server.PanelHandler(api.Guard{Login: cfg.TailnetLogin, Hosts: cfg.PanelHosts}),
	})
}

// listenPanel opens the socket of the panel or, without one, its port. Never
// both: the port would let in whoever the socket keeps out.
func listenPanel(cfg config.Config) (net.Listener, error) {
	if cfg.PanelSocket == "" {
		return net.Listen("tcp", cfg.PanelAddr)
	}
	// A core that was killed leaves its socket behind, and nobody listens there.
	if old, err := os.Lstat(cfg.PanelSocket); err == nil {
		if old.Mode()&os.ModeSocket == 0 {
			return nil, fmt.Errorf("PANEL_SOCKET: %s exists and is not a socket", cfg.PanelSocket)
		}
		if err := os.Remove(cfg.PanelSocket); err != nil {
			return nil, fmt.Errorf("PANEL_SOCKET: %w", err)
		}
	}
	l, err := net.Listen("unix", cfg.PanelSocket)
	if err != nil {
		return nil, fmt.Errorf("PANEL_SOCKET: %w", err)
	}
	// The entrance runs as another user. Who has the volume gets in, nobody else.
	if err := os.Chmod(cfg.PanelSocket, 0o666); err != nil {
		l.Close()
		return nil, fmt.Errorf("PANEL_SOCKET: %w", err)
	}
	return l, nil
}

// serve answers on each listener until ctx ends or one of them fails.
func serve(ctx context.Context, log *slog.Logger, handlers map[net.Listener]http.Handler) error {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	failed := make(chan error, len(handlers))
	var servers []*http.Server
	for l, handler := range handlers {
		srv := &http.Server{Handler: handler, ReadHeaderTimeout: 10 * time.Second}
		servers = append(servers, srv)
		// Ends the open event streams on shutdown, which would otherwise wait for them.
		srv.BaseContext = func(net.Listener) context.Context { return ctx }
		go func() {
			log.Info("http listening", "addr", l.Addr().String())
			if err := srv.Serve(l); err != nil && !errors.Is(err, http.ErrServerClosed) {
				failed <- fmt.Errorf("%s: %w", l.Addr(), err)
			}
		}()
	}
	var err error
	select {
	case <-ctx.Done():
	case err = <-failed:
		stop()
	}
	limit, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, srv := range servers {
		_ = srv.Shutdown(limit)
	}
	return err
}

// dailyCleanup folds raw readings older than 30 days into hourly rows and
// deletes photos older than 30 days, once at start and then every 24 h.
func dailyCleanup(ctx context.Context, st *store.Store, ps *photos.Store, log *slog.Logger) {
	ticker := time.NewTicker(24 * time.Hour)
	defer ticker.Stop()
	for {
		now := time.Now()
		if n, err := st.Compact(ctx, now); err != nil {
			log.Error("compaction failed", "err", err)
		} else {
			log.Info("compaction done", "raw_rows_removed", n)
		}
		if n, err := ps.Prune(ctx, now); err != nil {
			log.Error("photo retention failed", "err", err)
		} else {
			log.Info("photo retention done", "photos_removed", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// silenceCheck opens "node without data" requests, once a minute.
func silenceCheck(ctx context.Context, engine *rules.Engine, log *slog.Logger) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			if err := engine.CheckSilence(ctx, now); err != nil {
				log.Error("silence check failed", "err", err)
			}
		}
	}
}

func loadRules(path string) ([]rules.Rule, error) {
	if path == "" {
		return rules.Parse(defaultRules)
	}
	return rules.Load(path)
}
