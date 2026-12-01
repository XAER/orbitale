// Package truenas reads a TrueNAS (SCALE / Community Edition 25.04 and
// later) system, its pools and disks through the JSON-RPC 2.0 WebSocket API
// with an API key. The REST API is gone since TrueNAS 26, so it is not used.
package truenas

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/XAER/orbitale/internal/integrations"
	"github.com/XAER/orbitale/internal/metrics"
)

// Type is the integration type id.
const Type = "truenas"

// endpoint is the WebSocket path of the current API version.
const endpoint = "/api/current"

func init() {
	integrations.Register(Definition())
}

// Definition describes the settings shown in the wizard.
func Definition() integrations.Definition {
	fields := integrations.TLSFields("https://192.168.1.6")
	fields = append(fields[:1], append([]integrations.Field{
		{Key: "username", Type: integrations.FieldString, Required: true, Placeholder: "orbitale"},
		{Key: "api_key", Type: integrations.FieldSecret, Required: true},
	}, fields[1:]...)...)
	return integrations.Definition{
		Type:            Type,
		Name:            "TrueNAS",
		Category:        integrations.CategoryStorage,
		Icon:            "truenas",
		Fields:          fields,
		DefaultInterval: 60 * time.Second,
		New:             New,
	}
}

// Client polls one TrueNAS system. Each poll opens a connection, logs in,
// reads and closes: TrueNAS ends the session with the connection.
type Client struct {
	api      *integrations.API
	user     string
	key      string
	instance string
	now      func() time.Time
}

// New validates settings and builds a client.
func New(instance string, s integrations.Settings) (integrations.Instance, error) {
	api, err := integrations.NewAPI(s, "https://192.168.1.6", 20*time.Second)
	if err != nil {
		return nil, err
	}
	// TrueNAS revokes an API key that is sent over plain HTTP.
	if api.Base.Scheme != "https" {
		return nil, &integrations.FieldError{Field: "url", Reason: "use https://: TrueNAS revokes an API key sent over plain HTTP"}
	}
	c := &Client{api: api, user: strings.TrimSpace(s.String("username")), key: strings.TrimSpace(s.String("api_key")), instance: instance, now: time.Now}
	if c.user == "" {
		return nil, &integrations.FieldError{Field: "username", Reason: "required: the user the API key belongs to"}
	}
	if c.key == "" {
		return nil, &integrations.FieldError{Field: "api_key", Reason: "required"}
	}
	return c, nil
}

// rpcError is a JSON-RPC error object.
type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		Reason string `json:"reason"`
	} `json:"data"`
}

func (e *rpcError) Error() string {
	if e.Data.Reason != "" {
		return e.Data.Reason
	}
	return e.Message
}

type session struct {
	ws *integrations.WSConn
	id int
}

func (s *session) call(ctx context.Context, method string, params []any, out any) error {
	s.id++
	if params == nil {
		params = []any{}
	}
	req, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": s.id, "method": method, "params": params})
	if dl, ok := ctx.Deadline(); ok {
		s.ws.SetDeadline(dl) //nolint:errcheck
	} else {
		s.ws.SetDeadline(time.Now().Add(20 * time.Second)) //nolint:errcheck
	}
	if err := s.ws.WriteText(req); err != nil {
		return err
	}
	for {
		msg, err := s.ws.ReadMessage()
		if err != nil {
			return fmt.Errorf("%s: %w", method, err)
		}
		var resp struct {
			ID     *int            `json:"id"`
			Result json.RawMessage `json:"result"`
			Error  *rpcError       `json:"error"`
		}
		if err := json.Unmarshal(msg, &resp); err != nil {
			return fmt.Errorf("%s: bad answer: %w", method, err)
		}
		if resp.ID == nil || *resp.ID != s.id {
			continue // a notification, or an answer to something else
		}
		if resp.Error != nil {
			return fmt.Errorf("%s: %w", method, resp.Error)
		}
		if out == nil {
			return nil
		}
		if err := json.Unmarshal(resp.Result, out); err != nil {
			return fmt.Errorf("%s: decode: %w", method, err)
		}
		return nil
	}
}

// open connects and logs in with the API key.
func (c *Client) open(ctx context.Context) (*session, error) {
	ws, err := c.api.DialWS(ctx, endpoint)
	var he *integrations.HTTPError
	if errors.As(err, &he) {
		if he.Status == http.StatusNotFound {
			return nil, fmt.Errorf("%s not found: Orbitale needs TrueNAS 25.04 or later", endpoint)
		}
		return nil, fmt.Errorf("TrueNAS returned %w", he)
	}
	if err != nil {
		return nil, err
	}
	s := &session{ws: ws}
	var login struct {
		ResponseType string `json:"response_type"`
	}
	err = s.call(ctx, "auth.login_ex", []any{map[string]string{"mechanism": "API_KEY_PLAIN", "username": c.user, "api_key": c.key}}, &login)
	if err == nil && login.ResponseType != "SUCCESS" {
		switch login.ResponseType {
		case "OTP_REQUIRED":
			err = &integrations.FieldError{Field: "username", Reason: "this user has two-factor authentication: use a dedicated user without it"}
		case "EXPIRED":
			err = &integrations.FieldError{Field: "api_key", Reason: "the API key has expired or was revoked: create a new one"}
		default:
			err = &integrations.FieldError{Field: "api_key", Reason: "TrueNAS rejected the username or API key"}
		}
	}
	if err != nil {
		ws.Close()
		return nil, err
	}
	return s, nil
}

