// Package unraid reads an Unraid server through its GraphQL API (built in
// since Unraid 7.2, a plugin before) with an API key: system, array and pool
// disks, and Docker containers.
package unraid

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/XAER/orbitale/internal/integrations"
	"github.com/XAER/orbitale/internal/integrations/dockerapi"
	"github.com/XAER/orbitale/internal/metrics"
)

// Type is the integration type id.
const Type = "unraid"

func init() {
	integrations.Register(Definition())
}

// Definition describes the settings shown in the wizard.
func Definition() integrations.Definition {
	fields := integrations.TLSFields("http://192.168.1.7")
	fields = append(fields[:1], append([]integrations.Field{
		{Key: "api_key", Type: integrations.FieldSecret, Required: true},
	}, fields[1:]...)...)
	return integrations.Definition{
		Type:            Type,
		Name:            "Unraid",
		Category:        integrations.CategoryStorage,
		Icon:            "unraid",
		Fields:          fields,
		DefaultInterval: 30 * time.Second,
		New:             New,
	}
}

// Client polls one Unraid server.
type Client struct {
	api      *integrations.API
	instance string
	now      func() time.Time
}

// New validates settings and builds a client.
func New(instance string, s integrations.Settings) (integrations.Instance, error) {
	api, err := integrations.NewAPI(s, "http://192.168.1.7", 15*time.Second)
	if err != nil {
		return nil, err
	}
	key := strings.TrimSpace(s.String("api_key"))
	if key == "" {
		return nil, &integrations.FieldError{Field: "api_key", Reason: "required"}
	}
	api.Header.Set("x-api-key", key)
	api.Header.Set("Accept", "application/json")
	return &Client{api: api, instance: instance, now: time.Now}, nil
}

// num accepts GraphQL BigInt values, which may come as numbers or strings,
// and null.
type num float64

func (n *num) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	if s == "null" || s == "" || s == "NaN" {
		*n = 0
		return nil
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return nil // unknown format: treat as missing rather than fail the poll
	}
	*n = num(f)
	return nil
}

