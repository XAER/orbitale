package server

import (
	"testing"
	"time"

	"github.com/XAER/orbitale/internal/metrics"
)

func TestHostDelete(t *testing.T) {
	_, c := adminClient(t)
	now := time.Now().Unix()
	// One host pushing now, one that stopped an hour ago.
	if r := post(t, c.base, token, false, batch("live", now, 10), batch("gone", now-3600, 5)); r.StatusCode != 204 {
		t.Fatalf("ingest %d", r.StatusCode)
	}
	if code, _ := c.do("DELETE", "/api/v1/hosts/live", nil, ""); code != 409 {
		t.Fatalf("online host deleted: %d", code)
	}
	if code, _ := c.do("DELETE", "/api/v1/hosts/nope", nil, ""); code != 404 {
		t.Fatalf("unknown host: %d", code)
	}
	if code, _ := c.do("DELETE", "/api/v1/hosts/gone", nil, ""); code != 204 {
		t.Fatalf("delete: %d", code)
	}
	_, body := c.do("GET", "/api/v1/hosts", nil, "")
	hosts := body["hosts"].([]any)
	if len(hosts) != 1 || hosts[0].(map[string]any)["name"] != "live" {
		t.Fatalf("hosts after delete: %v", hosts)
	}
	_, series := c.do("GET", "/api/v1/series?metric=cpu_usage_percent&range=24h&host=gone", nil, "")
	if s, _ := series["series"].([]any); len(s) != 0 {
		t.Fatalf("history kept: %v", s)
	}
}

func TestOfflineAfterFollowsInterval(t *testing.T) {
	l := NewLive()
	now := time.Unix(1_800_000_000, 0)
	l.now = func() time.Time { return now }
	l.Apply("agent", metrics.Batch{Timestamp: now.Unix() - 40}, 0)
	l.Apply("nas", metrics.Batch{Timestamp: now.Unix() - 100}, 60*time.Second)
	l.Apply("slow", metrics.Batch{Timestamp: now.Unix() - 200}, 60*time.Second)
	got := map[string]bool{}
	for _, h := range l.Snapshot() {
		got[h.Name] = h.Online
	}
	if got["agent"] || !got["nas"] || got["slow"] {
		t.Errorf("online: %v (agent after 35 s, a 60 s integration after two missed polls)", got)
	}
}
