// Package metrics defines the wire format shared by the agent and the server.
package metrics

import (
	"sort"
	"strings"
)

// Sample is a single numeric observation of one metric.
type Sample struct {
	Metric string            `json:"m"`
	Labels map[string]string `json:"l,omitempty"`
	Value  float64           `json:"v"`
}

// HostInfo describes the machine an agent runs on. It changes rarely.
type HostInfo struct {
	Hostname      string `json:"hostname"`
	OS            string `json:"os"`
	Platform      string `json:"platform"`
	PlatformVer   string `json:"platformVersion"`
	Kernel        string `json:"kernel"`
	Arch          string `json:"arch"`
	CPUs          int    `json:"cpus"`
	MemTotalBytes uint64 `json:"memTotalBytes"`
	BootTime      int64  `json:"bootTime"`
	AgentVersion  string `json:"agentVersion"`
	// Source is empty for agents, or the integration type (e.g. "proxmox")
	// for hosts that an integration reports.
	Source string `json:"source,omitempty"`
}

// Batch is what an agent pushes to the server on every tick.
type Batch struct {
	Host      HostInfo `json:"host"`
	Timestamp int64    `json:"ts"` // unix seconds
	Samples   []Sample `json:"samples"`
}

// Metric names produced by the agent. Kept in one place so server and UI
// agree on spelling.
const (
	CPUUsagePercent   = "cpu_usage_percent"
	Load1             = "load1"
	MemUsedBytes      = "mem_used_bytes"
	MemUsedPercent    = "mem_used_percent"
	SwapUsedBytes     = "swap_used_bytes"
	DiskUsedBytes     = "disk_used_bytes"
	DiskTotalBytes    = "disk_total_bytes"
	DiskUsedPercent   = "disk_used_percent"
	DiskReadBytesSec  = "disk_read_bytes_per_sec"
	DiskWriteBytesSec = "disk_write_bytes_per_sec"
	NetRxBitsSec      = "net_rx_bits_per_sec"
	NetTxBitsSec      = "net_tx_bits_per_sec"
	TempCelsius       = "temp_celsius"
	UptimeSeconds     = "uptime_seconds"
	ContainersRunning = "containers_running"
	// ProcCPUPercent is one process group's share of the whole machine's
	// CPU, labelled "proc" (program name) and "container" when it runs in
	// one. Only the busiest groups are sent.
	ProcCPUPercent = "proc_cpu_percent"

	// Guest metrics (VMs and containers reported by an integration) carry a
	// "guest" label with the guest id and are stored under the guest's node.
	GuestCPUPercent    = "guest_cpu_usage_percent"
	GuestMemUsedBytes  = "guest_mem_used_bytes"
	GuestMemPercent    = "guest_mem_used_percent"
	GuestNetRxBitsSec  = "guest_net_rx_bits_per_sec"
	GuestNetTxBitsSec  = "guest_net_tx_bits_per_sec"
	GuestDiskUsedBytes = "guest_disk_used_bytes"
)

// LabelKey returns a canonical, order-independent string for a label set,
// suitable as a map key or a unique column value.
func LabelKey(labels map[string]string) string {
	if len(labels) == 0 {
		return ""
	}
	keys := make([]string, 0, len(labels))
	for k := range labels {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for i, k := range keys {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(k)
		b.WriteByte('=')
		b.WriteString(labels[k])
	}
	return b.String()
}

// ParseLabelKey is the inverse of LabelKey.
func ParseLabelKey(s string) map[string]string {
	if s == "" {
		return nil
	}
	out := map[string]string{}
	for _, part := range strings.Split(s, ",") {
		k, v, ok := strings.Cut(part, "=")
		if ok {
			out[k] = v
		}
	}
	return out
}
