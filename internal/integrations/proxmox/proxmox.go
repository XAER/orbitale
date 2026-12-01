// Package proxmox reads nodes, VMs and LXC containers from the Proxmox VE
// API with a read-only API token (role PVEAuditor is enough).
package proxmox

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/XAER/orbitale/internal/integrations"
	"github.com/XAER/orbitale/internal/metrics"
)

// Type is the integration type id.
const Type = "proxmox"

func init() {
	integrations.Register(Definition())
}

// Definition describes the settings shown in the wizard.
func Definition() integrations.Definition {
	return integrations.Definition{
		Type:     Type,
		Name:     "Proxmox VE",
		Category: integrations.CategoryVirtualization,
		Icon:     "proxmox",
		Fields: []integrations.Field{
			{Key: "url", Type: integrations.FieldURL, Required: true, Placeholder: "https://192.168.1.10:8006"},
			{Key: "token_id", Type: integrations.FieldString, Required: true, Placeholder: "orbitale@pve!dashboard"},
			{Key: "token_secret", Type: integrations.FieldSecret, Required: true, Placeholder: "xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx"},
			{Key: "insecure_tls", Type: integrations.FieldBool, Default: false},
			{Key: "tls_fingerprint", Type: integrations.FieldHidden},
		},
		DefaultInterval: 10 * time.Second,
		New:             New,
	}
}

// Client polls one Proxmox VE cluster or standalone node.
type Client struct {
	base     *url.URL
	addr     string // host:port, for certificate lookups
	auth     string
	http     *http.Client
	instance string

	mu   sync.Mutex
	prev map[string]counter // guest id -> last network counters
}

type counter struct {
	at          time.Time
	netIn, nOut float64
}

// New validates settings and builds a client for the instance id.
func New(instance string, s integrations.Settings) (integrations.Instance, error) {
	raw := strings.TrimRight(strings.TrimSpace(s.String("url")), "/")
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return nil, &integrations.FieldError{Field: "url", Reason: "must be a URL like https://192.168.1.10:8006"}
	}
	u.Path = strings.TrimSuffix(u.Path, "/api2/json")
	id := strings.TrimSpace(s.String("token_id"))
	if strings.Contains(id, "=") {
		return nil, &integrations.FieldError{Field: "token_id", Reason: "enter only the part before '=': the secret goes in its own field"}
	}
	if !strings.Contains(id, "@") || !strings.Contains(id, "!") {
		return nil, &integrations.FieldError{Field: "token_id", Reason: "must look like user@realm!tokenname"}
	}
	secret := strings.TrimSpace(s.String("token_secret"))
	if secret == "" {
		return nil, &integrations.FieldError{Field: "token_secret", Reason: "required"}
	}
	addr := u.Host
	if u.Port() == "" {
		port := "443"
		if u.Scheme == "http" {
			port = "80"
		}
		addr = net.JoinHostPort(u.Hostname(), port)
	}
	tlsOpts := integrations.TLSOptions{Fingerprint: s.String("tls_fingerprint"), Insecure: s.Bool("insecure_tls", false)}
	return &Client{
		base:     u,
		addr:     addr,
		auth:     "PVEAPIToken=" + id + "=" + secret,
		http:     integrations.NewHTTPClient(tlsOpts, 15*time.Second),
		instance: instance,
		prev:     map[string]counter{},
	}, nil
}

// apiError carries the HTTP status for friendlier messages.
type apiError struct {
	Status int
	Path   string
}

func (e *apiError) Error() string {
	switch e.Status {
	case http.StatusUnauthorized:
		return "Proxmox rejected the token: check the token ID and secret"
	case http.StatusForbidden:
		return "the token lacks permissions: add an API Token Permission on / with role PVEAuditor and Propagate for the token itself (with Privilege Separation on, the user's roles do not apply)"
	default:
		return fmt.Sprintf("Proxmox returned HTTP %d for %s", e.Status, e.Path)
	}
}

func (c *Client) get(ctx context.Context, path string, out any) error {
	u := *c.base
	p, query, _ := strings.Cut(path, "?")
	u.Path = strings.TrimRight(u.Path, "/") + "/api2/json" + p
	u.RawQuery = query
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", c.auth)
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		if c.base.Scheme == "https" {
			return integrations.ClassifyTLSError(err, c.addr)
		}
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		return &apiError{Status: resp.StatusCode, Path: path}
	}
	var env struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(&env); err != nil {
		return fmt.Errorf("decode %s: %w", path, err)
	}
	return json.Unmarshal(env.Data, out)
}

