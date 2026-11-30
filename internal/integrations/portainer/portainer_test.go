package portainer

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/XAER/orbitale/internal/integrations"
)

func fakePortainer(t *testing.T) *httptest.Server {
	t.Helper()
	var polls atomic.Int64
	mux := http.NewServeMux()
	auth := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("X-API-Key") != "ptr_good" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			h(w, r)
		}
	}
	js := func(w http.ResponseWriter, v any) { json.NewEncoder(w).Encode(v) }
	mux.HandleFunc("/api/system/status", auth(func(w http.ResponseWriter, r *http.Request) {
		js(w, map[string]any{"Version": "2.21.0"})
	}))
	mux.HandleFunc("/api/endpoints", auth(func(w http.ResponseWriter, r *http.Request) {
		js(w, []map[string]any{
			{"Id": 2, "Name": "forgejo", "Type": 1, "Status": 1, "Snapshots": []map[string]any{{"RunningContainerCount": 2, "StoppedContainerCount": 1}}},
			{"Id": 3, "Name": "nas", "Type": 2, "Status": 2},
			{"Id": 4, "Name": "k8s", "Type": 5, "Status": 1},
			{"Id": 5, "Name": "broken", "Type": 2, "Status": 1},
		})
	}))
	mux.HandleFunc("/api/endpoints/2/docker/containers/json", auth(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("all") != "1" {
			t.Error("all=1 missing")
		}
		js(w, []map[string]any{
			{"Id": "aaaaaaaaaaaa1111", "Names": []string{"/orbitale"}, "Image": "git.homelab.local/xaer/orbitale:latest", "State": "running", "Status": "Up 2 hours (healthy)", "Created": 1700000000, "Labels": map[string]string{"com.docker.compose.project": "orbitale"}},
			{"Id": "bbbbbbbbbbbb2222", "Names": []string{"/forgejo"}, "Image": "codeberg.org/forgejo/forgejo:15", "State": "running", "Status": "Up 3 days", "Created": 1700000000},
			{"Id": "cccccccccccc3333", "Names": []string{"/old"}, "Image": "alpine", "State": "exited", "Status": "Exited (0) 2 days ago", "Created": 1600000000},
		})
	}))
	mux.HandleFunc("/api/endpoints/5/docker/containers/json", auth(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	mux.HandleFunc("/api/endpoints/2/docker/containers/", auth(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/stats") {
			http.NotFound(w, r)
			return
		}
		n := float64(polls.Add(1))
		js(w, map[string]any{
			"cpu_stats":    map[string]any{"cpu_usage": map[string]any{"total_usage": n * 1e9}, "system_cpu_usage": n * 10e9, "online_cpus": 4},
			"memory_stats": map[string]any{"usage": 300 << 20, "limit": 1 << 30, "stats": map[string]any{"inactive_file": 100 << 20}},
		})
	}))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func newClient(t *testing.T, url, key string) integrations.Instance {
	t.Helper()
	inst, err := New("pt", integrations.Settings{"url": url, "api_key": key})
	if err != nil {
		t.Fatal(err)
	}
	return inst
}

func TestPortainer(t *testing.T) {
	srv := fakePortainer(t)
	c := newClient(t, srv.URL, "ptr_good")
	tr, err := c.Test(context.Background())
	if err != nil || tr.Summary != "Portainer 2.21.0" || tr.Counts["environments"] != 3 || tr.Counts["containers"] != 3 {
		t.Fatalf("test: %+v %v", tr, err)
	}
	res, err := c.Poll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Containers) != 3 {
		t.Fatalf("containers: %+v", res.Containers)
	}
	if len(res.Warnings) != 2 {
		t.Errorf("want warnings for nas (down) and broken (502), got %v", res.Warnings)
	}
	byName := map[string]integrations.Container{}
	for _, ct := range res.Containers {
		byName[ct.Name] = ct
	}
	o := byName["orbitale"]
	if o.Stack != "orbitale" || o.Health != "healthy" || o.Environment != "forgejo" || o.ID != "pt/2/aaaaaaaaaaaa" {
		t.Errorf("orbitale: %+v", o)
	}
	if o.MemUsedBytes == nil || *o.MemUsedBytes != 200<<20 || o.CPUPercent != nil {
		t.Errorf("first poll: mem should be set, cpu not: %+v", o)
	}
	if old := byName["old"]; old.State != "exited" || old.MemUsedBytes != nil {
		t.Errorf("old: %+v", old)
	}
	res, err = c.Poll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, ct := range res.Containers {
		if ct.State == "running" && (ct.CPUPercent == nil || *ct.CPUPercent <= 0 || *ct.CPUPercent > 100) {
			t.Errorf("second poll cpu for %s: %v", ct.Name, ct.CPUPercent)
		}
	}

	if _, err := newClient(t, srv.URL, "ptr_bad").Test(context.Background()); err == nil || !strings.Contains(err.Error(), "access token") {
		t.Errorf("bad key: %v", err)
	}
}
