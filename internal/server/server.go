// Package server exposes the HTTP API, the SSE stream and the embedded UI.
package server

import (
	"compress/gzip"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/XAER/orbitale/internal/auth"
	"github.com/XAER/orbitale/internal/config"
	"github.com/XAER/orbitale/internal/icons"
	"github.com/XAER/orbitale/internal/integrations"
	"github.com/XAER/orbitale/internal/metrics"
	"github.com/XAER/orbitale/internal/secrets"
	"github.com/XAER/orbitale/internal/store"
)

const (
	maxIngestBytes   = 4 << 20 // after decompression
	maxSamplesPerReq = 10_000
	maxQueryRange    = 400 * 24 * time.Hour
)

// Server wires the store, live state and hub to HTTP.
type Server struct {
	cfg   config.Config
	store *store.Store
	live  *Live
	hub   *Hub
	ui    fs.FS
	log   *slog.Logger
	now   func() time.Time

	// Set by EnableAdmin; nil in agent-only setups and most tests.
	auth *auth.Auth
	box  *secrets.Box
	mgr  *integrations.Manager

	speedtests speedtestCache
	state      *liveState
	runCtx     context.Context
	icons      *icons.Fetcher

	typeIconCache typeIcons

	// Version is the build's version, e.g. "0.1.0" or "0.1.0-3-gabc1234".
	Version string

	weather *weatherService
}

// New builds a server. ui may be nil when the UI is not embedded.
func New(cfg config.Config, st *store.Store, ui fs.FS, log *slog.Logger) *Server {
	weather := newWeatherService()
	if cfg.Weather.ForecastURL != "" {
		weather.forecastURL = cfg.Weather.ForecastURL
	}
	if cfg.Weather.GeocodingURL != "" {
		weather.geocodeURL = cfg.Weather.GeocodingURL
	}
	return &Server{cfg: cfg, store: st, live: NewLive(), hub: NewHub(), ui: ui, log: log, now: time.Now,
		state: newLiveState(), runCtx: context.Background(), icons: icons.New(), weather: weather}
}

// Prime loads known hosts from the database into the live state.
func (s *Server) Prime(ctx context.Context) error {
	hosts, err := s.store.Hosts(ctx)
	if err != nil {
		return err
	}
	for _, h := range hosts {
		s.live.Seed(h.Name, h.Info, h.LastSeen)
	}
	return nil
}

// Handler returns the root HTTP handler.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		io.WriteString(w, "ok\n")
	})
	mux.HandleFunc("POST /api/v1/ingest", s.handleIngest)
	mux.HandleFunc("GET /api/v1/hosts", s.handleHosts)
	mux.HandleFunc("DELETE /api/v1/hosts/{name}", s.admin(s.handleHostDelete))
	mux.HandleFunc("GET /api/v1/series", s.handleSeries)
	mux.HandleFunc("GET /api/v1/stream", s.handleStream)
	mux.HandleFunc("GET /api/v1/guests", s.handleGuests)
	mux.HandleFunc("GET /api/v1/monitors", s.handleMonitors)
	mux.HandleFunc("GET /api/v1/containers", s.handleContainers)
	mux.HandleFunc("GET /api/v1/dns", s.handleDNS)
	mux.HandleFunc("GET /api/v1/media", s.handleMedia)
	mux.HandleFunc("GET /api/v1/proxies", s.handleProxies)
	mux.HandleFunc("GET /api/v1/tailnets", s.handleTailnets)
	mux.HandleFunc("GET /api/v1/photos", s.handlePhotos)
	mux.HandleFunc("GET /api/v1/values", s.handleValues)
	mux.HandleFunc("GET /api/v1/storage", s.handleStorage)
	mux.HandleFunc("GET /api/v1/speedtest/{id}", s.handleSpeedtest)

	mux.HandleFunc("GET /api/v1/version", s.handleVersion)
	mux.HandleFunc("GET /api/v1/auth", s.handleAuthStatus)
	mux.HandleFunc("POST /api/v1/auth/setup", s.publicAuth(s.handleSetup))
	mux.HandleFunc("POST /api/v1/auth/login", s.publicAuth(s.handleLogin))
	mux.HandleFunc("POST /api/v1/auth/logout", s.publicAuth(s.handleLogout))
	mux.HandleFunc("POST /api/v1/auth/password", s.admin(s.handlePassword))

	mux.HandleFunc("GET /api/v1/links", s.handleLinks)
	mux.HandleFunc("GET /api/v1/links/{id}/icon", s.handleLinkIcon)
	mux.HandleFunc("POST /api/v1/links", s.admin(s.handleLinkSave))
	mux.HandleFunc("PUT /api/v1/links/order", s.admin(s.handleLinkOrder))
	mux.HandleFunc("PUT /api/v1/links/{id}", s.admin(s.handleLinkSave))
	mux.HandleFunc("DELETE /api/v1/links/{id}", s.admin(s.handleLinkDelete))

	mux.HandleFunc("GET /api/v1/widgets", s.handleWidgets)
	mux.HandleFunc("PUT /api/v1/widgets", s.admin(s.handleWidgetsSave))
	mux.HandleFunc("GET /api/v1/widgets/{id}/weather", s.handleWeather)
	mux.HandleFunc("GET /api/v1/geocode", s.admin(s.handleGeocode))

	mux.HandleFunc("GET /api/v1/settings/cas", s.admin(s.handleCAs))
	mux.HandleFunc("POST /api/v1/settings/cas", s.admin(s.handleCAAdd))
	mux.HandleFunc("DELETE /api/v1/settings/cas/{id}", s.admin(s.handleCADelete))

	mux.HandleFunc("GET /api/v1/appearance", s.handleAppearance)
	mux.HandleFunc("PUT /api/v1/appearance", s.admin(s.handleAppearanceSave))

	mux.HandleFunc("GET /api/v1/integrations/types", s.admin(s.handleIntegrationTypes))
	mux.HandleFunc("GET /api/v1/integrations/types/{type}/icon", s.admin(s.handleIntegrationTypeIcon))
	mux.HandleFunc("GET /api/v1/icons/{name}", s.handleAppIcon)
	mux.HandleFunc("GET /api/v1/integrations", s.admin(s.handleIntegrations))
	mux.HandleFunc("POST /api/v1/integrations/test", s.admin(s.handleIntegrationTest))
	mux.HandleFunc("POST /api/v1/integrations", s.admin(s.handleIntegrationSave))
	mux.HandleFunc("PUT /api/v1/integrations/{id}", s.admin(s.handleIntegrationSave))
	mux.HandleFunc("DELETE /api/v1/integrations/{id}", s.admin(s.handleIntegrationDelete))
	mux.Handle("/", s.uiHandler())
	return securityHeaders(mux)
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("X-Frame-Options", "SAMEORIGIN")
		next.ServeHTTP(w, r)
	})
}

