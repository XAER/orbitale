package truenas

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

// fakeTrueNAS answers the JSON-RPC methods Orbitale calls.
func fakeTrueNAS(t *testing.T, poolStatus string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != endpoint {
			http.NotFound(w, r)
			return
		}
		ws, err := integrations.AcceptWS(w, r)
		if err != nil {
			return
		}
		defer ws.Close()
		loggedIn := false
		// A notification first, which the client must skip.
		ws.WriteText([]byte(`{"jsonrpc":"2.0","method":"collection_update","params":{}}`))
		for {
			msg, err := ws.ReadMessage()
			if err != nil {
				return
			}
			var req struct {
				ID     int               `json:"id"`
				Method string            `json:"method"`
				Params []json.RawMessage `json:"params"`
			}
			json.Unmarshal(msg, &req)
			var result any
			var rpcErr any
			switch {
			case req.Method == "auth.login_ex":
				var p map[string]string
				json.Unmarshal(req.Params[0], &p)
				if p["mechanism"] == "API_KEY_PLAIN" && p["username"] == "orbitale" && p["api_key"] == "1-secret" {
					loggedIn = true
					result = map[string]any{"response_type": "SUCCESS"}
				} else {
					result = map[string]any{"response_type": "AUTH_ERR"}
				}
			case !loggedIn:
				rpcErr = map[string]any{"code": 13, "message": "Not authenticated"}
			case req.Method == "system.info":
				result = map[string]any{"version": "25.10.1", "hostname": "vault", "physmem": 34359738368, "model": "AMD Ryzen 5", "cores": 12, "loadavg": []float64{0.5, 0.4, 0.3}, "uptime_seconds": 86400.5}
			case req.Method == "pool.query":
				size, alloc := 4e12, 1e12
				result = []map[string]any{{
					"id": 1, "name": "tank", "status": poolStatus, "healthy": poolStatus == "ONLINE", "warning": false, "path": "/mnt/tank",
					"size": size, "allocated": alloc,
					"topology": map[string]any{"data": []map[string]any{{"type": "MIRROR", "status": poolStatus, "children": []map[string]any{
						{"type": "DISK", "disk": "sda", "status": "ONLINE"},
						{"type": "DISK", "disk": "sdb", "status": map[bool]string{true: "ONLINE", false: "FAULTED"}[poolStatus == "ONLINE"]},
					}}}},
				}}
			case req.Method == "disk.query":
				result = []map[string]any{
					{"identifier": "{serial}A1", "name": "sda", "serial": "A1", "model": "WDC WD40EFRX", "size": 4e12, "type": "HDD"},
					{"identifier": "{serial}B2", "name": "sdb", "serial": "B2", "model": "WDC WD40EFRX", "size": 4e12, "type": "HDD"},
				}
			case req.Method == "disk.temperatures":
				result = map[string]any{"sda": 34, "sdb": nil}
			case req.Method == "alert.list":
				result = []map[string]any{
					{"level": "WARNING", "formatted": "Pool tank is DEGRADED", "dismissed": false},
					{"level": "INFO", "formatted": "Update available", "dismissed": false},
					{"level": "CRITICAL", "formatted": "old", "dismissed": true},
				}
			default:
				t.Errorf("unexpected method %s", req.Method)
				rpcErr = map[string]any{"code": -32601, "message": "Method not found"}
			}
			resp := map[string]any{"jsonrpc": "2.0", "id": req.ID}
			if rpcErr != nil {
				resp["error"] = rpcErr
			} else {
				resp["result"] = result
			}
			b, _ := json.Marshal(resp)
			ws.WriteText(b)
		}
	})
}

