package unraid

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/XAER/orbitale/internal/integrations"
	"github.com/XAER/orbitale/internal/metrics"
)

func fakeUnraid(t *testing.T, dockerOK bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/graphql" || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("x-api-key") != "key-1" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var in struct{ Query string }
		json.NewDecoder(r.Body).Decode(&in)
		enc := json.NewEncoder(w)
		switch {
		case strings.Contains(in.Query, "array"):
			enc.Encode(map[string]any{"data": map[string]any{
				"info": map[string]any{"os": map[string]any{"hostname": "tower", "release": "6.12.24-Unraid", "uptime": "2026-11-29T12:00:00.000Z"}, "cpu": map[string]any{"brand": "Intel i5", "cores": 6, "threads": 12}},
				"vars": map[string]any{"name": "Tower", "version": "7.2.1"},
				"array": map[string]any{
					"state":             "STARTED",
					"capacity":          map[string]any{"kilobytes": map[string]any{"total": "8000000000", "used": "2000000000", "free": "6000000000"}},
					"parityCheckStatus": map[string]any{"status": "RUNNING", "running": true, "progress": 42, "errors": 0},
					"parities":          []map[string]any{{"id": "p1", "name": "parity", "device": "sdb", "size": 4000000000, "status": "DISK_OK", "temp": 33, "type": "PARITY", "numErrors": 0}},
					"disks": []map[string]any{
						{"id": "d1", "name": "disk1", "device": "sdc", "size": "4000000000", "status": "DISK_OK", "temp": nil, "type": "DATA", "fsSize": 3900000000, "fsUsed": 1000000000, "fsType": "xfs", "numErrors": 3},
						{"id": "d2", "name": "disk2", "device": "sdd", "size": 4000000000, "status": "DISK_DSBL", "temp": 0, "type": "DATA", "numErrors": 0},
						{"id": "d3", "name": "disk3", "status": "DISK_NP"},
					},
					"caches": []map[string]any{{"id": "c1", "name": "cache", "device": "nvme0n1", "size": 1000000000, "status": "DISK_OK", "temp": 41, "type": "CACHE", "fsSize": 1000000000, "fsUsed": 250000000, "fsType": "btrfs", "numErrors": 0}},
				},
			}})
		case strings.Contains(in.Query, "metrics"):
			enc.Encode(map[string]any{"data": map[string]any{"metrics": map[string]any{"cpu": map[string]any{"percentTotal": 12.5}, "memory": map[string]any{"total": "34359738368", "used": 8589934592, "percentTotal": 25.0}}}})
		case strings.Contains(in.Query, "docker"):
			if !dockerOK {
				enc.Encode(map[string]any{"data": nil, "errors": []map[string]any{{"message": "Docker is not running"}}})
				return
			}
			enc.Encode(map[string]any{"data": map[string]any{"docker": map[string]any{"containers": []map[string]any{
				{"id": "abcdef1234567890", "names": []string{"/plex"}, "image": "plexinc/pms-docker", "state": "RUNNING", "status": "Up 3 days (healthy)", "created": 1700000000},
				{"id": "0123456789abcdef", "names": []string{"/old"}, "image": "busybox", "state": "EXITED", "status": "Exited (0)", "created": 1600000000},
			}}}})
		default:
			t.Errorf("unexpected query %q", in.Query)
		}
	})
}

func TestUnraid(t *testing.T) {
	srv := httptest.NewServer(fakeUnraid(t, true))
	defer srv.Close()
	inst, err := New("ur", integrations.Settings{"url": srv.URL, "api_key": "key-1"})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	inst.(*Client).now = func() time.Time { return now }

	tr, err := inst.Test(context.Background())
	if err != nil || tr.Summary != "Unraid 7.2.1 on Tower" || tr.Counts["disks"] != 4 {
		t.Fatalf("test: %+v %v", tr, err)
	}
	res, err := inst.Poll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	h := res.Hosts[0]
	if h.Name != "Tower" || h.Batch.Host.Platform != "Unraid" || h.Batch.Host.PlatformVer != "7.2.1" || h.Batch.Host.CPUs != 12 || h.Batch.Host.MemTotalBytes != 34359738368 {
		t.Errorf("host: %+v", h.Batch.Host)
	}
	got := map[string]float64{}
	for _, s := range h.Batch.Samples {
		got[s.Metric+s.Labels["sensor"]+s.Labels["mount"]] = s.Value
	}
	if got[metrics.CPUUsagePercent] != 12.5 || got[metrics.MemUsedPercent] != 25 || got[metrics.UptimeSeconds] != 86400 || got[metrics.DiskUsedPercent+"/mnt/user"] != 25 || got[metrics.DiskUsedPercent+"/mnt/cache"] != 25 || got[metrics.TempCelsius+"cache"] != 41 {
		t.Errorf("samples: %v", got)
	}
	if _, ok := got[metrics.TempCelsius+"disk1"]; ok {
		t.Error("a spun-down disk has no temperature")
	}
	st := res.Storage[0]
	if len(st.Volumes) != 2 || st.Volumes[0].Name != "Array" || st.Volumes[0].Status != "normal" || st.Volumes[0].RAID != "1× PARITY" || st.Volumes[0].TotalBytes != 8000000000*1024 || st.Volumes[1].FS != "btrfs" {
		t.Errorf("volumes: %+v", st.Volumes)
	}
	status := map[string]string{}
	for _, d := range st.Disks {
		status[d.Name] = d.Status
	}
	if len(st.Disks) != 4 || status["parity"] != "normal" || status["disk1"] != "attention" || status["disk2"] != "failing" {
		t.Errorf("disks: %+v", st.Disks)
	}
	if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "42%") {
		t.Errorf("warnings: %v", res.Warnings)
	}
	if len(res.Containers) != 2 || res.Containers[1].Name != "plex" || res.Containers[1].State != "running" || res.Containers[1].Health != "healthy" || res.Containers[1].ID != "ur/abcdef123456" {
		t.Errorf("containers: %+v", res.Containers)
	}
}

func TestUnraidPartial(t *testing.T) {
	srv := httptest.NewServer(fakeUnraid(t, false))
	defer srv.Close()
	inst, _ := New("ur", integrations.Settings{"url": srv.URL, "api_key": "key-1"})
	res, err := inst.Poll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.Containers != nil || len(res.Storage) != 1 {
		t.Errorf("docker errors must not hide storage: %+v", res)
	}
	found := false
	for _, w := range res.Warnings {
		found = found || strings.Contains(w, "Docker is not running")
	}
	if !found {
		t.Errorf("warnings: %v", res.Warnings)
	}
}

func TestUnraidErrors(t *testing.T) {
	srv := httptest.NewServer(fakeUnraid(t, true))
	defer srv.Close()
	bad, _ := New("ur", integrations.Settings{"url": srv.URL, "api_key": "nope"})
	_, err := bad.Poll(context.Background())
	var fe *integrations.FieldError
	if !errors.As(err, &fe) || fe.Field != "api_key" {
		t.Errorf("bad key: %v", err)
	}
	old := httptest.NewServer(http.NotFoundHandler())
	defer old.Close()
	inst, _ := New("ur", integrations.Settings{"url": old.URL, "api_key": "key-1"})
	if _, err := inst.Poll(context.Background()); err == nil || !strings.Contains(err.Error(), "7.2") {
		t.Errorf("old Unraid: %v", err)
	}
}
