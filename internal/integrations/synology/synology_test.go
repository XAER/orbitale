package synology

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/XAER/orbitale/internal/integrations"
	"github.com/XAER/orbitale/internal/metrics"
)

// fakeDSM answers entry.cgi like DSM 7. Sessions in expired get error 119
// once, as DSM does after a reboot or a timeout.
type fakeDSM struct {
	mu       sync.Mutex
	logins   int
	sid      string
	expireAt string // api that drops the session once
	storage  int    // error code for the storage API, 0 = ok
	loginErr int
}

func (f *fakeDSM) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/webapi/entry.cgi" || r.Method != http.MethodPost {
		http.NotFound(w, r)
		return
	}
	if err := r.ParseForm(); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	fail := func(code int) {
		json.NewEncoder(w).Encode(map[string]any{"success": false, "error": map[string]int{"code": code}})
	}
	ok := func(data any) { json.NewEncoder(w).Encode(map[string]any{"success": true, "data": data}) }
	api := r.PostForm.Get("api")
	f.mu.Lock()
	defer f.mu.Unlock()
	if api == "SYNO.API.Auth" {
		if r.PostForm.Get("method") != "login" || r.PostForm.Get("version") != "6" || r.PostForm.Get("format") != "sid" {
			fail(101)
			return
		}
		if f.loginErr != 0 {
			fail(f.loginErr)
			return
		}
		if r.PostForm.Get("account") != "orbitale" || r.PostForm.Get("passwd") != "s3cret" {
			fail(400)
			return
		}
		f.logins++
		f.sid = "sid-" + string(rune('0'+f.logins))
		ok(map[string]string{"sid": f.sid})
		return
	}
	if r.PostForm.Get("_sid") == "" || r.PostForm.Get("_sid") != f.sid {
		fail(119)
		return
	}
	if api == f.expireAt {
		f.expireAt = ""
		f.sid = ""
		fail(119)
		return
	}
	switch api {
	case "SYNO.Core.System":
		ok(map[string]any{"model": "DS920+", "firmware_ver": "DSM 7.2.2-72806 Update 3", "ram_size": 4096, "up_time": "49:30:15", "sys_temp": 41, "cpu_cores": "4"})
	case "SYNO.Core.System.Utilization":
		ok(map[string]any{
			"cpu":     map[string]any{"user_load": 7, "system_load": 3, "other_load": 2, "1min_load": 85},
			"memory":  map[string]any{"total_real": 3_800_000, "avail_real": 1_900_000, "real_usage": 50, "total_swap": 2_000_000, "avail_swap": 1_500_000},
			"network": []map[string]any{{"device": "total", "rx": 1000, "tx": "500"}, {"device": "eth0", "rx": 1000, "tx": 500}},
		})
	case "SYNO.Core.Network":
		ok(map[string]any{"server_name": "NAS-Casa"})
	case "SYNO.Storage.CGI.Storage":
		if f.storage != 0 {
			fail(f.storage)
			return
		}
		ok(map[string]any{
			"volumes": []map[string]any{
				{"id": "volume_1", "vol_path": "/volume1", "status": "normal", "fs_type": "btrfs", "raid_type": "shr_with_1_disk_protect", "size": map[string]string{"total": "4000000000000", "used": "1000000000000"}},
				{"id": "volume_2", "vol_path": "/volume2", "display_name": "Backup", "status": "degraded", "fs_type": "ext4", "size": map[string]string{"total": "2000000000000", "used": "1500000000000"}},
			},
			"disks": []map[string]any{
				{"id": "sata2", "name": "Drive 2", "model": "WD40EFRX  ", "status": "normal", "overview_status": "warning", "smart_status": "Normal", "temp": 38, "size_total": "4000000000000"},
				{"id": "sata1", "name": "Drive 1", "model": "WD40EFRX", "status": "normal", "smart_status": "normal", "temp": "36", "size_total": 4000000000000},
			},
		})
	default:
		fail(102)
	}
}

func client(t *testing.T, f *fakeDSM, pass string) integrations.Instance {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	inst, err := New("nas", integrations.Settings{"url": srv.URL, "username": "orbitale", "password": pass})
	if err != nil {
		t.Fatal(err)
	}
	return inst
}