// agentFor returns the agent whose token matches the request, comparing in
// constant time.
func (s *Server) agentFor(r *http.Request) (config.Agent, bool) {
	tok, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || tok == "" {
		return config.Agent{}, false
	}
	for _, a := range s.cfg.Agents {
		if subtle.ConstantTimeCompare([]byte(a.Token), []byte(tok)) == 1 {
			return a, true
		}
	}
	return config.Agent{}, false
}

func (s *Server) handleIngest(w http.ResponseWriter, r *http.Request) {
	agent, ok := s.agentFor(r)
	if !ok {
		httpError(w, http.StatusUnauthorized, "invalid or missing agent token")
		return
	}
	var body io.Reader = r.Body
	if r.Header.Get("Content-Encoding") == "gzip" {
		gz, err := gzip.NewReader(r.Body)
		if err != nil {
			httpError(w, http.StatusBadRequest, "bad gzip body")
			return
		}
		defer gz.Close()
		body = gz
	}
	var batches []metrics.Batch
	dec := json.NewDecoder(io.LimitReader(body, maxIngestBytes))
	if err := dec.Decode(&batches); err != nil {
		httpError(w, http.StatusBadRequest, "body must be a JSON array of batches: "+err.Error())
		return
	}
	total := 0
	for _, b := range batches {
		total += len(b.Samples)
	}
	if total > maxSamplesPerReq {
		httpError(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("too many samples (%d > %d)", total, maxSamplesPerReq))
		return
	}

	now := s.now().Unix()
	for _, b := range batches {
		host := b.Host.Hostname
		if host == "" {
			host = agent.Name
		}
		// Trust the agent clock unless it is clearly wrong.
		if b.Timestamp <= 0 || b.Timestamp > now+300 {
			b.Timestamp = now
		}
		if err := s.store.Insert(r.Context(), host, b.Host, b.Timestamp, b.Samples); err != nil {
			s.log.Error("ingest insert failed", "host", host, "err", err)
			httpError(w, http.StatusInternalServerError, "could not store samples")
			return
		}
		snap := s.live.Apply(host, b, 0)
		if data, err := json.Marshal(snap); err == nil {
			s.hub.Publish(Event{Name: "host", Data: data})
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleHosts(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, s.snapshot())
}

// parseRange reads either range=24h or from/to (unix seconds).
func (s *Server) parseRange(r *http.Request) (from, to int64, err error) {
	q := r.URL.Query()
	to = s.now().Unix()
	if v := q.Get("to"); v != "" {
		if to, err = strconv.ParseInt(v, 10, 64); err != nil {
			return 0, 0, errors.New("to must be unix seconds")
		}
	}
	switch {
	case q.Get("from") != "":
		if from, err = strconv.ParseInt(q.Get("from"), 10, 64); err != nil {
			return 0, 0, errors.New("from must be unix seconds")
		}
	default:
		span := time.Hour
		if v := q.Get("range"); v != "" {
			if span, err = parseSpan(v); err != nil {
				return 0, 0, err
			}
		}
		from = to - int64(span.Seconds())
	}
	if from >= to {
		return 0, 0, errors.New("from must be before to")
	}
	if time.Duration(to-from)*time.Second > maxQueryRange {
		return 0, 0, errors.New("range too large")
	}
	return from, to, nil
}

// parseSpan accepts Go durations plus a "d" suffix for days (7d, 30d).
func parseSpan(v string) (time.Duration, error) {
	if n, ok := strings.CutSuffix(v, "d"); ok {
		days, err := strconv.Atoi(n)
		if err != nil || days <= 0 {
			return 0, fmt.Errorf("bad range %q", v)
		}
		return time.Duration(days) * 24 * time.Hour, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("bad range %q", v)
	}
	return d, nil
}

func (s *Server) handleSeries(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	metric := q.Get("metric")
	if metric == "" {
		httpError(w, http.StatusBadRequest, "metric is required")
		return
	}
	from, to, err := s.parseRange(r)
	if err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	match := map[string]string{}
	for k, vs := range q {
		if lk, ok := strings.CutPrefix(k, "label."); ok && len(vs) > 0 {
			match[lk] = vs[0]
		}
	}
	res := store.Resolution(q.Get("resolution"))
	if res == "" {
		res = store.PickResolution(time.Duration(to-from) * time.Second)
	}

	hosts := q["host"]
	if len(hosts) == 0 {
		for _, h := range s.live.Snapshot() {
			hosts = append(hosts, h.Name)
		}
	}
	out := []store.Series{}
	for _, h := range hosts {
		ss, err := s.store.Query(r.Context(), h, metric, match, from, to, res)
		if err != nil {
			s.log.Error("series query failed", "err", err)
			httpError(w, http.StatusInternalServerError, "query failed")
			return
		}
		out = append(out, ss...)
	}
	writeJSON(w, map[string]any{"from": from, "to": to, "resolution": res, "series": out})
}

func (s *Server) handleStream(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		httpError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")

	events, unsubscribe := s.hub.Subscribe()
	defer unsubscribe()

	snap, _ := json.Marshal(s.snapshot())
	writeEvent(w, Event{Name: "snapshot", Data: snap})
	flusher.Flush()

	ping := time.NewTicker(15 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case ev, ok := <-events:
			if !ok {
				return
			}
			writeEvent(w, ev)
			flusher.Flush()
		case <-ping.C:
			// Comment line keeps proxies from closing an idle stream.
			io.WriteString(w, ": ping\n\n")
			flusher.Flush()
		}
	}
}

func writeEvent(w io.Writer, ev Event) {
	fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Name, ev.Data)
}

