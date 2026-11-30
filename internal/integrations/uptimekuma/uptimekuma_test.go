package uptimekuma

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/XAER/orbitale/internal/integrations"
)

const metricsBody = `# HELP monitor_status Monitor Status (1 = UP, 0= DOWN, 2= PENDING, 3= MAINTENANCE)
# TYPE monitor_status gauge
monitor_status{monitor_name="Forgejo",monitor_type="http",monitor_url="https://git.homelab.local",monitor_hostname="null",monitor_port="null"} 1
monitor_status{monitor_name="NAS",monitor_type="ping",monitor_url="https://",monitor_hostname="192.168.1.5",monitor_port="null"} 0
monitor_status{monitor_name="Postgres",monitor_type="port",monitor_url="https://",monitor_hostname="db.lan",monitor_port="5432"} 2
monitor_status{monitor_name="Apps",monitor_type="group",monitor_url="https://",monitor_hostname="null",monitor_port="null"} 1
monitor_status{monitor_name="Quote \"test\"",monitor_type="http",monitor_url="http://x.lan",monitor_hostname="null",monitor_port="null"} 3
# HELP monitor_response_time Monitor Response Time (ms)
monitor_response_time{monitor_name="Forgejo",monitor_type="http",monitor_url="https://git.homelab.local",monitor_hostname="null",monitor_port="null"} 42
monitor_response_time{monitor_name="NAS",monitor_type="ping",monitor_url="https://",monitor_hostname="192.168.1.5",monitor_port="null"} -1
monitor_cert_days_remaining{monitor_name="Forgejo",monitor_type="http",monitor_url="https://git.homelab.local",monitor_hostname="null",monitor_port="null"} 12
monitor_cert_is_valid{monitor_name="Forgejo",monitor_type="http",monitor_url="https://git.homelab.local",monitor_hostname="null",monitor_port="null"} 1
monitor_cert_days_remaining{monitor_name="NAS",monitor_type="ping",monitor_url="https://",monitor_hostname="192.168.1.5",monitor_port="null"} 0
app_version{version="1.23.16",major="1",minor="23",patch="16"} 1
process_cpu_seconds_total 12.5 1700000000000
`

func server(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/metrics" {
			http.NotFound(w, r)
			return
		}
		if _, pass, _ := r.BasicAuth(); pass != "good-key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Write([]byte(metricsBody))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func client(t *testing.T, url, key string) integrations.Instance {
	t.Helper()
	inst, err := New("uk", integrations.Settings{"url": url, "api_key": key})
	if err != nil {
		t.Fatal(err)
	}
	return inst
}

func TestPoll(t *testing.T) {
	srv := server(t)
	res, err := client(t, srv.URL, "good-key").Poll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Monitors) != 4 {
		t.Fatalf("want 4 monitors (group skipped), got %d: %+v", len(res.Monitors), res.Monitors)
	}
	got := map[string]integrations.Monitor{}
	for _, m := range res.Monitors {
		got[m.Name] = m
	}
	f := got["Forgejo"]
	if f.Status != "up" || f.ResponseMs == nil || *f.ResponseMs != 42 || f.CertDays == nil || *f.CertDays != 12 || f.CertValid == nil || !*f.CertValid {
		t.Errorf("Forgejo: %+v", f)
	}
	if f.ID != "uk/Forgejo" || f.Target != "https://git.homelab.local" {
		t.Errorf("Forgejo id/target: %q %q", f.ID, f.Target)
	}
	n := got["NAS"]
	if n.Status != "down" || n.ResponseMs != nil || n.CertDays != nil || n.Target != "192.168.1.5" {
		t.Errorf("NAS: %+v", n)
	}
	if p := got["Postgres"]; p.Status != "pending" || p.Target != "db.lan:5432" {
		t.Errorf("Postgres: %+v", p)
	}
	if q, ok := got[`Quote "test"`]; !ok || q.Status != "maintenance" {
		t.Errorf("escaped name: %+v", res.Monitors)
	}
	if len(res.Samples) != 1 || res.Samples[0].Host != integrations.MonitorHost {
		t.Fatalf("samples: %+v", res.Samples)
	}
	// Forgejo up + response, NAS down.
	if n := len(res.Samples[0].Samples); n != 3 {
		t.Errorf("want 3 samples, got %d", n)
	}
}

func TestTestAndErrors(t *testing.T) {
	srv := server(t)
	tr, err := client(t, srv.URL, "good-key").Test(context.Background())
	if err != nil || tr.Summary != "Uptime Kuma 1.23.16" || tr.Counts["monitors"] != 4 {
		t.Fatalf("test: %+v %v", tr, err)
	}
	_, err = client(t, srv.URL, "bad").Test(context.Background())
	if err == nil || !strings.Contains(err.Error(), "API key") {
		t.Errorf("bad key: %v", err)
	}
	_, err = client(t, srv.URL+"/wrong", "good-key").Test(context.Background())
	if err == nil || !strings.Contains(err.Error(), "/metrics") {
		t.Errorf("wrong path: %v", err)
	}
	if _, err := New("uk", integrations.Settings{"url": "::bad", "api_key": "k"}); err == nil {
		t.Error("bad url accepted")
	}
}
