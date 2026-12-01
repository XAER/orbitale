// Command orbitale-agent collects host metrics and pushes them to an
// Orbitale server.
//
// Configuration is by environment variables (flags override them):
//
//	ORBITALE_SERVER    server base URL, e.g. http://192.168.1.67:8080 (required)
//	ORBITALE_TOKEN     agent token configured on the server (required)
//	ORBITALE_INTERVAL  collection interval, default 10s
//	ORBITALE_HOSTNAME  name shown in the dashboard, default the OS hostname
//	ORBITALE_DOCKER_SOCKET  Docker socket to count containers, default /var/run/docker.sock
//	ORBITALE_TOP_PROCESSES  busiest processes reported each round, default 8, 0 to disable
//
// When running in a container, mount the host's /proc, /sys and / read-only
// and set HOST_PROC=/host/proc, HOST_SYS=/host/sys, HOST_ROOT=/host/root.
package main

import (
	"context"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/XAER/orbitale/internal/agent"
	"github.com/XAER/orbitale/internal/metrics"
)

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func main() {
	server := flag.String("server", env("ORBITALE_SERVER", ""), "server base URL")
	token := flag.String("token", env("ORBITALE_TOKEN", ""), "agent token")
	interval := flag.Duration("interval", mustDuration(env("ORBITALE_INTERVAL", "10s")), "collection interval")
	hostname := flag.String("hostname", env("ORBITALE_HOSTNAME", ""), "override hostname")
	dockerSock := flag.String("docker-socket", env("ORBITALE_DOCKER_SOCKET", "/var/run/docker.sock"), "Docker socket, empty to disable")
	topProcs := flag.Int("top-processes", mustInt(env("ORBITALE_TOP_PROCESSES", "8")), "busiest processes to report, 0 to disable")
	version := flag.Bool("version", false, "print version and exit")
	flag.Parse()

	if *version {
		os.Stdout.WriteString(agent.Version + "\n")
		return
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if *server == "" || *token == "" {
		log.Error("ORBITALE_SERVER and ORBITALE_TOKEN are required")
		os.Exit(2)
	}
	if *interval < time.Second {
		log.Error("interval must be at least 1s")
		os.Exit(2)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	col := &agent.Collector{Hostname: *hostname, DockerSocket: *dockerSock, TopProcesses: max(*topProcs, 0)}
	push := &agent.Pusher{
		URL:     *server,
		Token:   *token,
		MaxKeep: int(time.Hour / *interval), // one hour of backlog
		Client:  &http.Client{},
		Log:     log,
	}
	info := col.HostInfo(ctx)
	log.Info("orbitale-agent started", "version", agent.Version, "host", info.Hostname, "server", *server, "interval", *interval)

	col.Collect(ctx) // prime CPU, disk and network rates
	tick := time.NewTicker(*interval)
	defer tick.Stop()
	failing := false
	for {
		select {
		case <-ctx.Done():
			log.Info("stopping")
			return
		case now := <-tick.C:
			b := metrics.Batch{Host: info, Timestamp: now.Unix(), Samples: col.Collect(ctx)}
			if err := push.Push(ctx, b); err != nil {
				if !failing {
					log.Warn("push failed, keeping data until the server is back", "err", err)
				}
				failing = true
				continue
			}
			if failing {
				log.Info("server reachable again, backlog flushed")
				failing = false
			}
		}
	}
}

func mustDuration(s string) time.Duration {
	d, err := time.ParseDuration(s)
	if err != nil {
		return 10 * time.Second
	}
	return d
}

func mustInt(s string) int {
	n, err := strconv.Atoi(s)
	if err != nil {
		return 8
	}
	return n
}
