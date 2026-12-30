// Package agent collects host metrics and pushes them to the server.
package agent

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/load"
	"github.com/shirou/gopsutil/v4/mem"
	gnet "github.com/shirou/gopsutil/v4/net"
	"github.com/shirou/gopsutil/v4/sensors"

	"github.com/XAER/orbitale/internal/metrics"
)

// Version is set at build time.
var Version = "dev"

// Collector reads host metrics. Rates are computed between two calls, so the
// first call reports no network or disk rates.
type Collector struct {
	Hostname     string // overrides the detected hostname when set
	DockerSocket string // empty disables container counting
	// TopProcesses is how many of the busiest processes to report each
	// round (0 disables it).
	TopProcesses int

	prevAt   time.Time
	prevNet  map[string]gnet.IOCountersStat
	prevDisk map[string]disk.IOCountersStat
	docker   *http.Client
	procs    *procTracker
	// containers maps Docker container ids to names, refreshed every round.
	containers map[string]string
}

// skipIface filters virtual interfaces that would double count traffic.
func skipIface(name string) bool {
	for _, p := range []string{"lo", "veth", "docker", "br-", "virbr", "fwbr", "fwpr", "fwln", "tap", "vmbr0v"} {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

// skipFS filters pseudo and read-only image filesystems.
func skipFS(p disk.PartitionStat) bool {
	return skipFSOn(runtime.GOOS, p)
}

func skipFSOn(goos string, p disk.PartitionStat) bool {
	if goos == "darwin" {
		// macOS mounts many system volumes that share the space of "/", plus
		// devfs (always 100% full) and simulator images: keep only the root
		// and writable volumes under /Volumes.
		if p.Mountpoint == "/" {
			return false
		}
		return !strings.HasPrefix(p.Mountpoint, "/Volumes/") || slices.Contains(p.Opts, "ro")
	}
	switch p.Fstype {
	case "tmpfs", "devtmpfs", "overlay", "squashfs", "proc", "sysfs", "cgroup", "cgroup2", "nsfs", "autofs", "fuse.lxcfs", "efivarfs":
		return true
	}
	return strings.HasPrefix(p.Mountpoint, "/snap/") || strings.HasPrefix(p.Mountpoint, "/var/lib/docker/") ||
		strings.HasPrefix(p.Mountpoint, "/boot/efi")
}

// HostInfo returns static information about the machine.
func (c *Collector) HostInfo(ctx context.Context) metrics.HostInfo {
	info := metrics.HostInfo{Arch: runtime.GOARCH, AgentVersion: Version}
	if hi, err := host.InfoWithContext(ctx); err == nil {
		info.Hostname = hi.Hostname
		info.OS = hi.OS
		info.Platform = hi.Platform
		info.PlatformVer = hi.PlatformVersion
		info.Kernel = hi.KernelVersion
		info.BootTime = int64(hi.BootTime)
	}
	if n, err := cpu.CountsWithContext(ctx, true); err == nil {
		info.CPUs = n
	}
	if vm, err := mem.VirtualMemoryWithContext(ctx); err == nil {
		info.MemTotalBytes = vm.Total
	}
	if c.Hostname != "" {
		info.Hostname = c.Hostname
	}
	return info
}

// Collect reads one round of samples. Individual sources that fail are
// skipped, so one broken sensor never blanks the whole host.
func (c *Collector) Collect(ctx context.Context) []metrics.Sample {
	now := time.Now()
	var out []metrics.Sample
	add := func(m string, v float64, labels map[string]string) {
		out = append(out, metrics.Sample{Metric: m, Value: v, Labels: labels})
	}

	// Percent with interval 0 compares against the previous call.
	if p, err := cpu.PercentWithContext(ctx, 0, false); err == nil && len(p) == 1 && !c.prevAt.IsZero() {
		add(metrics.CPUUsagePercent, p[0], nil)
	}
	if l, err := load.AvgWithContext(ctx); err == nil {
		add(metrics.Load1, l.Load1, nil)
	}
	if vm, err := mem.VirtualMemoryWithContext(ctx); err == nil {
		add(metrics.MemUsedBytes, float64(vm.Used), nil)
		add(metrics.MemUsedPercent, vm.UsedPercent, nil)
	}
	if sw, err := mem.SwapMemoryWithContext(ctx); err == nil {
		add(metrics.SwapUsedBytes, float64(sw.Used), nil)
	}
	if up, err := host.UptimeWithContext(ctx); err == nil {
		add(metrics.UptimeSeconds, float64(up), nil)
	}

	if parts, err := disk.PartitionsWithContext(ctx, false); err == nil {
		seen := map[string]bool{}
		for _, p := range parts {
			if skipFS(p) || seen[p.Device] {
				continue
			}
			seen[p.Device] = true
			u, err := disk.UsageWithContext(ctx, p.Mountpoint)
			if err != nil || u.Total == 0 {
				continue
			}
			l := map[string]string{"mount": p.Mountpoint}
			add(metrics.DiskUsedBytes, float64(u.Used), l)
			add(metrics.DiskTotalBytes, float64(u.Total), l)
			add(metrics.DiskUsedPercent, u.UsedPercent, l)
		}
	}

	elapsed := now.Sub(c.prevAt).Seconds()
	if io, err := disk.IOCountersWithContext(ctx); err == nil {
		if c.prevDisk != nil && elapsed > 0 {
			for name, cur := range io {
				prev, ok := c.prevDisk[name]
				if !ok || strings.HasPrefix(name, "loop") || strings.HasPrefix(name, "ram") {
					continue
				}
				l := map[string]string{"device": name}
				add(metrics.DiskReadBytesSec, rate(cur.ReadBytes, prev.ReadBytes, elapsed), l)
				add(metrics.DiskWriteBytesSec, rate(cur.WriteBytes, prev.WriteBytes, elapsed), l)
			}
		}
		c.prevDisk = io
	}

	if nics, err := gnet.IOCountersWithContext(ctx, true); err == nil {
		cur := map[string]gnet.IOCountersStat{}
		for _, n := range nics {
			if skipIface(n.Name) {
				continue
			}
			cur[n.Name] = n
			if prev, ok := c.prevNet[n.Name]; ok && elapsed > 0 {
				l := map[string]string{"iface": n.Name}
				add(metrics.NetRxBitsSec, 8*rate(n.BytesRecv, prev.BytesRecv, elapsed), l)
				add(metrics.NetTxBitsSec, 8*rate(n.BytesSent, prev.BytesSent, elapsed), l)
			}
		}
		c.prevNet = cur
	}

	if temps, err := sensors.TemperaturesWithContext(ctx); err == nil || len(temps) > 0 {
		for _, t := range temps {
			if t.Temperature <= 0 || t.Temperature > 150 {
				continue
			}
			add(metrics.TempCelsius, t.Temperature, map[string]string{"sensor": t.SensorKey})
		}
	}

	if n, ok := c.runningContainers(ctx); ok {
		add(metrics.ContainersRunning, float64(n), nil)
	}

	if c.TopProcesses > 0 {
		if c.procs == nil {
			c.procs = newProcTracker()
		}
		out = append(out, procSamples(c.procs.Sample(c.TopProcesses), c.containers)...)
	}

	c.prevAt = now
	return out
}

// rate returns a per-second rate, treating counter resets as zero.
func rate(cur, prev uint64, seconds float64) float64 {
	if cur < prev {
		return 0
	}
	return float64(cur-prev) / seconds
}

// runningContainers asks the Docker Engine API over its unix socket.
func (c *Collector) runningContainers(ctx context.Context) (int, bool) {
	if c.DockerSocket == "" {
		return 0, false
	}
	if _, err := os.Stat(c.DockerSocket); err != nil {
		return 0, false
	}
	if c.docker == nil {
		sock := c.DockerSocket
		c.docker = &http.Client{
			Timeout: 3 * time.Second,
			Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, "unix", sock)
			}},
		}
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://docker/containers/json", nil)
	resp, err := c.docker.Do(req)
	if err != nil {
		return 0, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, false
	}
	var list []struct {
		ID    string   `json:"Id"`
		Names []string `json:"Names"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		return 0, false
	}
	names := make(map[string]string, len(list))
	for _, ct := range list {
		if len(ct.Names) > 0 {
			names[ct.ID] = strings.TrimPrefix(ct.Names[0], "/")
		}
	}
	c.containers = names
	return len(list), true
}
