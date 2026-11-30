package proxmox

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/XAER/orbitale/internal/integrations"
	"github.com/XAER/orbitale/internal/metrics"
)

const tokenID = "orbitale@pve!dashboard"
const tokenSecret = "11111111-2222-3333-4444-555555555555"

// fakePVE serves the endpoints Orbitale uses, with two nodes (one offline),
// a VM, an LXC container, a template and a storage.
func fakePVE(t *testing.T, netin *atomic.Int64, noNodes bool, opts ...bool) *httptest.Server {
	noPerms := len(opts) > 0 && opts[0]
	t.Helper()
	mux := http.NewServeMux()
	auth := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "PVEAPIToken="+tokenID+"="+tokenSecret {
				http.Error(w, "no", http.StatusUnauthorized)
				return
			}
			h(w, r)
		}
	}
	mux.HandleFunc("/api2/json/version", auth(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"data":{"version":"8.2.4","release":"8.2"}}`)
	}))
	mux.HandleFunc("/api2/json/cluster/resources", auth(func(w http.ResponseWriter, _ *http.Request) {
		if noNodes {
			fmt.Fprint(w, `{"data":[]}`)
			return
		}
		fmt.Fprintf(w, `{"data":[
		 {"id":"node/pve","type":"node","node":"pve","status":"online","cpu":0.12,"maxcpu":8,"mem":4e9,"maxmem":16e9,"uptime":1000},
		 {"id":"node/pve2","type":"node","node":"pve2","status":"offline"},
		 {"id":"qemu/101","type":"qemu","node":"pve","vmid":101,"name":"forgejo","status":"running","cpu":0.5,"maxcpu":2,"mem":2e9,"maxmem":4e9,"disk":0,"maxdisk":32e9,"netin":%d,"netout":500,"uptime":500,"tags":"apps;git"},
		 {"id":"lxc/200","type":"lxc","node":"pve","vmid":"200","name":"adguard","status":"stopped","maxcpu":1,"maxmem":512e6},
		 {"id":"qemu/9000","type":"qemu","node":"pve","vmid":9000,"name":"tpl","status":"stopped","template":1},
		 {"id":"storage/pve/local-lvm","type":"storage","node":"pve","storage":"local-lvm","status":"available","disk":100e9,"maxdisk":400e9},
		 {"id":"storage/pve/local","type":"storage","node":"pve","storage":"local","status":"available","disk":10e9,"maxdisk":100e9}
		]}`, netin.Load())
	}))
	mux.HandleFunc("/api2/json/nodes/pve/status", auth(func(w http.ResponseWriter, _ *http.Request) {
		if noPerms {
			http.Error(w, "Permission check failed (/nodes/pve, Sys.Audit)", http.StatusForbidden)
			return
		}
		fmt.Fprint(w, `{"data":{"cpu":0.25,"loadavg":["0.50","0.40","0.30"],"memory":{"total":16000000000,"used":8000000000},
		"swap":{"used":0},"rootfs":{"total":100e9,"used":25e9},"uptime":1000,"pveversion":"pve-manager/8.2.4/faa83925",
		"kversion":"Linux 6.8.12-1-pve #1 SMP","cpuinfo":{"cpus":8},"current-kernel":{"release":"6.8.12-1-pve","machine":"x86_64"}}}`)
	}))
	mux.HandleFunc("/api2/json/nodes/pve/rrddata", auth(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("timeframe") != "hour" {
			http.Error(w, "bad", 400)
			return
		}
		fmt.Fprint(w, `{"data":[{"time":1,"netin":1000,"netout":2000},{"time":2}]}`)
	}))
	srv := httptest.NewTLSServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func fingerprint(srv *httptest.Server) string {
	sum := sha256.Sum256(srv.Certificate().Raw)
	return integrations.FormatFingerprint(sum[:])
}

func newClient(t *testing.T, s integrations.Settings) *Client {
	t.Helper()
	if err := Definition().Validate(s); err != nil {
		t.Fatalf("validate: %v", err)
	}
	inst, err := New("pve-test", s)
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	return inst.(*Client)
}

func TestUntrustedThenPinned(t *testing.T) {
	var netin atomic.Int64
	srv := fakePVE(t, &netin, false)
	ctx := context.Background()

	c := newClient(t, integrations.Settings{"url": srv.URL, "token_id": tokenID, "token_secret": tokenSecret})
	_, err := c.Test(ctx)
	var cert *integrations.ErrUntrustedCert
	if !errors.As(err, &cert) {
		t.Fatalf("want ErrUntrustedCert, got %v", err)
	}
	if cert.Fingerprint != fingerprint(srv) {
		t.Fatalf("fingerprint %s, want %s", cert.Fingerprint, fingerprint(srv))
	}

	c = newClient(t, integrations.Settings{"url": srv.URL + "/", "token_id": tokenID, "token_secret": tokenSecret, "tls_fingerprint": cert.Fingerprint})
	res, err := c.Test(ctx)
	if err != nil {
		t.Fatalf("pinned test: %v", err)
	}
	if res.Summary != "Proxmox VE 8.2.4" || res.Counts["nodes"] != 2 || res.Counts["vms"] != 1 || res.Counts["containers"] != 1 {
		t.Fatalf("test result %+v", res)
	}

	wrong := strings.Repeat("AB:", 31) + "AB"
	c = newClient(t, integrations.Settings{"url": srv.URL, "token_id": tokenID, "token_secret": tokenSecret, "tls_fingerprint": wrong})
	if _, err := c.Test(ctx); err == nil || !strings.Contains(err.Error(), "certificate changed") {
		t.Fatalf("want mismatch, got %v", err)
	}
}

func TestBadTokenAndNoNodes(t *testing.T) {
	var netin atomic.Int64
	srv := fakePVE(t, &netin, false)
	c := newClient(t, integrations.Settings{"url": srv.URL, "token_id": tokenID, "token_secret": "wrong", "insecure_tls": true})
	if _, err := c.Test(context.Background()); err == nil || !strings.Contains(err.Error(), "rejected the token") {
		t.Fatalf("want token rejected, got %v", err)
	}
	empty := fakePVE(t, &netin, true)
	c = newClient(t, integrations.Settings{"url": empty.URL, "token_id": tokenID, "token_secret": tokenSecret, "insecure_tls": true})
	if _, err := c.Test(context.Background()); !errors.Is(err, ErrNoNodes) {
		t.Fatalf("want ErrNoNodes, got %v", err)
	}
}

// A token without ACLs still sees the node list: Test and Poll must fail.
func TestTokenWithoutPermissions(t *testing.T) {
	var netin atomic.Int64
	srv := fakePVE(t, &netin, false, true)
	c := newClient(t, integrations.Settings{"url": srv.URL, "token_id": tokenID, "token_secret": tokenSecret, "insecure_tls": true})
	if _, err := c.Test(context.Background()); err == nil || !strings.Contains(err.Error(), "lacks permissions") {
		t.Fatalf("test: want permissions error, got %v", err)
	}
	if _, err := c.Poll(context.Background()); err == nil || !strings.Contains(err.Error(), "cannot read any node") {
		t.Fatalf("poll: want error, got %v", err)
	}
}

func TestSettingsErrors(t *testing.T) {
	for _, s := range []integrations.Settings{
		{"url": "192.168.1.8", "token_id": tokenID, "token_secret": "x"},
		{"url": "https://h:8006", "token_id": tokenID + "=" + tokenSecret, "token_secret": "x"},
		{"url": "https://h:8006", "token_id": "root", "token_secret": "x"},
	} {
		if _, err := New("x", s); err == nil {
			t.Fatalf("want error for %v", s)
		} else if _, ok := integrations.AsFieldError(err); !ok {
			t.Fatalf("want FieldError, got %v", err)
		}
	}
	if err := Definition().Validate(integrations.Settings{"url": "x", "bogus": 1}); err == nil {
		t.Fatal("unknown key accepted")
	}
}

func TestPoll(t *testing.T) {
	var netin atomic.Int64
	netin.Store(1000)
	srv := fakePVE(t, &netin, false)
	c := newClient(t, integrations.Settings{"url": srv.URL, "token_id": tokenID, "token_secret": tokenSecret, "tls_fingerprint": fingerprint(srv)})
	ctx := context.Background()
	res, err := c.Poll(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Hosts) != 1 || res.Hosts[0].Name != "pve" {
		t.Fatalf("hosts %+v", res.Hosts)
	}
	h := res.Hosts[0].Batch
	if h.Host.Source != Type || h.Host.PlatformVer != "8.2.4" || h.Host.Kernel != "6.8.12-1-pve" || h.Host.CPUs != 8 {
		t.Fatalf("host info %+v", h.Host)
	}
	vals := map[string]float64{}
	mounts := map[string]bool{}
	for _, s := range h.Samples {
		vals[s.Metric] = s.Value
		if s.Metric == metrics.DiskTotalBytes {
			mounts[s.Labels["mount"]] = true
		}
	}
	if vals[metrics.CPUUsagePercent] != 25 || vals[metrics.MemUsedPercent] != 50 || vals[metrics.Load1] != 0.5 || vals[metrics.NetRxBitsSec] != 8000 {
		t.Fatalf("samples %v", vals)
	}
	if !mounts["/"] || !mounts["local-lvm"] || mounts["local"] {
		t.Fatalf("mounts %v", mounts)
	}
	if len(res.Guests) != 2 {
		t.Fatalf("guests %+v", res.Guests)
	}
	vm := res.Guests[0]
	if vm.ID != "pve-test/vm/101" || vm.Kind != "vm" || vm.CPUPercent != 50 || vm.Status != "running" || len(vm.Tags) != 2 {
		t.Fatalf("vm %+v", vm)
	}
	if res.Guests[1].ID != "pve-test/lxc/200" || res.Guests[1].Status != "stopped" {
		t.Fatalf("lxc %+v", res.Guests[1])
	}
	if len(res.Samples) != 1 || res.Samples[0].Host != "pve" {
		t.Fatalf("guest samples %+v", res.Samples)
	}

	// Second poll computes rates from counter deltas.
	netin.Store(1000 + 1_000_000)
	res, err = c.Poll(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if res.Guests[0].NetRxBitsSec <= 0 {
		t.Fatalf("no rx rate: %+v", res.Guests[0])
	}
}
