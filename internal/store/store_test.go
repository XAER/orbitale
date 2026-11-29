package store

import (
	"context"
	"math"
	"path/filepath"
	"testing"
	"time"

	"github.com/XAER/orbitale/internal/metrics"
)

func open(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

var ret = Retention{Raw: 48 * time.Hour, Minute: 30 * 24 * time.Hour, Hour: 365 * 24 * time.Hour}

func TestInsertAndQueryRaw(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	base := int64(1_800_000_000)
	for i := int64(0); i < 6; i++ {
		err := s.Insert(ctx, "pve-01", metrics.HostInfo{Hostname: "pve-01"}, base+i*10, []metrics.Sample{
			{Metric: metrics.CPUUsagePercent, Value: float64(10 + i)},
			{Metric: metrics.NetRxBitsSec, Labels: map[string]string{"iface": "eth0"}, Value: 1},
			{Metric: metrics.NetRxBitsSec, Labels: map[string]string{"iface": "eth1"}, Value: 2},
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.Query(ctx, "pve-01", metrics.CPUUsagePercent, nil, base, base+100, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || len(got[0].Points) != 6 {
		t.Fatalf("want 1 series with 6 points, got %+v", got)
	}
	if got[0].Points[5].V != 15 {
		t.Fatalf("last value = %v, want 15", got[0].Points[5].V)
	}

	net, err := s.Query(ctx, "pve-01", metrics.NetRxBitsSec, map[string]string{"iface": "eth1"}, base, base+100, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(net) != 1 || net[0].Labels["iface"] != "eth1" || net[0].Points[0].V != 2 {
		t.Fatalf("label filter failed: %+v", net)
	}

	hosts, err := s.Hosts(ctx)
	if err != nil || len(hosts) != 1 || hosts[0].LastSeen != base+50 {
		t.Fatalf("hosts = %+v, err = %v", hosts, err)
	}
}

func TestRollupAggregatesAndIsIdempotent(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	// Two full minutes of 10 s samples, values 0..11.
	start := int64(1_800_000_000) - int64(1_800_000_000)%3600
	for i := int64(0); i < 12; i++ {
		if err := s.Insert(ctx, "h", metrics.HostInfo{}, start+i*10, []metrics.Sample{{Metric: "x", Value: float64(i)}}); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Unix(start+3600+5, 0) // past the first hour, so 1h rolls up too
	for i := 0; i < 2; i++ {
		if err := s.Rollup(ctx, now, ret); err != nil {
			t.Fatal(err)
		}
	}
	m, err := s.Query(ctx, "h", "x", nil, start, start+3600, ResMinute)
	if err != nil {
		t.Fatal(err)
	}
	if len(m) != 1 || len(m[0].Points) != 2 {
		t.Fatalf("want 2 minute points, got %+v", m)
	}
	p := m[0].Points[0]
	if p.V != 2.5 || p.Min != 0 || p.Max != 5 {
		t.Fatalf("first minute = %+v, want avg 2.5 min 0 max 5", p)
	}
	h, err := s.Query(ctx, "h", "x", nil, start, start+3600, ResHour)
	if err != nil {
		t.Fatal(err)
	}
	if len(h) != 1 || len(h[0].Points) != 1 || math.Abs(h[0].Points[0].V-5.5) > 1e-9 || h[0].Points[0].Max != 11 {
		t.Fatalf("hour = %+v, want avg 5.5 max 11", h)
	}
}

func TestRetentionDropsOldRaw(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	old := int64(1_800_000_000)
	if err := s.Insert(ctx, "h", metrics.HostInfo{}, old, []metrics.Sample{{Metric: "x", Value: 1}}); err != nil {
		t.Fatal(err)
	}
	if err := s.Rollup(ctx, time.Unix(old, 0).Add(49*time.Hour), ret); err != nil {
		t.Fatal(err)
	}
	got, err := s.Query(ctx, "h", "x", nil, old-10, old+10, ResRaw)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("raw sample should be gone, got %+v", got)
	}
}

func TestPickResolution(t *testing.T) {
	cases := map[time.Duration]Resolution{
		time.Hour:          ResRaw,
		24 * time.Hour:     ResMinute,
		30 * 24 * time.Hour: ResHour,
	}
	for span, want := range cases {
		if got := PickResolution(span); got != want {
			t.Errorf("PickResolution(%v) = %v, want %v", span, got, want)
		}
	}
}
