// Package uptimekuma reads monitors from Uptime Kuma's Prometheus endpoint
// (/metrics), authenticated with an API key (Settings → API Keys).
package uptimekuma

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/XAER/orbitale/internal/integrations"
	"github.com/XAER/orbitale/internal/metrics"
)

// Type is the integration type id.
const Type = "uptimekuma"

func init() {
	integrations.Register(Definition())
}

// Definition describes the settings shown in the wizard.
func Definition() integrations.Definition {
	fields := integrations.TLSFields("http://192.168.1.20:3001")
	fields = append(fields[:1], append([]integrations.Field{
		{Key: "api_key", Type: integrations.FieldSecret, Required: true, Placeholder: "uk1_xxxxxxxxxxxxxxxx"},
	}, fields[1:]...)...)
	return integrations.Definition{
		Type:            Type,
		Name:            "Uptime Kuma",
		Category:        integrations.CategoryMonitoring,
		Icon:            "uptime-kuma",
		Fields:          fields,
		DefaultInterval: 30 * time.Second,
		New:             New,
	}
}

// Client polls one Uptime Kuma instance.
type Client struct {
	api      *integrations.API
	instance string
}

// New validates settings and builds a client.
func New(instance string, s integrations.Settings) (integrations.Instance, error) {
	api, err := integrations.NewAPI(s, "http://192.168.1.20:3001", 15*time.Second)
	if err != nil {
		return nil, err
	}
	key := strings.TrimSpace(s.String("api_key"))
	if key == "" {
		return nil, &integrations.FieldError{Field: "api_key", Reason: "required"}
	}
	// Uptime Kuma takes the API key as the basic-auth password, any user.
	api.Pass = key
	api.Header.Set("Accept", "text/plain")
	return &Client{api: api, instance: instance}, nil
}

func (c *Client) fetch(ctx context.Context) ([]sample, error) {
	body, err := c.api.Get(ctx, "/metrics", 8<<20)
	if err != nil {
		var he *integrations.HTTPError
		if errors.As(err, &he) {
			switch he.Status {
			case http.StatusUnauthorized, http.StatusForbidden:
				return nil, errors.New("Uptime Kuma rejected the API key: create one in Settings → API Keys and paste it here")
			case http.StatusNotFound:
				return nil, errors.New("no /metrics endpoint at this URL: use the address of the Uptime Kuma web UI")
			}
			return nil, fmt.Errorf("Uptime Kuma returned %w", he)
		}
		return nil, err
	}
	ss := parseProm(body)
	for _, s := range ss {
		if strings.HasPrefix(s.name, "monitor_") {
			return ss, nil
		}
	}
	if len(ss) == 0 {
		return nil, errors.New("the answer is not Prometheus metrics: is this the Uptime Kuma URL?")
	}
	return ss, nil
}

// Test checks the API key and counts monitors.
func (c *Client) Test(ctx context.Context) (integrations.TestResult, error) {
	ss, err := c.fetch(ctx)
	if err != nil {
		return integrations.TestResult{}, err
	}
	mons, _ := c.monitors(ss)
	summary := "Uptime Kuma"
	if v := version(ss); v != "" {
		summary += " " + v
	}
	return integrations.TestResult{Summary: summary, Counts: map[string]int{"monitors": len(mons)}}, nil
}

// Poll reads the current state of every monitor.
func (c *Client) Poll(ctx context.Context) (integrations.Result, error) {
	ss, err := c.fetch(ctx)
	if err != nil {
		return integrations.Result{}, err
	}
	mons, samples := c.monitors(ss)
	res := integrations.Result{Monitors: mons}
	if len(samples) > 0 {
		res.Samples = []integrations.HostSamples{{Host: integrations.MonitorHost, Samples: samples}}
	}
	return res, nil
}

func version(ss []sample) string {
	for _, s := range ss {
		if s.name == "app_version" {
			if v := s.labels["version"]; v != "" {
				return v
			}
		}
	}
	return ""
}

func clean(v string) string {
	if v == "null" || v == "undefined" {
		return ""
	}
	return v
}

// monitors groups the per-monitor series into Monitors, plus the samples to
// keep as history.
func (c *Client) monitors(ss []sample) ([]integrations.Monitor, []metrics.Sample) {
	byID := map[string]*integrations.Monitor{}
	var order []string
	for _, s := range ss {
		if !strings.HasPrefix(s.name, "monitor_") {
			continue
		}
		name := s.labels["monitor_name"]
		if name == "" {
			continue
		}
		typ := clean(s.labels["monitor_type"])
		if typ == "group" {
			continue // groups repeat the state of their children
		}
		native := clean(s.labels["monitor_id"])
		if native == "" {
			native = name
		}
		m := byID[native]
		if m == nil {
			m = &integrations.Monitor{
				ID: c.instance + "/" + native, Name: name, Type: typ, Target: target(s.labels),
				Status: "pending", Source: Type, Instance: c.instance,
			}
			byID[native] = m
			order = append(order, native)
		}
		v := s.value
		if math.IsNaN(v) || math.IsInf(v, 0) {
			continue
		}
		switch s.name {
		case "monitor_status":
			switch int(v) {
			case 0:
				m.Status = "down"
			case 1:
				m.Status = "up"
			case 3:
				m.Status = "maintenance"
			default:
				m.Status = "pending"
			}
		case "monitor_response_time":
			if v >= 0 {
				m.ResponseMs = ptr(v)
			}
		case "monitor_cert_days_remaining":
			if strings.HasPrefix(m.Target, "https://") {
				m.CertDays = ptr(v)
			}
		case "monitor_cert_is_valid":
			if strings.HasPrefix(m.Target, "https://") {
				ok := v == 1
				m.CertValid = &ok
			}
		}
	}
	out := make([]integrations.Monitor, 0, len(order))
	var samples []metrics.Sample
	for _, id := range order {
		m := byID[id]
		out = append(out, *m)
		labels := map[string]string{"monitor": m.ID}
		switch m.Status {
		case "up":
			samples = append(samples, metrics.Sample{Metric: "monitor_up", Labels: labels, Value: 1})
		case "down":
			samples = append(samples, metrics.Sample{Metric: "monitor_up", Labels: labels, Value: 0})
		}
		if m.ResponseMs != nil && m.Status == "up" {
			samples = append(samples, metrics.Sample{Metric: "monitor_response_ms", Labels: labels, Value: *m.ResponseMs})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out, samples
}

// target picks what the monitor checks: its URL, or host and port.
func target(l map[string]string) string {
	if u := clean(l["monitor_url"]); u != "" && u != "https://" && u != "http://" {
		return u
	}
	host := clean(l["monitor_hostname"])
	if host == "" {
		return ""
	}
	if p := clean(l["monitor_port"]); p != "" {
		if _, err := strconv.Atoi(p); err == nil {
			return host + ":" + p
		}
	}
	return host
}

func ptr(v float64) *float64 { return &v }
