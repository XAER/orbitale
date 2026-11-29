// Command orbitale runs the dashboard server: API, metrics storage and UI.
package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/XAER/orbitale/internal/config"
	"github.com/XAER/orbitale/internal/server"
	"github.com/XAER/orbitale/internal/store"
	"github.com/XAER/orbitale/web"
)

var version = "dev"

func main() {
	cfgPath := flag.String("config", envOr("ORBITALE_CONFIG", "/data/orbitale.yaml"), "path to orbitale.yaml")
	showVersion := flag.Bool("version", false, "print version and exit")
	flag.Parse()
	if *showVersion {
		os.Stdout.WriteString(version + "\n")
		return
	}

	level := slog.LevelInfo
	if os.Getenv("ORBITALE_DEBUG") != "" {
		level = slog.LevelDebug
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level}))

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		log.Error("invalid configuration", "err", err)
		os.Exit(2)
	}
	if len(cfg.Agents) == 0 {
		log.Warn("no agent tokens configured: set ORBITALE_AGENT_TOKEN or add agents to the config file")
	}
	if err := os.MkdirAll(cfg.DataDir, 0o750); err != nil {
		log.Error("cannot create data dir", "dir", cfg.DataDir, "err", err)
		os.Exit(1)
	}
	if f, err := os.CreateTemp(cfg.DataDir, ".write-check-*"); err != nil {
		log.Error("data dir is not writable; the container runs as uid 65532, so the volume must be writable by it",
			"dir", cfg.DataDir, "uid", os.Getuid(), "err", err)
		os.Exit(1)
	} else {
		f.Close()
		os.Remove(f.Name())
	}
	st, err := store.Open(filepath.Join(cfg.DataDir, "orbitale.db"))
	if err != nil {
		log.Error("cannot open database", "err", err)
		os.Exit(1)
	}
	defer st.Close()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	srv := server.New(cfg, st, web.FS(), log)
	if err := srv.Prime(ctx); err != nil {
		log.Error("cannot load hosts", "err", err)
		os.Exit(1)
	}
	go srv.RunMaintenance(ctx, 5*time.Minute)

	httpSrv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		httpSrv.Shutdown(shutdown)
	}()

	log.Info("orbitale listening", "addr", cfg.Listen, "version", version, "data", cfg.DataDir, "agents", len(cfg.Agents))
	if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Error("server failed", "err", err)
		os.Exit(1)
	}
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
