// Package synology reads a Synology NAS through the DSM Web API: the NAS
// becomes a host (CPU, memory, network, volumes, temperatures) and its
// volumes and disks are reported with their health.
//
// Storage health needs a user in the administrators group. DSM's 2-step
// verification cannot be answered by a poller, so the account must not
// require it: a dedicated user is the safe choice.
package synology

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
const Type = "synology"

func init() {
	integrations.Register(Definition())
}

// Definition describes the settings shown in the wizard.
func Definition() integrations.Definition {
	fields := integrations.TLSFields("https://192.168.1.5:5001")
	fields = append(fields[:1], append([]integrations.Field{
		{Key: "username", Type: integrations.FieldString, Required: true, Placeholder: "orbitale"},
		{Key: "password", Type: integrations.FieldSecret, Required: true},
	}, fields[1:]...)...)
	return integrations.Definition{
		Type:            Type,
		Name:            "Synology DSM",
		Category:        integrations.CategoryStorage,
		Icon:            "synology",
		Fields:          fields,
		DefaultInterval: 15 * time.Second,
		New:             New,
	}
}

// Client polls one DSM.
type Client struct {
	api      *integrations.API
	instance string
	user     string
	pass     string

	mu   sync.Mutex
	sid  string
	name string // host name, read once from the network settings
}

// New validates settings and builds a client.
func New(instance string, s integrations.Settings) (integrations.Instance, error) {
	api, err := integrations.NewAPI(s, "https://192.168.1.5:5001", 15*time.Second)
	if err != nil {
		return nil, err
	}
	user := strings.TrimSpace(s.String("username"))
	if user == "" {
		return nil, &integrations.FieldError{Field: "username", Reason: "required"}
	}
	api.Header.Set("Accept", "application/json")
	return &Client{api: api, instance: instance, user: user, pass: s.String("password")}, nil
}

// apiError is DSM's {"success": false, "error": {"code": N}}.
type apiError struct {
	API  string
	Code int
}

func (e *apiError) Error() string {
	switch e.Code {
	case 400:
		return "DSM rejected the username or password"
	case 401:
		return "the DSM account is disabled"
	case 402, 105:
		return "the DSM account lacks permissions: add it to the administrators group to read storage health"
	case 403, 406:
		return "the DSM account requires 2-step verification, which a dashboard cannot answer: use a dedicated user without it"
	case 407:
		return "DSM blocked this IP after failed logins: unblock it in Control Panel → Security → Protection"
	case 408, 409, 410:
		return "the DSM password has expired: change it and update the integration"
	}
	return fmt.Sprintf("DSM %s failed with error %d", e.API, e.Code)
}

// sessionLost reports codes after which logging in again may help.
func sessionLost(err error) bool {
	var ae *apiError
	return errors.As(err, &ae) && (ae.Code == 106 || ae.Code == 107 || ae.Code == 119)
}

type envelope struct {
	Success bool            `json:"success"`
	Data    json.RawMessage `json:"data"`
	Error   struct {
		Code int `json:"code"`
	} `json:"error"`
}

// call posts to entry.cgi and decodes data into out.
func (c *Client) call(ctx context.Context, apiName string, version int, method string, params url.Values, out any) error {
	form := url.Values{"api": {apiName}, "version": {strconv.Itoa(version)}, "method": {method}}
	for k, v := range params {
		form[k] = v
	}
	body, err := c.api.PostForm(ctx, "/webapi/entry.cgi", form, 8<<20)
	if err != nil {
		var he *integrations.HTTPError
		if errors.As(err, &he) && he.Status == 404 {
			return errors.New("no DSM Web API at this URL: use the address of DSM, usually with port 5001 for HTTPS")
		}
		return err
	}
	var env envelope
	if err := json.Unmarshal(body, &env); err != nil {
		return errors.New("the answer is not from DSM: is this the Synology URL?")
	}
	if !env.Success {
		return &apiError{API: apiName, Code: env.Error.Code}
	}
	if out == nil || len(env.Data) == 0 {
		return nil
	}
	if err := json.Unmarshal(env.Data, out); err != nil {
		return fmt.Errorf("decode %s: %w", apiName, err)
	}
	return nil
}

func (c *Client) login(ctx context.Context) (string, error) {
	var out struct {
		SID string `json:"sid"`
	}
	err := c.call(ctx, "SYNO.API.Auth", 6, "login", url.Values{
		"account": {c.user}, "passwd": {c.pass}, "session": {"Orbitale"}, "format": {"sid"},
	}, &out)
	if err != nil {
		return "", err
	}
	if out.SID == "" {
		return "", errors.New("DSM returned no session")
	}
	return out.SID, nil
}

