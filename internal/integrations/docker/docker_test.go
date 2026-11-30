package docker

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/XAER/orbitale/internal/integrations"
)

func fakeEngine(t *testing.T) http.Handler {
	var cpu atomic.Int64
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		enc := json.NewEncoder(w)
		switch {
		case r.URL.Path == "/info":
			enc.Encode(map[string]any{"Name": "nas-docker", "ServerVersion": "27.3.1", "Containers": 2, "ContainersRunning": 1})
		case r.URL.Path == "/containers/json":
			if r.URL.Query().Get("all") != "1" {
				t.Errorf("stopped containers must be listed too")
			}
			enc.Encode([]map[string]any{
				{"Id": "aaaaaaaaaaaa1111", "Names": []string{"/jellyfin"}, "Image": "jellyfin/jellyfin", "State": "running", "Status": "Up 2 hours (healthy)", "Created": 1700000000, "Labels": map[string]string{"com.docker.compose.project": "media"}},
				{"Id": "bbbbbbbbbbbb2222", "Names": []string{"/old"}, "Image": "busybox", "State": "exited", "Status": "Exited (0) 3 days ago", "Created": 1600000000},
			})
		case strings.HasPrefix(r.URL.Path, "/containers/aaaaaaaaaaaa1111/stats"):
			n := cpu.Add(1)
			enc.Encode(map[string]any{
				"cpu_stats":    map[string]any{"cpu_usage": map[string]any{"total_usage": n * 100}, "system_cpu_usage": n * 1000},
				"memory_stats": map[string]any{"usage": 600, "limit": 4000, "stats": map[string]any{"inactive_file": 100}},
			})
		case strings.HasPrefix(r.URL.Path, "/containers/"):
			t.Errorf("stats of a stopped container: %s", r.URL.Path)
		default:
			http.NotFound(w, r)
		}
	})
}

func check(t *testing.T, inst integrations.Instance, wantID string) {
	t.Helper()
	tr, err := inst.Test(context.Background())
	if err != nil || tr.Summary != "Docker 27.3.1 on nas-docker" || tr.Counts["containers"] != 2 {
		t.Fatalf("test: %+v %v", tr, err)
	}
	if _, err := inst.Poll(context.Background()); err != nil {
		t.Fatal(err)
	}
	res, err := inst.Poll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Containers) != 2 {
		t.Fatalf("containers: %+v", res.Containers)
	}
	j := res.Containers[1] // sorted by stack: "" < "media"
	if j.Name != "jellyfin" || j.ID != wantID || j.Stack != "media" || j.Health != "healthy" || j.Environment != "nas-docker" || j.Source != Type {
		t.Errorf("jellyfin: %+v", j)
	}
	if j.CPUPercent == nil || *j.CPUPercent != 10 {
		t.Errorf("cpu from the second poll: %v", j.CPUPercent)
	}
	if j.MemUsedBytes == nil || *j.MemUsedBytes != 500 || *j.MemLimitBytes != 4000 {
		t.Errorf("memory without page cache: %v / %v", j.MemUsedBytes, j.MemLimitBytes)
	}
	if res.Containers[0].CPUPercent != nil {
		t.Errorf("a stopped container has no stats")
	}
}

func TestDockerSocket(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "docker.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Skip("unix sockets unavailable:", err)
	}
	srv := &http.Server{Handler: fakeEngine(t)}
	go srv.Serve(ln)
	defer srv.Close()

	inst, err := New("dk", integrations.Settings{"url": "unix://" + sock})
	if err != nil {
		t.Fatal(err)
	}
	check(t, inst, "dk/aaaaaaaaaaaa")
}

func TestDockerTCP(t *testing.T) {
	srv := httptest.NewServer(fakeEngine(t))
	defer srv.Close()
	inst, err := New("dk", integrations.Settings{"url": strings.Replace(srv.URL, "http://", "tcp://", 1)})
	if err != nil {
		t.Fatal(err)
	}
	check(t, inst, "dk/aaaaaaaaaaaa")
}

func TestDockerErrors(t *testing.T) {
	if _, err := New("dk", integrations.Settings{"url": "unix://relative.sock"}); err == nil {
		t.Error("relative socket path accepted")
	}
	inst, _ := New("dk", integrations.Settings{"url": "unix://" + filepath.Join(t.TempDir(), "missing.sock")})
	if _, err := inst.Poll(context.Background()); err == nil || !strings.Contains(err.Error(), "mount it") {
		t.Errorf("missing socket: %v", err)
	}
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusForbidden) }))
	defer proxy.Close()
	inst, _ = New("dk", integrations.Settings{"url": proxy.URL})
	if _, err := inst.Poll(context.Background()); err == nil || !strings.Contains(err.Error(), "socket proxy") {
		t.Errorf("proxy denied: %v", err)
	}
}