func (s *Server) uiHandler() http.Handler {
	if s.ui == nil {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			io.WriteString(w, "Orbitale API is running. The UI was not embedded in this build.\n")
		})
	}
	files := http.FileServerFS(s.ui)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(r.URL.Path, "/")
		if p != "" {
			if _, err := fs.Stat(s.ui, p); err == nil {
				if strings.HasPrefix(p, "assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				files.ServeHTTP(w, r)
				return
			}
			if strings.HasPrefix(p, "api/") {
				httpError(w, http.StatusNotFound, "not found")
				return
			}
		}
		// SPA fallback: client-side routes get index.html.
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFileFS(w, r, s.ui, "index.html")
	})
}

// RunMaintenance rolls up and prunes data every interval until ctx ends.
func (s *Server) RunMaintenance(ctx context.Context, every time.Duration) {
	ret := store.Retention{Raw: s.cfg.Retention.Raw, Minute: s.cfg.Retention.Minute, Hour: s.cfg.Retention.Hour}
	run := func() {
		start := time.Now()
		if err := s.store.Rollup(ctx, s.now(), ret); err != nil && ctx.Err() == nil {
			s.log.Error("rollup failed", "err", err)
			return
		}
		s.log.Debug("rollup done", "took", time.Since(start))
	}
	run()
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			run()
		}
	}
}

func writeJSON(w http.ResponseWriter, v any) { writeJSONStatus(w, http.StatusOK, v) }

func writeJSONStatus(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func httpError(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

// handleHostDelete forgets a host that stopped reporting, with its history.
// Online hosts are refused: they would come back with the next push.
func (s *Server) handleHostDelete(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	for _, h := range s.live.Snapshot() {
		if h.Name == name && h.Online {
			httpError(w, http.StatusConflict, "the host is online: stop its agent or integration first")
			return
		}
	}
	if err := s.store.DeleteHost(r.Context(), name); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httpError(w, http.StatusNotFound, "host not found")
			return
		}
		s.log.Error("delete host", "host", name, "err", err)
		httpError(w, http.StatusInternalServerError, "could not delete")
		return
	}
	s.live.Forget(name)
	if data, err := json.Marshal(map[string]string{"name": name}); err == nil {
		s.hub.Publish(Event{Name: "hostRemoved", Data: data})
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleVersion(w http.ResponseWriter, _ *http.Request) {
	v := s.Version
	if v == "" {
		v = "dev"
	}
	writeJSON(w, map[string]string{"version": v})
}
