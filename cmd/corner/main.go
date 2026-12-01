// Command corner is the whole site: one process, one SQLite file, no outbound
// network calls at runtime.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	// Embedded zone database: the runtime image is distroless, so
	// time.LoadLocation would otherwise fail for DISPLAY_TZ (DESIGN §15.1).
	_ "time/tzdata"

	"github.com/zyition/corner/internal/config"
	"github.com/zyition/corner/internal/ids"
	"github.com/zyition/corner/internal/store"
	"github.com/zyition/corner/internal/text"
	"github.com/zyition/corner/internal/web"
)

func main() {
	healthcheck := flag.Bool("healthcheck", false, "check the database and exit (for compose)")
	flag.Parse()

	if err := run(*healthcheck); err != nil {
		slog.New(slog.NewJSONHandler(os.Stderr, nil)).Error("fatal", "err", err.Error())
		os.Exit(1)
	}
}

func run(healthcheck bool) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	// The health probe answers a question about the file, not about the site:
	// no listener, no schema migration, no state change.
	if healthcheck {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := store.Probe(ctx, cfg.DBPath); err != nil {
			return fmt.Errorf("healthcheck: %w", err)
		}
		fmt.Println("ok")
		return nil
	}

	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.LogLevel}))
	slog.SetDefault(log)

	bootCtx, bootCancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer bootCancel()

	st, err := store.Open(bootCtx, cfg.DBPath)
	if err != nil {
		return err
	}
	defer st.Close()

	// The counter is a denormalisation of the like log; make sure it is true
	// before serving a single page. Normally a no-op.
	if fixed, err := st.ReconcileLikes(bootCtx); err != nil {
		return err
	} else if fixed > 0 {
		log.Warn("reconciled like counters", "rows", fixed)
	}

	codec, err := ids.New(cfg.HashidsSalt)
	if err != nil {
		return err
	}

	srv := web.New(cfg, web.Deps{
		Log:    log,
		Store:  st,
		IDs:    codec,
		Filter: text.LoadFilter(),
	})

	httpSrv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 << 10,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	serveErr := make(chan error, 1)
	go func() {
		log.Info("listening", "addr", cfg.Addr, "base_url", cfg.BaseURL, "dev", cfg.Dev)
		serveErr <- httpSrv.ListenAndServe()
	}()

	select {
	case err := <-serveErr:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	case <-ctx.Done():
	}

	log.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := httpSrv.Shutdown(shutdownCtx); err != nil {
		return err
	}
	return nil
}
