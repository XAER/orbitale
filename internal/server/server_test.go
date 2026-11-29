package server

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/XAER/orbitale/internal/config"
	"github.com/XAER/orbitale/internal/metrics"
	"github.com/XAER/orbitale/internal/store"
)

const token = "test-token-0123456789"

func newTestServer(t *testing.T) (*Server, *httptest.Server) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	cfg := config.Default()
	cfg.Agents = []config.Agent{{Name: "a", Token: token}}
	ui := fstest.MapFS{
		"index.html":    {Data: []byte("<!doctype html><title>Orbitale</title>")},
		"assets/app.js": {Data: []byte("console.log(1)")},
	}
	srv := New(cfg, st, ui, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return srv, ts
}

func batch(host string, ts int64, cpu float64) metrics.Batch {
	return metrics.Batch{
		Host:      metrics.HostInfo{Hostname: host, CPUs: 4},
		Timestamp: ts,
		Samples: []metrics.Sample{
			{Metric: metrics.CPUUsagePercent, Value: cpu},
			{Metric: metrics.NetRxBitsSec, Labels: map[string]string{"iface": "eth0"}, Value: 100},
			{Metric: metrics.NetRxBitsSec, Labels: map[string]string{"iface": "eth1"}, Value: 50},
			{Metric: metrics.DiskUsedPercent, Labels: map[string]string{"mount": "/"}, Value: 42},
		},
	}
}

func post(t *testing.T, url, tok string, gz bool, batches ...metrics.Batch) *http.Response {
	t.Helper()
	var buf bytes.Buffer
	if gz {
		w := gzip.NewWriter(&buf)
		json.NewEncoder(w).Encode(batches)
		w.Close()
	} else {
		json.NewEncoder(&buf).Encode(batches)
	}
	req, _ := http.NewRequest(http.MethodPost, url+"/api/v1/ingest", &buf)
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	if gz {
		req.Header.Set("Content-Encoding", "gzip")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp
}

func TestIngestRequiresToken(t *testing.T) {
	_, ts := newTestServer(t)
	now := time.Now().Unix()
	if r := post(t, ts.URL, "", false, batch("h", now, 1)); r.StatusCode != http.StatusUnauthorized {
		t.Fatalf("no token: status %d", r.StatusCode)
	}
	if r := post(t, ts.URL, "wrong-token-0123456789", false, batch("h", now, 1)); r.StatusCode != http.StatusUnauthorized {
		t.Fatalf("wrong token: status %d", r.StatusCode)
	}
}

func TestIngestThenHostsAndSeries(t *testing.T) {
	_, ts := newTestServer(t)
	now := time.Now().Unix()
	if r := post(t, ts.URL, token, true, batch("pve-01", now-20, 10), batch("pve-01", now-10, 30)); r.StatusCode != http.StatusNoContent {
		t.Fatalf("ingest status %d", r.StatusCode)
	}

	var hosts struct {
		Hosts []HostSnapshot `json:"hosts"`
	}
	getJSON(t, ts.URL+"/api/v1/hosts", &hosts)
	if len(hosts.Hosts) != 1 {
		t.Fatalf("want 1 host, got %+v", hosts)
	}
	h := hosts.Hosts[0]
	if !h.Online || h.CPUPercent != 30 || h.NetRxBitsSec != 150 || len(h.Disks) != 1 || h.Disks[0].UsedPercent != 42 {
		t.Fatalf("unexpected snapshot %+v", h)
	}

	var series struct {
		Resolution string         `json:"resolution"`
		Series     []store.Series `json:"series"`
	}
	getJSON(t, ts.URL+"/api/v1/series?metric=cpu_usage_percent&range=1h", &series)
	if series.Resolution != "raw" || len(series.Series) != 1 || len(series.Series[0].Points) != 2 {
		t.Fatalf("unexpected series %+v", series)
	}
	getJSON(t, ts.URL+"/api/v1/series?metric=net_rx_bits_per_sec&range=1h&label.iface=eth1&host=pve-01", &series)
	if len(series.Series) != 1 || series.Series[0].Labels["iface"] != "eth1" {
		t.Fatalf("label filter: %+v", series)
	}
}

func TestSeriesValidation(t *testing.T) {
	_, ts := newTestServer(t)
	for _, q := range []string{"", "?metric=x&range=nope", "?metric=x&range=999d", "?metric=x&from=10&to=5"} {
		resp, err := http.Get(ts.URL + "/api/v1/series" + q)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("%q: status %d, want 400", q, resp.StatusCode)
		}
	}
}

func TestStreamSendsSnapshotThenUpdates(t *testing.T) {
	_, ts := newTestServer(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/v1/stream", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	rd := bufio.NewReader(resp.Body)

	if ev := readEvent(t, rd); ev != "snapshot" {
		t.Fatalf("first event %q, want snapshot", ev)
	}
	post(t, ts.URL, token, false, batch("pve-02", time.Now().Unix(), 5))
	if ev := readEvent(t, rd); ev != "host" {
		t.Fatalf("second event %q, want host", ev)
	}
}

func TestUIFallbackAndAPI404(t *testing.T) {
	_, ts := newTestServer(t)
	for path, want := range map[string]string{"/": "Orbitale", "/hosts/pve-01": "Orbitale", "/assets/app.js": "console.log"} {
		resp, err := http.Get(ts.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if !strings.Contains(string(body), want) {
			t.Errorf("%s: body %q does not contain %q", path, body, want)
		}
	}
	resp, _ := http.Get(ts.URL + "/api/v1/nope")
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("unknown API path: status %d", resp.StatusCode)
	}
}

func readEvent(t *testing.T, rd *bufio.Reader) string {
	t.Helper()
	name := ""
	for {
		line, err := rd.ReadString('\n')
		if err != nil {
			t.Fatalf("stream read: %v", err)
		}
		line = strings.TrimRight(line, "\n")
		if n, ok := strings.CutPrefix(line, "event: "); ok {
			name = n
		}
		if line == "" && name != "" {
			return name
		}
	}
}

func getJSON(t *testing.T, url string, v any) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("GET %s: %d %s", url, resp.StatusCode, b)
	}
	if err := json.NewDecoder(resp.Body).Decode(v); err != nil {
		t.Fatal(err)
	}
}