// num accepts numbers sent as JSON numbers or strings, which Proxmox mixes.
type num float64

func (n *num) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	if s == "" || s == "null" {
		*n = 0
		return nil
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return nil // unknown shapes count as zero rather than failing a poll
	}
	*n = num(f)
	return nil
}

type resource struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Node     string `json:"node"`
	VMID     num    `json:"vmid"`
	Name     string `json:"name"`
	Status   string `json:"status"`
	CPU      num    `json:"cpu"`
	MaxCPU   num    `json:"maxcpu"`
	Mem      num    `json:"mem"`
	MaxMem   num    `json:"maxmem"`
	Disk     num    `json:"disk"`
	MaxDisk  num    `json:"maxdisk"`
	NetIn    num    `json:"netin"`
	NetOut   num    `json:"netout"`
	Uptime   num    `json:"uptime"`
	Template num    `json:"template"`
	Tags     string `json:"tags"`
	Storage  string `json:"storage"`
}

type nodeStatus struct {
	CPU     num   `json:"cpu"`
	LoadAvg []num `json:"loadavg"`
	Memory  struct {
		Total num `json:"total"`
		Used  num `json:"used"`
	} `json:"memory"`
	Swap struct {
		Used num `json:"used"`
	} `json:"swap"`
	RootFS struct {
		Total num `json:"total"`
		Used  num `json:"used"`
	} `json:"rootfs"`
	Uptime     num    `json:"uptime"`
	KVersion   string `json:"kversion"`
	PVEVersion string `json:"pveversion"`
	CPUInfo    struct {
		CPUs num `json:"cpus"`
	} `json:"cpuinfo"`
	CurrentKernel struct {
		Release string `json:"release"`
		Machine string `json:"machine"`
	} `json:"current-kernel"`
}

type rrdPoint struct {
	Time   num  `json:"time"`
	NetIn  *num `json:"netin"`
	NetOut *num `json:"netout"`
}

// Test checks the version endpoint and that the token can see the cluster.
func (c *Client) Test(ctx context.Context) (integrations.TestResult, error) {
	var ver struct {
		Version string `json:"version"`
	}
	if err := c.get(ctx, "/version", &ver); err != nil {
		return integrations.TestResult{}, err
	}
	res, err := c.resources(ctx)
	if err != nil {
		return integrations.TestResult{}, err
	}
	counts := map[string]int{"nodes": 0, "vms": 0, "containers": 0}
	for _, r := range res {
		switch r.Type {
		case "node":
			counts["nodes"]++
		case "qemu":
			if r.Template == 0 {
				counts["vms"]++
			}
		case "lxc":
			if r.Template == 0 {
				counts["containers"]++
			}
		}
	}
	if counts["nodes"] == 0 {
		return integrations.TestResult{}, ErrNoNodes
	}
	// Proxmox lists nodes even to a token without any permission, so read
	// one node's status too: that needs Sys.Audit, like every poll.
	for _, r := range res {
		if r.Type == "node" && r.Status == "online" {
			var st nodeStatus
			if err := c.get(ctx, "/nodes/"+url.PathEscape(r.Node)+"/status", &st); err != nil {
				return integrations.TestResult{}, err
			}
			break
		}
	}
	return integrations.TestResult{Summary: "Proxmox VE " + ver.Version, Counts: counts}, nil
}

// ErrNoNodes usually means the token has privilege separation on and the
// role was given to the user instead of the token.
var ErrNoNodes = errors.New("the token can't see any node: give the PVEAuditor role on / to the token itself (not only the user), with Propagate")

func (c *Client) resources(ctx context.Context) ([]resource, error) {
	var res []resource
	err := c.get(ctx, "/cluster/resources", &res)
	return res, err
}

