package qbittorrent

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/XAER/orbitale/internal/integrations"
)

type fakeQB struct {
	mu     sync.Mutex
	logins int
	valid  map[string]bool
	open   bool // no login needed
}

func (f *fakeQB) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.URL.Path == "/api/v2/auth/login" {
		if !strings.HasPrefix(r.Header.Get("Referer"), "http://"+r.Host) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		r.ParseForm()
		if r.PostForm.Get("username") != "admin" || r.PostForm.Get("password") != "pw" {
			w.Write([]byte("Fails."))
			return
		}
		f.logins++
		sid := "sid" + string(rune('0'+f.logins))
		f.valid[sid] = true
		http.SetCookie(w, &http.Cookie{Name: "SID", Value: sid, Path: "/"})
		w.Write([]byte("Ok."))
		return
	}
	if c, err := r.Cookie("SID"); !f.open && (err != nil || !f.valid[c.Value]) {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	enc := json.NewEncoder(w)
	switch r.URL.Path {
	case "/api/v2/app/version":
		w.Write([]byte("v5.0.2"))
	case "/api/v2/transfer/info":
		enc.Encode(map[string]any{"dl_info_speed": 5_000_000, "up_info_speed": 800_000})
	case "/api/v2/torrents/info":
		enc.Encode([]map[string]any{
			{"name": "debian.iso", "state": "downloading", "progress": 0.4, "dlspeed": 5_000_000, "upspeed": 0, "eta": 120, "size": 4e9},
			{"name": "arch.iso", "state": "uploading", "progress": 1, "dlspeed": 0, "upspeed": 800_000, "eta": 8640000, "size": 1e9},
			{"name": "old.iso", "state": "stoppedUP", "progress": 1, "size": 1e9},
			{"name": "broken", "state": "missingFiles", "progress": 0.2, "size": 1e9},
			{"name": "slow", "state": "stalledDL", "progress": 0.1, "size": 1e9},
		})
	default:
		http.NotFound(w, r)
	}
}

func TestQBittorrent(t *testing.T) {
	fake := &fakeQB{valid: map[string]bool{}}
	srv := httptest.NewServer(fake)
	defer srv.Close()
	inst, err := New("qb", integrations.Settings{"url": srv.URL, "username": "admin", "password": "pw"})
	if err != nil {
		t.Fatal(err)
	}
	tr, err := inst.Test(context.Background())
	if err != nil || tr.Summary != "qBittorrent v5.0.2" || tr.Counts["torrents"] != 5 {
		t.Fatalf("test: %+v %v", tr, err)
	}
	res, err := inst.Poll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	m := res.Media
	tt := m.Transfer
	if m.Version != "5.0.2" || tt.DownBps != 5_000_000 || tt.Total != 5 || tt.Downloading != 2 || tt.Seeding != 1 || tt.Paused != 1 || tt.Errored != 1 {
		t.Fatalf("transfer: %+v", tt)
	}
	names := []string{}
	for _, x := range m.Torrents {
		names = append(names, x.Name+":"+x.State)
	}
	if strings.Join(names, ",") != "broken:error,debian.iso:downloading,arch.iso:seeding,slow:stalled" {
		t.Errorf("active torrents: %v", names)
	}
	if m.Torrents[2].ETA != 0 {
		t.Errorf("infinite eta must be 0: %d", m.Torrents[2].ETA)
	}
	// Expired session: one new login, then data again.
	fake.mu.Lock()
	fake.valid = map[string]bool{}
	fake.mu.Unlock()
	if _, err := inst.Poll(context.Background()); err != nil || fake.logins != 2 {
		t.Errorf("relogin: %v, logins %d", err, fake.logins)
	}
	bad, _ := New("qb", integrations.Settings{"url": srv.URL, "username": "admin", "password": "no"})
	var fe *integrations.FieldError
	if _, err := bad.Poll(context.Background()); !errors.As(err, &fe) || fe.Field != "password" {
		t.Errorf("bad password: %v", err)
	}
	anon, _ := New("qb", integrations.Settings{"url": srv.URL})
	if _, err := anon.Poll(context.Background()); !errors.As(err, &fe) || fe.Field != "username" {
		t.Errorf("login needed: %v", err)
	}
	fake.open = true
	if _, err := anon.Poll(context.Background()); err != nil {
		t.Errorf("whitelisted client: %v", err)
	}
}