type systemInfo struct {
	Version       string    `json:"version"`
	Hostname      string    `json:"hostname"`
	Physmem       float64   `json:"physmem"`
	Model         string    `json:"model"`
	Cores         int       `json:"cores"`
	Loadavg       []float64 `json:"loadavg"`
	UptimeSeconds float64   `json:"uptime_seconds"`
}

type vdev struct {
	Type     string `json:"type"`
	Disk     string `json:"disk"`
	Status   string `json:"status"`
	Children []vdev `json:"children"`
}

type pool struct {
	ID        int               `json:"id"`
	Name      string            `json:"name"`
	Status    string            `json:"status"`
	Healthy   bool              `json:"healthy"`
	Warning   bool              `json:"warning"`
	Path      string            `json:"path"`
	Size      *float64          `json:"size"`
	Allocated *float64          `json:"allocated"`
	Topology  map[string][]vdev `json:"topology"`
}

type disk struct {
	Identifier string  `json:"identifier"`
	Name       string  `json:"name"`
	Serial     string  `json:"serial"`
	Model      string  `json:"model"`
	Size       float64 `json:"size"`
	Type       string  `json:"type"`
}

type alert struct {
	Level     string `json:"level"`
	Text      string `json:"formatted"`
	RawText   string `json:"text"`
	Dismissed bool   `json:"dismissed"`
}

// Test logs in and counts pools and disks.
func (c *Client) Test(ctx context.Context) (integrations.TestResult, error) {
	s, err := c.open(ctx)
	if err != nil {
		return integrations.TestResult{}, err
	}
	defer s.ws.Close()
	var info systemInfo
	if err := s.call(ctx, "system.info", nil, &info); err != nil {
		return integrations.TestResult{}, c.permission(err)
	}
	var pools []pool
	if err := s.call(ctx, "pool.query", nil, &pools); err != nil {
		return integrations.TestResult{}, c.permission(err)
	}
	var disks []disk
	if err := s.call(ctx, "disk.query", nil, &disks); err != nil {
		return integrations.TestResult{}, c.permission(err)
	}
	return integrations.TestResult{
		Summary: strings.TrimSpace(fmt.Sprintf("TrueNAS %s on %s", info.Version, info.Hostname)),
		Counts:  map[string]int{"volumes": len(pools), "disks": len(disks)},
	}, nil
}

// permission explains the usual cause of a refused read.
func (c *Client) permission(err error) error {
	var re *rpcError
	if errors.As(err, &re) && (re.Code == 13 || strings.Contains(strings.ToLower(re.Message), "not authorized")) {
		return fmt.Errorf("%w: give the user the Read-only Administrator role", err)
	}
	return err
}