// Poll reads the cluster state: one host per online node, every guest, and
// guest series stored under their node.
func (c *Client) Poll(ctx context.Context) (integrations.Result, error) {
	res, err := c.resources(ctx)
	if err != nil {
		return integrations.Result{}, err
	}
	now := time.Now()
	ts := now.Unix()

	var out integrations.Result
	storages := map[string][]resource{}
	var nodes []resource
	for _, r := range res {
		switch r.Type {
		case "node":
			nodes = append(nodes, r)
		case "storage":
			if r.Status == "available" && r.MaxDisk > 0 && r.Storage != "local" {
				storages[r.Node] = append(storages[r.Node], r)
			}
		}
	}
	if len(nodes) == 0 {
		return out, ErrNoNodes
	}

	// Node details in parallel: one slow node must not delay the others.
	type nodeOut struct {
		batch metrics.Batch
		err   error
	}
	results := make([]nodeOut, len(nodes))
	var wg sync.WaitGroup
	for i, n := range nodes {
		if n.Status != "online" {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			b, err := c.nodeBatch(ctx, n, storages[n.Node], ts)
			results[i] = nodeOut{b, err}
		}()
	}
	wg.Wait()
	online := 0
	var firstErr error
	for i, n := range nodes {
		switch {
		case n.Status != "online":
			out.Warnings = append(out.Warnings, "node "+n.Node+" is "+n.Status)
		case results[i].err != nil:
			online++
			firstErr = cmp.Or(firstErr, results[i].err)
			out.Warnings = append(out.Warnings, "node "+n.Node+": "+results[i].err.Error())
		default:
			online++
			out.Hosts = append(out.Hosts, integrations.HostBatch{Name: n.Node, Batch: results[i].batch})
		}
	}
	// Every online node failing is an error, not a partial result.
	if online > 0 && len(out.Hosts) == 0 {
		return integrations.Result{}, fmt.Errorf("cannot read any node: %w", firstErr)
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	seen := map[string]bool{}
	samples := map[string][]metrics.Sample{}
	for _, r := range res {
		if (r.Type != "qemu" && r.Type != "lxc") || r.Template != 0 {
			continue
		}
		kind := "vm"
		if r.Type == "lxc" {
			kind = "lxc"
		}
		native := strconv.Itoa(int(r.VMID))
		g := integrations.Guest{
			ID: c.instance + "/" + kind + "/" + native, NativeID: native, Kind: kind,
			Name: r.Name, Node: r.Node, Status: r.Status, Source: Type, Instance: c.instance,
			CPUs: float64(r.MaxCPU), CPUPercent: float64(r.CPU) * 100,
			MemUsedBytes: float64(r.Mem), MemTotalBytes: float64(r.MaxMem),
			DiskUsedBytes: float64(r.Disk), DiskTotalBytes: float64(r.MaxDisk),
			UptimeSeconds: float64(r.Uptime),
		}
		if g.Name == "" {
			g.Name = kind + " " + native
		}
		if r.Tags != "" {
			g.Tags = strings.FieldsFunc(r.Tags, func(c rune) bool { return c == ';' || c == ',' || c == ' ' })
		}
		seen[g.ID] = true
		if p, ok := c.prev[g.ID]; ok && r.Status == "running" {
			dt := now.Sub(p.at).Seconds()
			if dt > 0 && float64(r.NetIn) >= p.netIn && float64(r.NetOut) >= p.nOut {
				g.NetRxBitsSec = (float64(r.NetIn) - p.netIn) * 8 / dt
				g.NetTxBitsSec = (float64(r.NetOut) - p.nOut) * 8 / dt
			}
		}
		c.prev[g.ID] = counter{at: now, netIn: float64(r.NetIn), nOut: float64(r.NetOut)}
		out.Guests = append(out.Guests, g)

		if r.Status == "running" {
			l := map[string]string{"guest": g.ID}
			ss := []metrics.Sample{
				{Metric: metrics.GuestCPUPercent, Labels: l, Value: g.CPUPercent},
				{Metric: metrics.GuestMemUsedBytes, Labels: l, Value: g.MemUsedBytes},
				{Metric: metrics.GuestNetRxBitsSec, Labels: l, Value: g.NetRxBitsSec},
				{Metric: metrics.GuestNetTxBitsSec, Labels: l, Value: g.NetTxBitsSec},
			}
			if g.MemTotalBytes > 0 {
				ss = append(ss, metrics.Sample{Metric: metrics.GuestMemPercent, Labels: l, Value: g.MemUsedBytes / g.MemTotalBytes * 100})
			}
			if g.DiskUsedBytes > 0 {
				ss = append(ss, metrics.Sample{Metric: metrics.GuestDiskUsedBytes, Labels: l, Value: g.DiskUsedBytes})
			}
			samples[r.Node] = append(samples[r.Node], ss...)
		}
	}
	for id := range c.prev {
		if !seen[id] {
			delete(c.prev, id)
		}
	}
	for node, ss := range samples {
		out.Samples = append(out.Samples, integrations.HostSamples{Host: node, Samples: ss})
	}
	sort.Slice(out.Guests, func(i, j int) bool {
		a, b := out.Guests[i], out.Guests[j]
		if a.Node != b.Node {
			return a.Node < b.Node
		}
		return a.NativeID < b.NativeID
	})
	sort.Slice(out.Samples, func(i, j int) bool { return out.Samples[i].Host < out.Samples[j].Host })
	return out, nil
}

func (c *Client) nodeBatch(ctx context.Context, n resource, storages []resource, ts int64) (metrics.Batch, error) {
	var st nodeStatus
	if err := c.get(ctx, "/nodes/"+url.PathEscape(n.Node)+"/status", &st); err != nil {
		return metrics.Batch{}, err
	}
	// Network rates come from the RRD (bytes/s averaged over a minute);
	// failures here only cost the network chart.
	var rrd []rrdPoint
	_ = c.get(ctx, "/nodes/"+url.PathEscape(n.Node)+"/rrddata?timeframe=hour&cf=AVERAGE", &rrd)
	var rx, tx float64
	for i := len(rrd) - 1; i >= 0; i-- {
		if rrd[i].NetIn != nil && rrd[i].NetOut != nil {
			rx, tx = float64(*rrd[i].NetIn)*8, float64(*rrd[i].NetOut)*8
			break
		}
	}

	pver := st.PVEVersion // "pve-manager/8.2.4/faa83925c9641325"
	if parts := strings.Split(pver, "/"); len(parts) >= 2 {
		pver = parts[1]
	}
	kernel := st.CurrentKernel.Release
	if kernel == "" {
		if f := strings.Fields(st.KVersion); len(f) >= 2 {
			kernel = f[1]
		}
	}
	cpus := int(st.CPUInfo.CPUs)
	if cpus == 0 {
		cpus = int(n.MaxCPU)
	}
	info := metrics.HostInfo{
		Hostname: n.Node, OS: "linux", Platform: "Proxmox VE", PlatformVer: pver,
		Kernel: kernel, Arch: st.CurrentKernel.Machine, CPUs: cpus,
		MemTotalBytes: uint64(st.Memory.Total), BootTime: ts - int64(st.Uptime), Source: Type,
	}
	memPct := 0.0
	if st.Memory.Total > 0 {
		memPct = float64(st.Memory.Used) / float64(st.Memory.Total) * 100
	}
	samples := []metrics.Sample{
		{Metric: metrics.CPUUsagePercent, Value: float64(st.CPU) * 100},
		{Metric: metrics.MemUsedBytes, Value: float64(st.Memory.Used)},
		{Metric: metrics.MemUsedPercent, Value: memPct},
		{Metric: metrics.SwapUsedBytes, Value: float64(st.Swap.Used)},
		{Metric: metrics.UptimeSeconds, Value: float64(st.Uptime)},
		{Metric: metrics.NetRxBitsSec, Labels: map[string]string{"iface": "total"}, Value: rx},
		{Metric: metrics.NetTxBitsSec, Labels: map[string]string{"iface": "total"}, Value: tx},
	}
	if len(st.LoadAvg) > 0 {
		samples = append(samples, metrics.Sample{Metric: metrics.Load1, Value: float64(st.LoadAvg[0])})
	}
	disk := func(mount string, used, total float64) {
		if total <= 0 {
			return
		}
		l := map[string]string{"mount": mount}
		samples = append(samples,
			metrics.Sample{Metric: metrics.DiskUsedBytes, Labels: l, Value: used},
			metrics.Sample{Metric: metrics.DiskTotalBytes, Labels: l, Value: total},
			metrics.Sample{Metric: metrics.DiskUsedPercent, Labels: l, Value: used / total * 100},
		)
	}
	disk("/", float64(st.RootFS.Used), float64(st.RootFS.Total))
	for _, s := range storages {
		disk(s.Storage, float64(s.Disk), float64(s.MaxDisk))
	}
	return metrics.Batch{Host: info, Timestamp: ts, Samples: samples}, nil
}
