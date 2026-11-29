package agent

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/XAER/orbitale/internal/metrics"
)

func TestPusherKeepsBacklogUntilServerRecovers(t *testing.T) {
	var up atomic.Bool
	var received atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			t.Errorf("missing token")
		}
		if !up.Load() {
			http.Error(w, "down", http.StatusServiceUnavailable)
			return
		}
		gz, err := gzip.NewReader(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		var bs []metrics.Batch
		if err := json.NewDecoder(gz).Decode(&bs); err != nil {
			t.Fatal(err)
		}
		received.Add(int64(len(bs)))
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	p := &Pusher{URL: srv.URL, Token: "tok", MaxKeep: 3, Client: srv.Client(), Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	ctx := context.Background()
	for i := 0; i < 5; i++ {
		if err := p.Push(ctx, metrics.Batch{Timestamp: int64(i)}); err == nil {
			t.Fatal("expected error while server is down")
		}
	}
	if p.Queued() != 3 {
		t.Fatalf("queued = %d, want 3 (bounded)", p.Queued())
	}
	up.Store(true)
	if err := p.Push(ctx, metrics.Batch{Timestamp: 99}); err != nil {
		t.Fatal(err)
	}
	if p.Queued() != 0 || received.Load() != 3 {
		t.Fatalf("queued = %d, received = %d; want 0 and 3", p.Queued(), received.Load())
	}
}

func TestCollectorProducesCoreMetrics(t *testing.T) {
	c := &Collector{}
	ctx := context.Background()
	c.Collect(ctx) // first round primes rates
	got := map[string]bool{}
	for _, s := range c.Collect(ctx) {
		got[s.Metric] = true
	}
	for _, m := range []string{metrics.CPUUsagePercent, metrics.MemUsedBytes, metrics.MemUsedPercent, metrics.UptimeSeconds} {
		if !got[m] {
			t.Errorf("missing metric %s (got %v)", m, got)
		}
	}
	if info := c.HostInfo(ctx); info.Hostname == "" || info.CPUs == 0 {
		t.Errorf("incomplete host info %+v", info)
	}
}
