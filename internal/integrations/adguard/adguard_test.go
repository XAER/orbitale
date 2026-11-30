package adguard

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/XAER/orbitale/internal/integrations"
)

func TestAdGuard(t *testing.T) {
	hourly := make([]float64, 48)
	blocked := make([]float64, 48)
	for i := range hourly {
		hourly[i] = 100
		blocked[i] = 10
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, p, _ := r.BasicAuth(); u != "admin" || p != "pw" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/control/status":
			json.NewEncoder(w).Encode(map[string]any{"version": "v0.107.52", "protection_enabled": true, "running": true})
		case "/control/stats":
			json.NewEncoder(w).Encode(map[string]any{
				"time_units": "hours", "num_dns_queries": 4800, "num_blocked_filtering": 480, "avg_processing_time": 0.0123,
				"top_blocked_domains": []map[string]any{{"ads.example": 5}, {"track.example": 50}},
				"top_queried_domains": []map[string]any{{"github.com": 300}},
				"top_clients":         []map[string]any{{"192.168.1.10": 900}},
				"dns_queries":         hourly, "blocked_filtering": blocked,
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	inst, err := New("ag", integrations.Settings{"url": srv.URL, "username": "admin", "password": "pw"})
	if err != nil {
		t.Fatal(err)
	}
	tr, err := inst.Test(context.Background())
	if err != nil || tr.Summary != "AdGuard Home v0.107.52" || tr.Counts["queries"] != 2400 {
		t.Fatalf("test: %+v %v", tr, err)
	}
	res, err := inst.Poll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	d := res.DNS
	if d == nil || d.Queries != 2400 || d.Blocked != 240 || len(d.HourlyQueries) != 24 || d.PeriodHours != 48 || !d.Protection {
		t.Fatalf("dns: %+v", d)
	}
	if d.AvgMs < 12.2 || d.AvgMs > 12.4 {
		t.Errorf("avg ms: %v", d.AvgMs)
	}
	if len(d.TopBlocked) != 2 || d.TopBlocked[0].Name != "track.example" {
		t.Errorf("top blocked sorted: %+v", d.TopBlocked)
	}
	if d.TopClients[0].Name != "192.168.1.10" || d.TopClients[0].Count != 900 {
		t.Errorf("clients: %+v", d.TopClients)
	}

	bad, _ := New("ag", integrations.Settings{"url": srv.URL, "username": "admin", "password": "nope"})
	if _, err := bad.Poll(context.Background()); err == nil || !strings.Contains(err.Error(), "username or password") {
		t.Errorf("bad password: %v", err)
	}
}
