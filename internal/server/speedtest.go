package server

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/XAER/orbitale/internal/integrations"
)

// speedtestTTL is how long a history read is reused: tests run at most every
// few minutes, and the Network page refreshes far more often than that.
const speedtestTTL = time.Minute

type speedtestCache struct {
	mu      sync.Mutex
	entries map[string]speedtestEntry
}

type speedtestEntry struct {
	at   time.Time
	resp speedtestResponse
}

type speedtestResponse struct {
	Instance string `json:"instance"`
	From     int64  `json:"from"`
	To       int64  `json:"to"`
	// Unsupported is true when the service cannot list past results.
	Unsupported bool                          `json:"unsupported,omitempty"`
	Points      []integrations.SpeedtestPoint `json:"points"`
}

// handleSpeedtest returns the speed tests of one instance over a range
// (range=7d or from/to), read from the service itself and cached briefly.
func (s *Server) handleSpeedtest(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	inst, ok := s.mgr.Instance(id)
	reader, isReader := inst.(integrations.SpeedtestHistory)
	if !ok || !isReader {
		httpError(w, http.StatusNotFound, "no running speed test integration "+id)
		return
	}
	from, to, err := s.parseRange(r)
	if err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	key := id + "|" + r.URL.RawQuery
	now := s.now()
	s.speedtests.mu.Lock()
	if s.speedtests.entries == nil {
		s.speedtests.entries = map[string]speedtestEntry{}
	}
	e, hit := s.speedtests.entries[key]
	s.speedtests.mu.Unlock()
	if hit && now.Sub(e.at) < speedtestTTL {
		writeJSON(w, e.resp)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	points, err := reader.SpeedtestHistory(ctx, time.Unix(from, 0), time.Unix(to, 0))
	resp := speedtestResponse{Instance: id, From: from, To: to, Points: points}
	switch {
	case errors.Is(err, integrations.ErrNoHistory):
		resp.Unsupported = true
	case err != nil:
		httpError(w, http.StatusBadGateway, err.Error())
		return
	}
	if resp.Points == nil {
		resp.Points = []integrations.SpeedtestPoint{}
	}
	s.speedtests.mu.Lock()
	for k, old := range s.speedtests.entries {
		if now.Sub(old.at) >= speedtestTTL {
			delete(s.speedtests.entries, k)
		}
	}
	s.speedtests.entries[key] = speedtestEntry{at: now, resp: resp}
	s.speedtests.mu.Unlock()
	writeJSON(w, resp)
}