// Poll reads the system, pools, disks with temperatures, and alerts.
func (c *Client) Poll(ctx context.Context) (integrations.Result, error) {
	s, err := c.open(ctx)
	if err != nil {
		return integrations.Result{}, err
	}
	defer s.ws.Close()
	var info systemInfo
	if err := s.call(ctx, "system.info", nil, &info); err != nil {
		return integrations.Result{}, c.permission(err)
	}
	var res integrations.Result
	var pools []pool
	if err := s.call(ctx, "pool.query", nil, &pools); err != nil {
		return integrations.Result{}, c.permission(err)
	}
	var disks []disk
	if err := s.call(ctx, "disk.query", nil, &disks); err != nil {
		res.Warnings = append(res.Warnings, "disks unavailable: "+c.permission(err).Error())
	}
	temps := map[string]float64{}
	if len(disks) > 0 {
		names := make([]string, 0, len(disks))
		for _, d := range disks {
			names = append(names, d.Name)
		}
		var raw map[string]json.RawMessage
		if err := s.call(ctx, "disk.temperatures", []any{names}, &raw); err == nil {
			for name, v := range raw {
				if t, ok := temperature(v); ok {
					temps[name] = t
				}
			}
		}
	}
	var alerts []alert
	if err := s.call(ctx, "alert.list", nil, &alerts); err == nil {
		for _, a := range alerts {
			if a.Dismissed || a.Level == "INFO" || a.Level == "NOTICE" {
				continue
			}
			text := strings.TrimSpace(a.Text)
			if text == "" {
				text = strings.TrimSpace(a.RawText)
			}
			if text != "" {
				res.Warnings = append(res.Warnings, strings.ToLower(a.Level)+": "+text)
			}
		}
	}

	host := info.Hostname
	if host == "" {
		host = "truenas"
	}
	now := c.now()
	ts := now.Unix()
	samples := []metrics.Sample{{Metric: metrics.UptimeSeconds, Value: info.UptimeSeconds}}
	if len(info.Loadavg) > 0 {
		samples = append(samples, metrics.Sample{Metric: metrics.Load1, Value: info.Loadavg[0]})
	}
	storage := integrations.Storage{Host: host, Instance: c.instance, Source: Type, Volumes: []integrations.StorageVolume{}, Disks: []integrations.StorageDisk{}}
	diskState := map[string]string{}
	for _, p := range pools {
		v := integrations.StorageVolume{ID: fmt.Sprint(p.ID), Name: p.Name, Status: poolStatus(p), FS: "zfs", RAID: layout(p)}
		if p.Size != nil && p.Allocated != nil {
			v.TotalBytes, v.UsedBytes = *p.Size, *p.Allocated
		}
		storage.Volumes = append(storage.Volumes, v)
		if v.TotalBytes > 0 {
			l := map[string]string{"mount": cmpOr(p.Path, "/mnt/"+p.Name)}
			samples = append(samples,
				metrics.Sample{Metric: metrics.DiskUsedBytes, Labels: l, Value: v.UsedBytes},
				metrics.Sample{Metric: metrics.DiskTotalBytes, Labels: l, Value: v.TotalBytes},
				metrics.Sample{Metric: metrics.DiskUsedPercent, Labels: l, Value: v.UsedBytes / v.TotalBytes * 100},
			)
		}
		for _, vs := range p.Topology {
			walk(vs, diskState)
		}
	}
	for _, d := range disks {
		sd := integrations.StorageDisk{
			ID: cmpOr(d.Serial, d.Identifier, d.Name), Name: d.Name, Model: strings.TrimSpace(d.Model),
			Status: diskState[d.Name], SizeBytes: d.Size,
		}
		if t, ok := temps[d.Name]; ok {
			sd.TempC = &t
			samples = append(samples, metrics.Sample{Metric: metrics.TempCelsius, Labels: map[string]string{"sensor": d.Name}, Value: t})
		}
		storage.Disks = append(storage.Disks, sd)
	}
	sort.Slice(storage.Volumes, func(i, j int) bool { return storage.Volumes[i].Name < storage.Volumes[j].Name })
	sort.Slice(storage.Disks, func(i, j int) bool { return storage.Disks[i].Name < storage.Disks[j].Name })

	res.Hosts = []integrations.HostBatch{{Name: host, Batch: metrics.Batch{
		Host: metrics.HostInfo{
			Hostname: host, OS: "linux", Platform: "TrueNAS", PlatformVer: info.Version,
			CPUs: info.Cores, MemTotalBytes: uint64(info.Physmem), BootTime: ts - int64(info.UptimeSeconds), Source: Type,
		},
		Timestamp: ts,
		Samples:   samples,
	}}}
	res.Storage = []integrations.Storage{storage}
	return res, nil
}

// poolStatus maps ZFS states to the words the storage panel knows.
func poolStatus(p pool) string {
	switch strings.ToUpper(p.Status) {
	case "ONLINE":
		if !p.Healthy || p.Warning {
			return "warning"
		}
		return "normal"
	case "DEGRADED":
		return "degraded"
	case "FAULTED", "UNAVAIL", "REMOVED":
		return "crashed"
	case "OFFLINE":
		return "not_use"
	}
	return strings.ToLower(p.Status)
}

// walk records the state of every disk in a pool's vdev tree.
func walk(vs []vdev, out map[string]string) {
	for _, v := range vs {
		if v.Disk != "" {
			out[v.Disk] = diskStatus(v.Status)
		}
		walk(v.Children, out)
	}
}

func diskStatus(s string) string {
	switch strings.ToUpper(s) {
	case "ONLINE":
		return "normal"
	case "DEGRADED":
		return "degraded"
	case "FAULTED", "UNAVAIL", "REMOVED":
		return "failing"
	case "OFFLINE":
		return "not_use"
	}
	return strings.ToLower(s)
}

// layout names the data vdevs, e.g. "RAIDZ1" or "2× MIRROR".
func layout(p pool) string {
	data := p.Topology["data"]
	if len(data) == 0 {
		return ""
	}
	t := strings.ToUpper(data[0].Type)
	if t == "DISK" {
		t = "STRIPE"
	}
	if len(data) > 1 {
		return fmt.Sprintf("%d× %s", len(data), t)
	}
	return t
}

// temperature reads a disk.temperatures value: a number, null, or an
// object with the reading in "temperature" (when thresholds are included).
func temperature(raw json.RawMessage) (float64, bool) {
	var f *float64
	if err := json.Unmarshal(raw, &f); err == nil {
		if f == nil {
			return 0, false
		}
		return *f, true
	}
	var o struct {
		Temperature *float64 `json:"temperature"`
	}
	if err := json.Unmarshal(raw, &o); err == nil && o.Temperature != nil {
		return *o.Temperature, true
	}
	return 0, false
}

func cmpOr(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
