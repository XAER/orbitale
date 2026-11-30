package pihole

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/XAER/orbitale/internal/integrations"
)

// fakePihole mimics the parts of the Pi-hole v6 API that Orbitale reads.
type fakePihole struct {
	mu       sync.Mutex
	password string // "" means no password
	sessions map[string]bool
	logins   int
	logouts  int
	now      time.Time
}

func (f *fakePihole) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	enc := json.NewEncoder(w)
	if r.URL.Path == "/api/auth" {
		switch r.Method {
		case http.MethodPost:
			var in struct{ Password string }
			json.NewDecoder(r.Body).Decode(&in)
			if f.password == "" {
				enc.Encode(map[string]any{"session": map[string]any{"valid": true, "totp": false, "sid": nil}})
				return
			}
			if in.Password != f.password {
				w.WriteHeader(http.StatusUnauthorized)
				enc.Encode(map[string]any{"session": map[string]any{"valid": false, "sid": nil, "message": "password incorrect"}})
				return
			}
			f.logins++
			sid := "sid-" + string(rune('a'+f.logins))
			f.sessions[sid] = true
			enc.Encode(map[string]any{"session": map[string]any{"valid": true, "totp": false, "sid": sid, "validity": 1800}})
		case http.MethodDelete:
			delete(f.sessions, r.Header.Get("X-FTL-SID"))
			f.logouts++
			w.WriteHeader(http.StatusNoContent)
		}
		return
	}
	if f.password != "" && !f.sessions[r.Header.Get("X-FTL-SID")] {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	switch r.URL.Path {
	case "/api/stats/summary":
		enc.Encode(map[string]any{"queries": map[string]any{"total": 5000, "blocked": 750, "percent_blocked": 15}})
	case "/api/dns/blocking":
		enc.Encode(map[string]any{"blocking": "enabled", "timer": nil})
	case "/api/info/version":
		enc.Encode(map[string]any{"version": map[string]any{"core": map[string]any{"local": map[string]any{"version": "v6.1"}}}})
	case "/api/history":
		var h []map[string]any
		// 10-minute buckets over the last 24 hours plus one too old to count.
		start := f.now.Add(-24 * time.Hour).Truncate(10 * time.Minute)
		for ts := start; !ts.After(f.now); ts = ts.Add(10 * time.Minute) {
			h = append(h, map[string]any{"timestamp": ts.Unix(), "total": 10, "blocked": 2})
		}
		enc.Encode(map[string]any{"history": h})
	case "/api/stats/top_domains":
		if r.URL.Query().Get("blocked") == "true" {
			enc.Encode(map[string]any{"domains": []map[string]any{{"domain": "ads.example", "count": 5}, {"domain": "track.example", "count": 50}}})
			return
		}
		enc.Encode(map[string]any{"domains": []map[string]any{{"domain": "github.com", "count": 300}}})
	case "/api/stats/top_clients":
		enc.Encode(map[string]any{"clients": []map[string]any{{"ip": "192.168.1.10", "name": "laptop.lan", "count": 900}, {"ip": "192.168.1.11", "name": "", "count": 20}}})
	case "/api/stats/upstreams":
		enc.Encode(map[string]any{"upstreams": []map[string]any{
			{"ip": "blocklist", "count": 750, "statistics": map[string]any{"response": 0}},
			{"ip": "cache", "count": 2250, "statistics": map[string]any{"response": 0}},
			{"ip": "1.1.1.1", "count": 2000, "statistics": map[string]any{"response": 0.025}},
		}})
	default:
		http.NotFound(w, r)
	}
}

func newFake(password string) *fakePihole {
	return &fakePihole{password: password, sessions: map[string]bool{}, now: time.Date(2026, 11, 30, 15, 37, 0, 0, time.UTC)}
}

func TestPihole(t *testing.T) {
	fake := newFake("app-pw")
	srv := httptest.NewServer(fake)
	defer srv.Close()

	inst, err := New("ph", integrations.Settings{"url": srv.URL, "password": "app-pw"})
	if err != nil {
		t.Fatal(err)
	}
	inst.(*Client).now = func() time.Time { return fake.now }

	tr, err := inst.Test(context.Background())
	if err != nil || tr.Summary != "Pi-hole v6.1" || tr.Counts["queries"] != 5000 {
		t.Fatalf("test: %+v %v", tr, err)
	}
	if fake.logouts != 1 || len(fake.sessions) != 0 {
		t.Errorf("a test must free its session: logouts %d, open %d", fake.logouts, len(fake.sessions))
	}

	res, err := inst.Poll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	d := res.DNS
	if d == nil || d.Source != Type || d.Queries != 5000 || d.Blocked != 750 || !d.Protection || d.Version != "v6.1" || d.PeriodHours != 24 {
		t.Fatalf("dns: %+v", d)
	}
	if len(d.HourlyQueries) != 24 || d.HourlyQueries[23] != 40 || d.HourlyQueries[1] != 60 || d.HourlyBlocked[1] != 12 {
		t.Errorf("hourly: %v / %v", d.HourlyQueries, d.HourlyBlocked)
	}
	if d.AvgMs < 9.9 || d.AvgMs > 10.1 {
		t.Errorf("avg ms: %v", d.AvgMs)
	}
	if len(d.TopBlocked) != 2 || d.TopBlocked[0].Name != "track.example" {
		t.Errorf("top blocked sorted: %+v", d.TopBlocked)
	}
	if d.TopClients[0].Name != "laptop.lan" || d.TopClients[1].Name != "192.168.1.11" {
		t.Errorf("clients: %+v", d.TopClients)
	}

	// The session is reused between polls, and renewed when it expires.
	if _, err := inst.Poll(context.Background()); err != nil {
		t.Fatal(err)
	}
	if fake.logins != 2 {
		t.Errorf("polls should share a session, logins: %d", fake.logins)
	}
	fake.mu.Lock()
	fake.sessions = map[string]bool{}
	fake.mu.Unlock()
	if _, err := inst.Poll(context.Background()); err != nil || fake.logins != 3 {
		t.Errorf("expired session: %v, logins %d", err, fake.logins)
	}

	bad, _ := New("ph", integrations.Settings{"url": srv.URL, "password": "nope"})
	_, err = bad.Poll(context.Background())
	var fe *integrations.FieldError
	if err == nil || !strings.Contains(err.Error(), "app password") || !errors.As(err, &fe) || fe.Field != "password" {
		t.Errorf("bad password: %v", err)
	}
}

func TestPiholeWithoutPassword(t *testing.T) {
	srv := httptest.NewServer(newFake(""))
	defer srv.Close()
	inst, _ := New("ph", integrations.Settings{"url": srv.URL})
	if _, err := inst.Poll(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestPiholeV5(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	inst, _ := New("ph", integrations.Settings{"url": srv.URL, "password": "x"})
	if _, err := inst.Poll(context.Background()); err == nil || !strings.Contains(err.Error(), "v6") {
		t.Errorf("v5: %v", err)
	}
}
