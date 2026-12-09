package server

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/XAER/orbitale/internal/icons"
	"github.com/XAER/orbitale/internal/integrations"
)

// typeIconRetry is how long to wait before trying the icon CDN again after
// a round that could not finish, so an offline server does not keep asking.
const typeIconRetry = 10 * time.Minute

// typeIcons keeps the catalog's product logos. They are downloaded from
// Dashboard Icons in the background the first time the catalog asks, then
// kept in the database, so they keep working offline and a slow or blocked
// CDN never holds up a request.
type typeIcons struct {
	mu        sync.Mutex
	ok        map[string]icons.Icon // by Dashboard Icons name
	warming   bool
	lastRound time.Time
}

func typeIconKey(name string) string { return "typeicon:" + name }

// appIcons are logos of apps that share an integration type with another
// app (Radarr and Lidarr use the *arr type, whose logo is Sonarr's), so the
// Media page can show the right one.
var appIcons = []string{"radarr", "lidarr", "readarr", "prowlarr", "whisparr"}

// iconNames lists every logo the server keeps: one per integration type plus
// appIcons. Only these names are ever fetched or served.
func iconNames() []string {
	seen := map[string]bool{}
	var out []string
	for _, d := range integrations.Definitions() {
		if d.Icon != "" && !seen[d.Icon] {
			seen[d.Icon] = true
			out = append(out, d.Icon)
		}
	}
	for _, n := range appIcons {
		if !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	return out
}

// cachedTypeIcon returns the logo of a type from memory or the database.
func (s *Server) cachedTypeIcon(ctx context.Context, name string) (icons.Icon, bool) {
	c := &s.typeIconCache
	c.mu.Lock()
	ic, hit := c.ok[name]
	c.mu.Unlock()
	if hit {
		return ic, true
	}
	raw, err := s.store.GetKV(ctx, typeIconKey(name))
	if err != nil || raw == "" || json.Unmarshal([]byte(raw), &ic) != nil || len(ic.Data) == 0 {
		return icons.Icon{}, false
	}
	c.mu.Lock()
	if c.ok == nil {
		c.ok = map[string]icons.Icon{}
	}
	c.ok[name] = ic
	c.mu.Unlock()
	return ic, true
}

// warmTypeIcons downloads the missing logos one at a time. It stops after a
// few failures in a row, which means the CDN is out of reach.
func (s *Server) warmTypeIcons() {
	c := &s.typeIconCache
	c.mu.Lock()
	if c.warming || (!c.lastRound.IsZero() && s.now().Sub(c.lastRound) < typeIconRetry) {
		c.mu.Unlock()
		return
	}
	c.warming, c.lastRound = true, s.now()
	c.mu.Unlock()

	go func() {
		defer func() {
			c.mu.Lock()
			c.warming = false
			c.mu.Unlock()
		}()
		ctx := s.runCtx
		misses := 0
		for _, name := range iconNames() {
			if _, ok := s.cachedTypeIcon(ctx, name); ok {
				continue
			}
			fctx, cancel := context.WithTimeout(ctx, 8*time.Second)
			ic, err := s.icons.FromDashboardIcons(fctx, name)
			cancel()
			if err != nil {
				s.log.Debug("integration icon unavailable", "icon", name, "err", err)
				if misses++; misses >= 3 {
					return
				}
				continue
			}
			misses = 0
			if b, err := json.Marshal(ic); err == nil {
				_ = s.store.SetKV(ctx, typeIconKey(name), string(b))
			}
			c.mu.Lock()
			if c.ok == nil {
				c.ok = map[string]icons.Icon{}
			}
			c.ok[name] = ic
			c.mu.Unlock()
		}
	}()
}

// handleIntegrationTypeIcon serves a type's logo, or 404 while it is not
// downloaded yet (the UI then shows a generic glyph).
func (s *Server) handleIntegrationTypeIcon(w http.ResponseWriter, r *http.Request) {
	def, found := integrations.Lookup(r.PathValue("type"))
	if !found || def.Icon == "" {
		httpError(w, http.StatusNotFound, "no icon")
		return
	}
	s.serveKeptIcon(w, r, def.Icon)
}

// handleAppIcon serves a kept logo by name, for the dashboards: product
// logos are public, so unlike the catalog this needs no login. Names
// outside iconNames are refused, so a visitor cannot make the server fetch
// anything else.
func (s *Server) handleAppIcon(w http.ResponseWriter, r *http.Request) {
	name := strings.ToLower(r.PathValue("name"))
	if !slices.Contains(iconNames(), name) {
		httpError(w, http.StatusNotFound, "no icon")
		return
	}
	s.serveKeptIcon(w, r, name)
}

func (s *Server) serveKeptIcon(w http.ResponseWriter, r *http.Request, name string) {
	ic, ok := s.cachedTypeIcon(r.Context(), name)
	if !ok {
		s.warmTypeIcons()
		w.Header().Set("Cache-Control", "no-store")
		httpError(w, http.StatusNotFound, "icon not downloaded yet")
		return
	}
	h := w.Header()
	h.Set("Content-Type", ic.Mime)
	h.Set("Cache-Control", "private, max-age=604800")
	// SVG logos are shown in <img>, where scripts never run; this also
	// neutralises them if someone opens the URL directly.
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
	w.Write(ic.Data)
}
