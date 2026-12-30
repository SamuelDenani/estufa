// Command demo runs the panel on a simulated greenhouse, with no board, broker
// or secret. Every number and photo it shows is made up.
//
//	go run ./cmd/demo -scenario thirsty
//	open http://127.0.0.1:8090
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"time"

	"github.com/SamuelDenani/estufa/server/core/internal/api"
	"github.com/SamuelDenani/estufa/server/core/internal/events"
	"github.com/SamuelDenani/estufa/server/core/internal/photos"
	"github.com/SamuelDenani/estufa/server/core/internal/rules"
	"github.com/SamuelDenani/estufa/server/core/internal/store"
)

const login = "demo@example.com"

func main() {
	addr := flag.String("addr", "127.0.0.1:8090", "address to listen on; it has no login, keep it on the loopback")
	scenario := flag.String("scenario", "thirsty", "thirsty, fine, silent, two or empty")
	every := flag.Duration("every", 5*time.Second, "how often a live reading arrives; 0 turns them off")
	flag.Parse()
	if err := run(*addr, *scenario, *every); err != nil {
		log.Fatal(err)
	}
}

func run(addr, scenario string, every time.Duration) error {
	if host, _, err := net.SplitHostPort(addr); err != nil || !net.ParseIP(host).IsLoopback() {
		return fmt.Errorf("the demo has no login: use a loopback address, not %q", addr)
	}
	if !strings.Contains(" thirsty fine silent two empty ", " "+scenario+" ") {
		return fmt.Errorf("unknown scenario %q", scenario)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	dir, err := os.MkdirTemp("", "greenhouse-demo-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	st, err := store.Open(ctx, filepath.Join(dir, "demo.db"))
	if err != nil {
		return err
	}
	defer st.Close()
	// The file is thrown away at the end, so nothing waits for the disk.
	if _, err := st.DB().ExecContext(ctx, `PRAGMA synchronous = OFF`); err != nil {
		return err
	}

	hub := &events.Hub{}
	quiet := slog.New(slog.DiscardHandler)
	engine := &rules.Engine{DB: st.DB(), Log: quiet, Events: hub}
	ps := &photos.Store{DB: st.DB(), Dir: filepath.Join(dir, "photos"), Tokens: map[string]string{"cam-1": "demo"}}
	world := &world{store: st, engine: engine, photos: ps, hub: hub, scenario: scenario}
	if err := world.seed(ctx, time.Now()); err != nil {
		return err
	}
	if every > 0 && scenario != "silent" && scenario != "empty" {
		go world.live(ctx, every)
	}

	panel := (&api.Server{Store: st, Rules: engine, Log: quiet, Photos: ps, Events: hub}).PanelHandler(api.Guard{Login: login})
	srv := &http.Server{Addr: addr, ReadHeaderTimeout: 5 * time.Second,
		BaseContext: func(net.Listener) context.Context { return ctx },
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// What the entrance of the tailnet does in the real one.
			r.Header.Set(api.LoginHeader, login)
			panel.ServeHTTP(w, r)
		})}
	go func() {
		<-ctx.Done()
		limit, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(limit)
	}()
	fmt.Printf("simulated greenhouse (%s) at http://%s\n", scenario, addr)
	if err := srv.ListenAndServe(); err != http.ErrServerClosed {
		return err
	}
	return nil
}