func TestTrueNAS(t *testing.T) {
	srv := httptest.NewTLSServer(fakeTrueNAS(t, "ONLINE"))
	defer srv.Close()
	inst, err := New("tn", integrations.Settings{"url": srv.URL, "username": "orbitale", "api_key": "1-secret", "insecure_tls": true})
	if err != nil {
		t.Fatal(err)
	}
	inst.(*Client).now = func() time.Time { return time.Unix(1_800_000_000, 0) }
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	tr, err := inst.Test(ctx)
	if err != nil || tr.Summary != "TrueNAS 25.10.1 on vault" || tr.Counts["volumes"] != 1 || tr.Counts["disks"] != 2 {
		t.Fatalf("test: %+v %v", tr, err)
	}
	res, err := inst.Poll(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Hosts) != 1 || res.Hosts[0].Name != "vault" {
		t.Fatalf("hosts: %+v", res.Hosts)
	}
	h := res.Hosts[0].Batch
	if h.Host.Platform != "TrueNAS" || h.Host.PlatformVer != "25.10.1" || h.Host.CPUs != 12 || h.Host.MemTotalBytes != 34359738368 || h.Host.BootTime != 1_800_000_000-86400 {
		t.Errorf("host info: %+v", h.Host)
	}
	found := map[string]float64{}
	for _, s := range h.Samples {
		found[s.Metric+s.Labels["sensor"]+s.Labels["mount"]] = s.Value
	}
	if found[metrics.DiskUsedPercent+"/mnt/tank"] != 25 || found[metrics.TempCelsius+"sda"] != 34 || found[metrics.Load1] != 0.5 {
		t.Errorf("samples: %v", found)
	}
	st := res.Storage[0]
	if len(st.Volumes) != 1 || st.Volumes[0].Status != "normal" || st.Volumes[0].RAID != "MIRROR" || st.Volumes[0].TotalBytes != 4e12 {
		t.Errorf("volumes: %+v", st.Volumes)
	}
	if len(st.Disks) != 2 || st.Disks[0].TempC == nil || *st.Disks[0].TempC != 34 || st.Disks[1].TempC != nil || st.Disks[0].Status != "normal" || st.Disks[0].ID != "A1" {
		t.Errorf("disks: %+v", st.Disks)
	}
	if len(res.Warnings) != 1 || res.Warnings[0] != "warning: Pool tank is DEGRADED" {
		t.Errorf("only active warnings and worse: %v", res.Warnings)
	}
}

func TestTrueNASDegraded(t *testing.T) {
	srv := httptest.NewTLSServer(fakeTrueNAS(t, "DEGRADED"))
	defer srv.Close()
	inst, _ := New("tn", integrations.Settings{"url": srv.URL, "username": "orbitale", "api_key": "1-secret", "insecure_tls": true})
	res, err := inst.Poll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	st := res.Storage[0]
	if st.Volumes[0].Status != "degraded" || st.Disks[1].Status != "failing" {
		t.Errorf("degraded pool: %+v %+v", st.Volumes, st.Disks)
	}
}

func TestTrueNASErrors(t *testing.T) {
	if _, err := New("tn", integrations.Settings{"url": "http://192.168.1.6", "username": "u", "api_key": "k"}); err == nil || !strings.Contains(err.Error(), "revokes") {
		t.Errorf("plain http must be refused to protect the key: %v", err)
	}
	srv := httptest.NewTLSServer(fakeTrueNAS(t, "ONLINE"))
	defer srv.Close()
	bad, _ := New("tn", integrations.Settings{"url": srv.URL, "username": "orbitale", "api_key": "wrong", "insecure_tls": true})
	_, err := bad.Poll(context.Background())
	var fe *integrations.FieldError
	if !errors.As(err, &fe) || fe.Field != "api_key" {
		t.Errorf("bad key: %v", err)
	}
	old := httptest.NewTLSServer(http.NotFoundHandler())
	defer old.Close()
	inst, _ := New("tn", integrations.Settings{"url": old.URL, "username": "orbitale", "api_key": "1-secret", "insecure_tls": true})
	if _, err := inst.Poll(context.Background()); err == nil || !strings.Contains(err.Error(), "25.04") {
		t.Errorf("old TrueNAS: %v", err)
	}
	// Without trusting the certificate, the usual untrusted-certificate error.
	strict, _ := New("tn", integrations.Settings{"url": srv.URL, "username": "orbitale", "api_key": "1-secret"})
	var ue *integrations.ErrUntrustedCert
	if _, err := strict.Poll(context.Background()); !errors.As(err, &ue) {
		t.Errorf("self-signed: %v", err)
	}
}