// authed calls an API with the session, logging in first or again when the
// session expired.
func (c *Client) authed(ctx context.Context, apiName string, version int, method string, params url.Values, out any) error {
	for attempt := 0; attempt < 2; attempt++ {
		c.mu.Lock()
		sid := c.sid
		c.mu.Unlock()
		if sid == "" {
			var err error
			if sid, err = c.login(ctx); err != nil {
				return err
			}
			c.mu.Lock()
			c.sid = sid
			c.mu.Unlock()
		}
		p := url.Values{"_sid": {sid}}
		for k, v := range params {
			p[k] = v
		}
		err := c.call(ctx, apiName, version, method, p, out)
		if err == nil || !sessionLost(err) {
			return err
		}
		c.mu.Lock()
		c.sid = ""
		c.mu.Unlock()
	}
	return errors.New("DSM keeps dropping the session")
}

// flexNum accepts numbers sent as JSON numbers or strings, which DSM mixes.
type flexNum float64

func (n *flexNum) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	if s == "" || s == "null" {
		*n = 0
		return nil
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		*n = 0
		return nil
	}
	*n = flexNum(f)
	return nil
}

type systemInfo struct {
	Model    string  `json:"model"`
	Firmware string  `json:"firmware_ver"`
	RAMMB    flexNum `json:"ram_size"`
	Uptime   string  `json:"up_time"` // "235:12:3" hours:minutes:seconds
	SysTemp  flexNum `json:"sys_temp"`
	CPUCores flexNum `json:"cpu_cores"`
}

type utilization struct {
	CPU struct {
		User   flexNum `json:"user_load"`
		System flexNum `json:"system_load"`
		Other  flexNum `json:"other_load"`
		Load1  flexNum `json:"1min_load"`
	} `json:"cpu"`
	Memory struct {
		TotalKB flexNum `json:"total_real"`
		AvailKB flexNum `json:"avail_real"`
		Usage   flexNum `json:"real_usage"`
		SizeKB  flexNum `json:"memory_size"`
		SwapKB  flexNum `json:"total_swap"`
		SwapAv  flexNum `json:"avail_swap"`
	} `json:"memory"`
	Network []struct {
		Device string  `json:"device"`
		RX     flexNum `json:"rx"`
		TX     flexNum `json:"tx"`
	} `json:"network"`
}

type storageInfo struct {
	Disks []struct {
		ID      string  `json:"id"`
		Name    string  `json:"name"`
		Model   string  `json:"model"`
		Status  string  `json:"status"`
		Smart   string  `json:"smart_status"`
		Temp    flexNum `json:"temp"`
		Size    flexNum `json:"size_total"`
		Overall string  `json:"overview_status"`
	} `json:"disks"`
	Volumes []struct {
		ID      string `json:"id"`
		Path    string `json:"vol_path"`
		Display string `json:"display_name"`
		Status  string `json:"status"`
		FS      string `json:"fs_type"`
		Size    struct {
			Total flexNum `json:"total"`
			Used  flexNum `json:"used"`
		} `json:"size"`
		RAID string `json:"raid_type"`
	} `json:"volumes"`
}

// Test logs in and reads the model.
func (c *Client) Test(ctx context.Context) (integrations.TestResult, error) {
	var info systemInfo
	if err := c.authed(ctx, "SYNO.Core.System", 1, "info", nil, &info); err != nil {
		return integrations.TestResult{}, err
	}
	var st storageInfo
	if err := c.authed(ctx, "SYNO.Storage.CGI.Storage", 1, "load_info", nil, &st); err != nil {
		return integrations.TestResult{}, err
	}
	return integrations.TestResult{
		Summary: strings.TrimSpace("Synology " + info.Model + " · " + info.Firmware),
		Counts:  map[string]int{"volumes": len(st.Volumes), "disks": len(st.Disks)},
	}, nil
}

func (c *Client) hostName(ctx context.Context, model string) string {
	c.mu.Lock()
	name := c.name
	c.mu.Unlock()
	if name != "" {
		return name
	}
	var nw struct {
		ServerName string `json:"server_name"`
	}
	if err := c.authed(ctx, "SYNO.Core.Network", 1, "get", nil, &nw); err == nil && nw.ServerName != "" {
		name = nw.ServerName
	} else {
		name = model
	}
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" {
		name = "synology"
	}
	c.mu.Lock()
	c.name = name
	c.mu.Unlock()
	return name
}

// parseUptime reads DSM's "hours:minutes:seconds".
func parseUptime(s string) float64 {
	parts := strings.Split(s, ":")
	if len(parts) != 3 {
		return 0
	}
	var total float64
	for i, mul := range []float64{3600, 60, 1} {
		v, err := strconv.ParseFloat(parts[i], 64)
		if err != nil {
			return 0
		}
		total += v * mul
	}
	return total
}

