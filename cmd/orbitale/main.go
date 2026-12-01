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
	"strings"
	"syscall"
	"time"

	"github.com/XAER/orbitale/internal/auth"
	"github.com/XAER/orbitale/internal/config"
	_ "github.com/XAER/orbitale/internal/integrations/adguard"       // registers AdGuard Home
	_ "github.com/XAER/orbitale/internal/integrations/arr"           // registers Sonarr, Radarr, Lidarr
	_ "github.com/XAER/orbitale/internal/integrations/caddy"         // registers Caddy
	_ "github.com/XAER/orbitale/internal/integrations/docker"        // registers Docker
	_ "github.com/XAER/orbitale/internal/integrations/forgejo"       // registers Forgejo and Gitea
	_ "github.com/XAER/orbitale/internal/integrations/homeassistant" // registers Home Assistant
	_ "github.com/XAER/orbitale/internal/integrations/immich"        // registers Immich
	_ "github.com/XAER/orbitale/internal/integrations/jellyfin"      // registers Jellyfin (and Emby)
	_ "github.com/XAER/orbitale/internal/integrations/jsonapi"       // registers the generic JSON API
	_ "github.com/XAER/orbitale/internal/integrations/npm"           // registers Nginx Proxy Manager
	_ "github.com/XAER/orbitale/internal/integrations/pihole"        // registers Pi-hole v6
	_ "github.com/XAER/orbitale/internal/integrations/plex"          // registers Plex
	_ "github.com/XAER/orbitale/internal/integrations/portainer"     // registers Portainer
	_ "github.com/XAER/orbitale/internal/integrations/proxmox"       // registers Proxmox VE
	_ "github.com/XAER/orbitale/internal/integrations/qbittorrent"   // registers qBittorrent
	_ "github.com/XAER/orbitale/internal/integrations/speedtest"     // registers Speedtest Tracker
	_ "github.com/XAER/orbitale/internal/integrations/synology"      // registers Synology DSM
	_ "github.com/XAER/orbitale/internal/integrations/tailscale"     // registers Tailscale
	_ "github.com/XAER/orbitale/internal/integrations/traefik"       // registers Traefik
	_ "github.com/XAER/orbitale/internal/integrations/transmission"  // registers Transmission
	_ "github.com/XAER/orbitale/internal/integrations/truenas"       // registers TrueNAS
	_ "github.com/XAER/orbitale/internal/integrations/unraid"        // registers Unraid
	_ "github.com/XAER/orbitale/internal/integrations/uptimekuma"    // registers Uptime Kuma
	"github.com/XAER/orbitale/internal/secrets"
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
		log.Info("no agent tokens configured: the agent endpoint is off, integrations work as usual (set ORBITALE_AGENT_TOKEN to enable it)")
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
	srv.Version = strings.TrimPrefix(version, "v")
	if err := srv.Prime(ctx); err != nil {
		log.Error("cannot load hosts", "err", err)
		os.Exit(1)
	}
	box, created, err := secrets.Load(os.Getenv("ORBITALE_SECRET_KEY"), cfg.DataDir)
	if err != nil {
		log.Error("cannot load the secret key", "err", err)
		os.Exit(1)
	}
	if created {
		log.Info("generated a new secret key for stored credentials", "file", filepath.Join(cfg.DataDir, "secret.key"))
	}
	admin, err := auth.New(ctx, st)
	if err != nil {
		log.Error("cannot load admin settings", "err", err)
		os.Exit(1)
	}
	if code := admin.SetupCode(); code != "" {
		log.Warn("no admin password yet: open Integrations in the UI and enter this one-time setup code", "setup_code", code)
	}
	if err := srv.EnableAdmin(ctx, admin, box); err != nil {
		log.Error("cannot start integrations", "err", err)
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