// query runs a GraphQL query and decodes "data" into out.
func (c *Client) query(ctx context.Context, q string, out any) error {
	var resp struct {
		Data   json.RawMessage `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	err := c.api.PostJSON(ctx, "/graphql", map[string]string{"query": q}, &resp)
	var he *integrations.HTTPError
	if errors.As(err, &he) {
		switch he.Status {
		case http.StatusUnauthorized, http.StatusForbidden:
			return &integrations.FieldError{Field: "api_key", Reason: "Unraid rejected the API key"}
		case http.StatusNotFound:
			return errors.New("/graphql not found: Orbitale needs Unraid 7.2 or later, or the Unraid Connect plugin")
		}
		return fmt.Errorf("Unraid returned %w", he)
	}
	if err != nil {
		return err
	}
	if len(resp.Errors) > 0 {
		msg := resp.Errors[0].Message
		if strings.Contains(strings.ToLower(msg), "forbidden") || strings.Contains(strings.ToLower(msg), "permission") {
			return fmt.Errorf("%s: give the API key the Viewer role", msg)
		}
		return errors.New(msg)
	}
	return json.Unmarshal(resp.Data, out)
}

const coreQuery = `query {
  info { os { hostname release uptime } cpu { brand cores threads } }
  vars { name version }
  array {
    state
    capacity { kilobytes { total used free } }
    parityCheckStatus { status running progress errors }
    disks { id name device size status temp type fsSize fsUsed fsFree fsType numErrors }
    parities { id name device size status temp type numErrors }
    caches { id name device size status temp type fsSize fsUsed fsFree fsType numErrors }
  }
}`

const metricsQuery = `query { metrics { cpu { percentTotal } memory { total used percentTotal } } }`

const dockerQuery = `query { docker { containers { id names image state status created } } }`

type arrayDisk struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Device    string `json:"device"`
	Size      num    `json:"size"` // KiB
	Status    string `json:"status"`
	Temp      *num   `json:"temp"`
	Type      string `json:"type"`
	FSSize    num    `json:"fsSize"` // KiB
	FSUsed    num    `json:"fsUsed"`
	FSType    string `json:"fsType"`
	NumErrors num    `json:"numErrors"`
}

type core struct {
	Info struct {
		OS struct {
			Hostname string `json:"hostname"`
			Release  string `json:"release"`
			Uptime   string `json:"uptime"` // boot time, ISO 8601
		} `json:"os"`
		CPU struct {
			Brand   string `json:"brand"`
			Cores   int    `json:"cores"`
			Threads int    `json:"threads"`
		} `json:"cpu"`
	} `json:"info"`
	Vars struct {
		Name    string `json:"name"`
		Version string `json:"version"`
	} `json:"vars"`
	Array struct {
		State    string `json:"state"`
		Capacity struct {
			Kilobytes struct {
				Total num `json:"total"`
				Used  num `json:"used"`
			} `json:"kilobytes"`
		} `json:"capacity"`
		Parity struct {
			Status   string `json:"status"`
			Running  bool   `json:"running"`
			Progress num    `json:"progress"`
			Errors   num    `json:"errors"`
		} `json:"parityCheckStatus"`
		Disks    []arrayDisk `json:"disks"`
		Parities []arrayDisk `json:"parities"`
		Caches   []arrayDisk `json:"caches"`
	} `json:"array"`
}

type metricsData struct {
	Metrics struct {
		CPU struct {
			PercentTotal *float64 `json:"percentTotal"`
		} `json:"cpu"`
		Memory struct {
			Total        num      `json:"total"`
			Used         num      `json:"used"`
			PercentTotal *float64 `json:"percentTotal"`
		} `json:"memory"`
	} `json:"metrics"`
}

type dockerData struct {
	Docker struct {
		Containers []struct {
			ID      string   `json:"id"`
			Names   []string `json:"names"`
			Image   string   `json:"image"`
			State   string   `json:"state"`
			Status  string   `json:"status"`
			Created num      `json:"created"`
		} `json:"containers"`
	} `json:"docker"`
}

// Test reads the server name, version and disk count.
func (c *Client) Test(ctx context.Context) (integrations.TestResult, error) {
	var d core
	if err := c.query(ctx, coreQuery, &d); err != nil {
		return integrations.TestResult{}, err
	}
	disks := 0
	for _, x := range append(append(append([]arrayDisk{}, d.Array.Disks...), d.Array.Parities...), d.Array.Caches...) {
		if x.Status != "DISK_NP" {
			disks++
		}
	}
	return integrations.TestResult{
		Summary: strings.TrimSpace(fmt.Sprintf("Unraid %s on %s", d.Vars.Version, hostName(d))),
		Counts:  map[string]int{"disks": disks},
	}, nil
}

func hostName(d core) string {
	for _, n := range []string{d.Vars.Name, d.Info.OS.Hostname} {
		if strings.TrimSpace(n) != "" {
			return strings.TrimSpace(n)
		}
	}
	return "unraid"
}

// Poll reads the system, array and pools, and containers.
func (c *Client) Poll(ctx context.Context) (integrations.Result, error) {
	var d core
	if err := c.query(ctx, coreQuery, &d); err != nil {
		return integrations.Result{}, err
	}
	var res integrations.Result
	var m metricsData
	metricsErr := c.query(ctx, metricsQuery, &m)
	if metricsErr != nil {
		res.Warnings = append(res.Warnings, "CPU and memory unavailable: "+metricsErr.Error())
	}

	host := hostName(d)
	now := c.now()
	ts := now.Unix()
	var samples []metrics.Sample
	boot := int64(0)
	if t, err := time.Parse(time.RFC3339, d.Info.OS.Uptime); err == nil {
		boot = t.Unix()
		samples = append(samples, metrics.Sample{Metric: metrics.UptimeSeconds, Value: float64(ts - boot)})
	}
	memTotal := float64(m.Metrics.Memory.Total)
	if metricsErr == nil {
		if p := m.Metrics.CPU.PercentTotal; p != nil {
			samples = append(samples, metrics.Sample{Metric: metrics.CPUUsagePercent, Value: *p})
		}
		if memTotal > 0 {
			used := float64(m.Metrics.Memory.Used)
			pct := used / memTotal * 100
			if p := m.Metrics.Memory.PercentTotal; p != nil {
				pct = *p
			}
			samples = append(samples,
				metrics.Sample{Metric: metrics.MemUsedBytes, Value: used},
				metrics.Sample{Metric: metrics.MemUsedPercent, Value: pct},
			)
		}
	}

	storage := integrations.Storage{Host: host, Instance: c.instance, Source: Type, Volumes: []integrations.StorageVolume{}, Disks: []integrations.StorageDisk{}}
	total, used := float64(d.Array.Capacity.Kilobytes.Total)*1024, float64(d.Array.Capacity.Kilobytes.Used)*1024
	parity := 0
	for _, p := range d.Array.Parities {
		if p.Status != "DISK_NP" {
			parity++
		}
	}
	array := integrations.StorageVolume{ID: "array", Name: "Array", Status: arrayStatus(d.Array.State), UsedBytes: used, TotalBytes: total}
	if parity > 0 {
		array.RAID = fmt.Sprintf("%d× PARITY", parity)
	}
	storage.Volumes = append(storage.Volumes, array)
	if total > 0 {
		samples = append(samples, diskSamples("/mnt/user", used, total)...)
	}
	for _, x := range d.Array.Caches {
		if x.Status == "DISK_NP" || x.FSSize <= 0 {
			continue
		}
		t, u := float64(x.FSSize)*1024, float64(x.FSUsed)*1024
		storage.Volumes = append(storage.Volumes, integrations.StorageVolume{
			ID: "pool-" + x.Name, Name: x.Name, Status: diskStatus(x), FS: x.FSType, UsedBytes: u, TotalBytes: t,
		})
		samples = append(samples, diskSamples("/mnt/"+x.Name, u, t)...)
	}
	for _, group := range [][]arrayDisk{d.Array.Parities, d.Array.Disks, d.Array.Caches} {
		for _, x := range group {
			if x.Status == "DISK_NP" {
				continue // empty slot
			}
			sd := integrations.StorageDisk{ID: x.ID, Name: x.Name, Model: x.Device, Status: diskStatus(x), SizeBytes: float64(x.Size) * 1024}
			if x.Temp != nil && *x.Temp > 0 {
				t := float64(*x.Temp)
				sd.TempC = &t
				samples = append(samples, metrics.Sample{Metric: metrics.TempCelsius, Labels: map[string]string{"sensor": x.Name}, Value: t})
			}
			storage.Disks = append(storage.Disks, sd)
		}
	}
	if d.Array.Parity.Running {
		res.Warnings = append(res.Warnings, fmt.Sprintf("parity check running: %.0f%%", float64(d.Array.Parity.Progress)))
	} else if d.Array.Parity.Errors > 0 {
		res.Warnings = append(res.Warnings, fmt.Sprintf("the last parity check found %.0f errors", float64(d.Array.Parity.Errors)))
	}

	var dk dockerData
	if err := c.query(ctx, dockerQuery, &dk); err != nil {
		res.Warnings = append(res.Warnings, "containers unavailable: "+err.Error())
	} else {
		res.Containers = []integrations.Container{}
		for _, x := range dk.Docker.Containers {
			name := dockerapi.ShortID(x.ID)
			if len(x.Names) > 0 {
				name = strings.TrimPrefix(x.Names[0], "/")
			}
			res.Containers = append(res.Containers, integrations.Container{
				ID: c.instance + "/" + dockerapi.ShortID(x.ID), Name: name, Image: x.Image,
				State: strings.ToLower(x.State), Status: x.Status, Health: dockerapi.Health(x.Status),
				Environment: host, Created: int64(x.Created), Source: Type, Instance: c.instance,
			})
		}
		dockerapi.Sort(res.Containers)
	}

	cpus := d.Info.CPU.Threads
	if cpus == 0 {
		cpus = d.Info.CPU.Cores
	}
	res.Hosts = []integrations.HostBatch{{Name: host, Batch: metrics.Batch{
		Host: metrics.HostInfo{
			Hostname: host, OS: "linux", Platform: "Unraid", PlatformVer: d.Vars.Version, Kernel: d.Info.OS.Release,
			CPUs: cpus, MemTotalBytes: uint64(memTotal), BootTime: boot, Source: Type,
		},
		Timestamp: ts,
		Samples:   samples,
	}}}
	sort.SliceStable(storage.Volumes[1:], func(i, j int) bool { return storage.Volumes[1+i].Name < storage.Volumes[1+j].Name })
	res.Storage = []integrations.Storage{storage}
	return res, nil
}

func diskSamples(mount string, used, total float64) []metrics.Sample {
	l := map[string]string{"mount": mount}
	return []metrics.Sample{
		{Metric: metrics.DiskUsedBytes, Labels: l, Value: used},
		{Metric: metrics.DiskTotalBytes, Labels: l, Value: total},
		{Metric: metrics.DiskUsedPercent, Labels: l, Value: used / total * 100},
	}
}

// arrayStatus maps the array state to the words the storage panel knows.
func arrayStatus(state string) string {
	switch state {
	case "STARTED":
		return "normal"
	case "STOPPED":
		return "not_use"
	case "":
		return ""
	}
	return strings.ToLower(state)
}

// diskStatus maps Unraid's disk states. Read errors on a disk that is
// otherwise fine need attention, as in Unraid's own dashboard.
func diskStatus(x arrayDisk) string {
	switch x.Status {
	case "DISK_OK":
		if x.NumErrors > 0 {
			return "attention"
		}
		return "normal"
	case "DISK_NEW", "DISK_DSBL_NEW":
		return "warning"
	case "DISK_DSBL", "DISK_INVALID", "DISK_WRONG", "DISK_NP_MISSING", "DISK_NP_DSBL":
		return "failing"
	case "":
		return ""
	}
	return strings.ToLower(strings.TrimPrefix(x.Status, "DISK_"))
}