// Poll reads system, utilisation and storage.
func (c *Client) Poll(ctx context.Context) (integrations.Result, error) {
	var info systemInfo
	if err := c.authed(ctx, "SYNO.Core.System", 1, "info", nil, &info); err != nil {
		return integrations.Result{}, err
	}
	var util utilization
	if err := c.authed(ctx, "SYNO.Core.System.Utilization", 1, "get", nil, &util); err != nil {
		return integrations.Result{}, err
	}
	var res integrations.Result
	var st storageInfo
	storageErr := c.authed(ctx, "SYNO.Storage.CGI.Storage", 1, "load_info", nil, &st)
	if storageErr != nil {
		res.Warnings = append(res.Warnings, "storage health unavailable: "+storageErr.Error())
	}

	host := c.hostName(ctx, info.Model)
	ts := time.Now().Unix()
	uptime := parseUptime(info.Uptime)
	memTotal := float64(util.Memory.TotalKB) * 1024
	if memTotal == 0 {
		memTotal = float64(info.RAMMB) * 1024 * 1024
	}
	memUsed := memTotal - float64(util.Memory.AvailKB)*1024
	memPct := float64(util.Memory.Usage)
	if memPct == 0 && memTotal > 0 {
		memPct = memUsed / memTotal * 100
	}
	samples := []metrics.Sample{
		{Metric: metrics.CPUUsagePercent, Value: float64(util.CPU.User + util.CPU.System + util.CPU.Other)},
		{Metric: metrics.Load1, Value: float64(util.CPU.Load1) / 100},
		{Metric: metrics.MemUsedBytes, Value: memUsed},
		{Metric: metrics.MemUsedPercent, Value: memPct},
		{Metric: metrics.SwapUsedBytes, Value: float64(util.Memory.SwapKB-util.Memory.SwapAv) * 1024},
		{Metric: metrics.UptimeSeconds, Value: uptime},
	}
	for _, n := range util.Network {
		if n.Device == "total" {
			samples = append(samples,
				metrics.Sample{Metric: metrics.NetRxBitsSec, Labels: map[string]string{"iface": "total"}, Value: float64(n.RX) * 8},
				metrics.Sample{Metric: metrics.NetTxBitsSec, Labels: map[string]string{"iface": "total"}, Value: float64(n.TX) * 8},
			)
		}
	}
	if info.SysTemp > 0 {
		samples = append(samples, metrics.Sample{Metric: metrics.TempCelsius, Labels: map[string]string{"sensor": "system"}, Value: float64(info.SysTemp)})
	}

	storage := integrations.Storage{Host: host, Instance: c.instance, Source: Type, Volumes: []integrations.StorageVolume{}, Disks: []integrations.StorageDisk{}}
	for _, v := range st.Volumes {
		name := cmpOr(v.Display, v.Path, v.ID)
		total, used := float64(v.Size.Total), float64(v.Size.Used)
		storage.Volumes = append(storage.Volumes, integrations.StorageVolume{
			ID: v.ID, Name: name, Status: strings.ToLower(v.Status), FS: v.FS, RAID: v.RAID, UsedBytes: used, TotalBytes: total,
		})
		if total > 0 {
			l := map[string]string{"mount": cmpOr(v.Path, name)}
			samples = append(samples,
				metrics.Sample{Metric: metrics.DiskUsedBytes, Labels: l, Value: used},
				metrics.Sample{Metric: metrics.DiskTotalBytes, Labels: l, Value: total},
				metrics.Sample{Metric: metrics.DiskUsedPercent, Labels: l, Value: used / total * 100},
			)
		}
	}
	for _, d := range st.Disks {
		disk := integrations.StorageDisk{
			ID: d.ID, Name: cmpOr(d.Name, d.ID), Model: strings.TrimSpace(d.Model),
			Status: strings.ToLower(cmpOr(d.Overall, d.Status)), Smart: strings.ToLower(d.Smart), SizeBytes: float64(d.Size),
		}
		if d.Temp > 0 {
			t := float64(d.Temp)
			disk.TempC = &t
			samples = append(samples, metrics.Sample{Metric: metrics.TempCelsius, Labels: map[string]string{"sensor": d.ID}, Value: t})
		}
		storage.Disks = append(storage.Disks, disk)
	}
	sort.Slice(storage.Volumes, func(i, j int) bool { return storage.Volumes[i].Name < storage.Volumes[j].Name })
	sort.Slice(storage.Disks, func(i, j int) bool { return storage.Disks[i].ID < storage.Disks[j].ID })

	cores := int(info.CPUCores)
	res.Hosts = []integrations.HostBatch{{Name: host, Batch: metrics.Batch{
		Host: metrics.HostInfo{
			Hostname: host, OS: "linux", Platform: "Synology " + info.Model, PlatformVer: strings.TrimPrefix(info.Firmware, "DSM "),
			CPUs: cores, MemTotalBytes: uint64(memTotal), BootTime: ts - int64(uptime), Source: Type,
		},
		Timestamp: ts,
		Samples:   samples,
	}}}
	if storageErr == nil {
		res.Storage = []integrations.Storage{storage}
	}
	return res, nil
}

func cmpOr(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