func TestTestAndPoll(t *testing.T) {
	f := &fakeDSM{}
	inst := client(t, f, "s3cret")
	tr, err := inst.Test(context.Background())
	if err != nil || tr.Summary != "Synology DS920+ · DSM 7.2.2-72806 Update 3" || tr.Counts["volumes"] != 2 || tr.Counts["disks"] != 2 {
		t.Fatalf("test: %+v %v", tr, err)
	}
	res, err := inst.Poll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if f.logins != 1 {
		t.Errorf("logins = %d, want the session reused", f.logins)
	}
	if len(res.Hosts) != 1 {
		t.Fatalf("hosts %+v", res.Hosts)
	}
	h := res.Hosts[0]
	if h.Name != "nas-casa" || h.Batch.Host.Platform != "Synology DS920+" || h.Batch.Host.PlatformVer != "7.2.2-72806 Update 3" || h.Batch.Host.CPUs != 4 || h.Batch.Host.Source != "synology" {
		t.Fatalf("host %+v", h.Batch.Host)
	}
	got := map[string]float64{}
	for _, s := range h.Batch.Samples {
		key := s.Metric
		for _, k := range []string{"mount", "sensor", "iface"} {
			if v := s.Labels[k]; v != "" {
				key += ":" + v
			}
		}
		got[key] = s.Value
	}
	want := map[string]float64{
		metrics.CPUUsagePercent:               12,
		metrics.Load1:                         0.85,
		metrics.MemUsedPercent:                50,
		metrics.MemUsedBytes:                  1_900_000 * 1024,
		metrics.SwapUsedBytes:                 500_000 * 1024,
		metrics.UptimeSeconds:                 49*3600 + 30*60 + 15,
		metrics.NetRxBitsSec + ":total":       8000,
		metrics.NetTxBitsSec + ":total":       4000,
		metrics.TempCelsius + ":system":       41,
		metrics.TempCelsius + ":sata1":        36,
		metrics.DiskUsedPercent + ":/volume1": 25,
		metrics.DiskTotalBytes + ":/volume2":  2e12,
		metrics.DiskUsedPercent + ":/volume2": 75,
	}
	for k, v := range want {
		if g, ok := got[k]; !ok || g < v-0.001 || g > v+0.001 {
			t.Errorf("%s = %v (present %v), want %v", k, g, ok, v)
		}
	}
	if len(res.Storage) != 1 {
		t.Fatalf("storage %+v", res.Storage)
	}
	st := res.Storage[0]
	if st.Host != "nas-casa" || st.Instance != "nas" || len(st.Volumes) != 2 || len(st.Disks) != 2 {
		t.Fatalf("storage %+v", st)
	}
	if v := st.Volumes[0]; v.Name != "/volume1" || v.Status != "normal" || v.RAID != "shr_with_1_disk_protect" || v.UsedBytes != 1e12 {
		t.Errorf("volume1 %+v", v)
	}
	if v := st.Volumes[1]; v.Name != "Backup" || v.Status != "degraded" {
		t.Errorf("volume2 %+v", v)
	}
	if d := st.Disks[0]; d.ID != "sata1" || d.TempC == nil || *d.TempC != 36 || d.Smart != "normal" {
		t.Errorf("disk1 %+v", d)
	}
	if d := st.Disks[1]; d.Status != "warning" || d.Model != "WD40EFRX" || d.Smart != "normal" {
		t.Errorf("disk2 %+v", d)
	}
	if len(res.Warnings) != 0 {
		t.Errorf("warnings %v", res.Warnings)
	}
}

func TestSessionExpiry(t *testing.T) {
	f := &fakeDSM{}
	inst := client(t, f, "s3cret")
	if _, err := inst.Poll(context.Background()); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	f.expireAt = "SYNO.Core.System.Utilization"
	f.mu.Unlock()
	if _, err := inst.Poll(context.Background()); err != nil {
		t.Fatalf("poll after expiry: %v", err)
	}
	if f.logins != 2 {
		t.Errorf("logins = %d, want one login again", f.logins)
	}
}

func TestErrors(t *testing.T) {
	cases := []struct {
		name string
		f    *fakeDSM
		pass string
		want string
	}{
		{"bad password", &fakeDSM{}, "wrong", "username or password"},
		{"2fa", &fakeDSM{loginErr: 403}, "s3cret", "2-step verification"},
		{"blocked ip", &fakeDSM{loginErr: 407}, "s3cret", "blocked this IP"},
		{"not admin", &fakeDSM{storage: 105}, "s3cret", "administrators group"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := client(t, c.f, c.pass).Test(context.Background())
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want %q", err, c.want)
			}
		})
	}
	// Without storage permissions polling still works, with a warning.
	res, err := client(t, &fakeDSM{storage: 105}, "s3cret").Poll(context.Background())
	if err != nil || len(res.Hosts) != 1 || len(res.Storage) != 0 || len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "administrators") {
		t.Fatalf("poll without storage: %+v %v", res, err)
	}
	// A URL that is not DSM.
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	inst, _ := New("x", integrations.Settings{"url": srv.URL, "username": "orbitale", "password": "s3cret"})
	if _, err := inst.Test(context.Background()); err == nil || !strings.Contains(err.Error(), "no DSM Web API") {
		t.Fatalf("not DSM: %v", err)
	}
}
