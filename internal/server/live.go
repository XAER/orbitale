package server

import (
	"sort"
	"sync"
	"time"

	"github.com/XAER/orbitale/internal/metrics"
)

// OfflineAfter is how long a host may stay silent before it counts as offline.
const OfflineAfter = 35 * time.Second

// Disk is the latest usage of one mount point.
type Disk struct {
	Mount       string  `json:"mount"`
	UsedBytes   float64 `json:"usedBytes"`
	TotalBytes  float64 `json:"totalBytes"`
	UsedPercent float64 `json:"usedPercent"`
}

// HostSnapshot is the current state of a host, as the UI shows it.
type HostSnapshot struct {
	Name           string           `json:"name"`
	Info           metrics.HostInfo `json:"info"`
	LastSeen       int64            `json:"lastSeen"`
	Online         bool             `json:"online"`
	CPUPercent     float64          `json:"cpuPercent"`
	Load1          float64          `json:"load1"`
	MemUsedBytes   float64          `json:"memUsedBytes"`
	MemUsedPercent float64          `json:"memUsedPercent"`
	SwapUsedBytes  float64          `json:"swapUsedBytes"`
	NetRxBitsSec   float64          `json:"netRxBitsPerSec"`
	NetTxBitsSec   float64          `json:"netTxBitsPerSec"`
	TempMaxCelsius *float64         `json:"tempMaxCelsius,omitempty"`
	UptimeSeconds  float64          `json:"uptimeSeconds"`
	Containers     *float64         `json:"containersRunning,omitempty"`
	Disks          []Disk           `json:"disks"`
	// OfflineAfterS is how many seconds of silence make this host offline:
	// longer for integrations that poll less often than agents push.
	OfflineAfterS int64 `json:"offlineAfterSeconds"`
	// NoCPU and NoMem mark hosts whose source does not report usage (e.g.
	// TrueNAS), so the UI shows a dash instead of 0.
	NoCPU bool `json:"noCpu,omitempty"`
	NoMem bool `json:"noMem,omitempty"`
}

// offlineAfter is the silence that makes a host polled every interval
// offline: two missed polls plus slack, never less than for agents.
func offlineAfter(interval time.Duration) int64 {
	return int64(max(OfflineAfter, 2*interval+10*time.Second).Seconds())
}

// Live holds the latest batch per host in memory, so snapshots never hit
// the database.
type Live struct {
	mu    sync.RWMutex
	hosts map[string]*HostSnapshot
	now   func() time.Time
}

// NewLive returns an empty live state.
func NewLive() *Live {
	return &Live{hosts: map[string]*HostSnapshot{}, now: time.Now}
}

// Seed registers a host known from the database, before it pushes again.
func (l *Live) Seed(name string, info metrics.HostInfo, lastSeen int64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, ok := l.hosts[name]; !ok {
		l.hosts[name] = &HostSnapshot{Name: name, Info: info, LastSeen: lastSeen, Disks: []Disk{}, OfflineAfterS: offlineAfter(0)}
	}
}

// Apply folds a batch into the host's snapshot and returns a copy of it.
// interval is how often the host reports (0 for agents).
func (l *Live) Apply(name string, b metrics.Batch, interval time.Duration) HostSnapshot {
	snap := HostSnapshot{Name: name, Info: b.Host, LastSeen: b.Timestamp, Disks: []Disk{}, OfflineAfterS: offlineAfter(interval), NoCPU: true, NoMem: true}
	disks := map[string]*Disk{}
	disk := func(mount string) *Disk {
		d, ok := disks[mount]
		if !ok {
			d = &Disk{Mount: mount}
			disks[mount] = d
		}
		return d
	}
	for _, s := range b.Samples {
		switch s.Metric {
		case metrics.CPUUsagePercent:
			snap.CPUPercent, snap.NoCPU = s.Value, false
		case metrics.Load1:
			snap.Load1 = s.Value
		case metrics.MemUsedBytes:
			snap.MemUsedBytes, snap.NoMem = s.Value, false
		case metrics.MemUsedPercent:
			snap.MemUsedPercent = s.Value
		case metrics.SwapUsedBytes:
			snap.SwapUsedBytes = s.Value
		case metrics.NetRxBitsSec:
			snap.NetRxBitsSec += s.Value
		case metrics.NetTxBitsSec:
			snap.NetTxBitsSec += s.Value
		case metrics.UptimeSeconds:
			snap.UptimeSeconds = s.Value
		case metrics.TempCelsius:
			if snap.TempMaxCelsius == nil || s.Value > *snap.TempMaxCelsius {
				v := s.Value
				snap.TempMaxCelsius = &v
			}
		case metrics.ContainersRunning:
			v := s.Value
			snap.Containers = &v
		case metrics.DiskUsedBytes:
			disk(s.Labels["mount"]).UsedBytes = s.Value
		case metrics.DiskTotalBytes:
			disk(s.Labels["mount"]).TotalBytes = s.Value
		case metrics.DiskUsedPercent:
			disk(s.Labels["mount"]).UsedPercent = s.Value
		}
	}
	for _, d := range disks {
		snap.Disks = append(snap.Disks, *d)
	}
	sort.Slice(snap.Disks, func(i, j int) bool { return snap.Disks[i].Mount < snap.Disks[j].Mount })

	l.mu.Lock()
	l.hosts[name] = &snap
	l.mu.Unlock()
	snap.Online = true
	return snap
}

// Snapshot returns all hosts, sorted by name, with Online computed now.
func (l *Live) Snapshot() []HostSnapshot {
	l.mu.RLock()
	defer l.mu.RUnlock()
	now := l.now().Unix()
	out := make([]HostSnapshot, 0, len(l.hosts))
	for _, h := range l.hosts {
		c := *h
		c.Online = now-c.LastSeen <= c.OfflineAfterS
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Forget drops a host from the live state.
func (l *Live) Forget(name string) {
	l.mu.Lock()
	delete(l.hosts, name)
	l.mu.Unlock()
}
