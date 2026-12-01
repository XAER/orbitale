// Package adguard reads query statistics from AdGuard Home with the web UI
// username and password.
package adguard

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
)

// Type is the integration type id.
const Type = "adguard"

func init() {
	integrations.Register(Definition())
}

// Definition describes the settings shown in the wizard.
func Definition() integrations.Definition {
	fields := integrations.TLSFields("http://192.168.1.53")
	fields = append(fields[:1], append([]integrations.Field{
		{Key: "username", Type: integrations.FieldString, Required: true, Placeholder: "admin"},
		{Key: "password", Type: integrations.FieldSecret, Required: true},
	}, fields[1:]...)...)
	return integrations.Definition{
		Type:            Type,
		Name:            "AdGuard Home",
		Category:        integrations.CategoryNetwork,
		Icon:            "adguard-home",
		Fields:          fields,
		DefaultInterval: 60 * time.Second,
		New:             New,
	}
}

// Client polls one AdGuard Home server.
type Client struct {
	api      *integrations.API
	instance string
	now      func() time.Time
}

// New validates settings and builds a client.
func New(instance string, s integrations.Settings) (integrations.Instance, error) {
	api, err := integrations.NewAPI(s, "http://192.168.1.53", 15*time.Second)
	if err != nil {
		return nil, err
	}
	api.User = strings.TrimSpace(s.String("username"))
	api.Pass = s.String("password")
	if api.User == "" {
		return nil, &integrations.FieldError{Field: "username", Reason: "required"}
	}
	api.Header.Set("Accept", "application/json")
	return &Client{api: api, instance: instance, now: time.Now}, nil
}

func (c *Client) get(ctx context.Context, path string, out any) error {
	err := c.api.GetJSON(ctx, path, out)
	var he *integrations.HTTPError
	if errors.As(err, &he) {
		switch he.Status {
		case http.StatusUnauthorized, http.StatusForbidden:
			return errors.New("AdGuard Home rejected the username or password")
		case http.StatusNotFound:
			return fmt.Errorf("%s not found: is this the AdGuard Home web UI address?", he.Path)
		}
		return fmt.Errorf("AdGuard Home returned %w", he)
	}
	return err
}

type status struct {
	Version    string `json:"version"`
	Protection bool   `json:"protection_enabled"`
	Running    bool   `json:"running"`
}

type stats struct {
	TimeUnits     string            `json:"time_units"`
	Queries       float64           `json:"num_dns_queries"`
	Blocked       float64           `json:"num_blocked_filtering"`
	AvgSeconds    float64           `json:"avg_processing_time"`
	TopQueried    []json.RawMessage `json:"top_queried_domains"`
	TopBlocked    []json.RawMessage `json:"top_blocked_domains"`
	TopClients    []json.RawMessage `json:"top_clients"`
	HourlyQueries []float64         `json:"dns_queries"`
	HourlyBlocked []float64         `json:"blocked_filtering"`
}

// Test checks the credentials.
func (c *Client) Test(ctx context.Context) (integrations.TestResult, error) {
	var st status
	if err := c.get(ctx, "/control/status", &st); err != nil {
		return integrations.TestResult{}, err
	}
	var s stats
	if err := c.get(ctx, "/control/stats", &s); err != nil {
		return integrations.TestResult{}, err
	}
	q24, _ := last24(s)
	return integrations.TestResult{
		Summary: strings.TrimSpace("AdGuard Home " + st.Version),
		Counts:  map[string]int{"queries": int(q24)},
	}, nil
}

// Poll reads the protection state and statistics.
func (c *Client) Poll(ctx context.Context) (integrations.Result, error) {
	var st status
	if err := c.get(ctx, "/control/status", &st); err != nil {
		return integrations.Result{}, err
	}
	var s stats
	if err := c.get(ctx, "/control/stats", &s); err != nil {
		return integrations.Result{}, err
	}
	q24, b24 := last24(s)
	hours := len(s.HourlyQueries)
	if s.TimeUnits == "days" {
		hours *= 24
	}
	d := &integrations.DNSStats{
		Instance:    c.instance,
		Source:      Type,
		Version:     st.Version,
		Protection:  st.Protection,
		Queries:     q24,
		Blocked:     b24,
		AvgMs:       s.AvgSeconds * 1000,
		PeriodHours: hours,
		TopBlocked:  top(s.TopBlocked, 10),
		TopQueried:  top(s.TopQueried, 10),
		TopClients:  top(s.TopClients, 10),
		Updated:     c.now().Unix(),
	}
	if s.TimeUnits != "days" {
		d.HourlyQueries = tail(s.HourlyQueries, 24)
		d.HourlyBlocked = tail(s.HourlyBlocked, 24)
	}
	res := integrations.Result{DNS: d}
	if !st.Running {
		res.Warnings = []string{"the DNS server is not running"}
	}
	return res, nil
}

// last24 sums the last 24 hours, or uses the totals when the statistics are
// kept per day (then the period is at least a day anyway).
func last24(s stats) (queries, blocked float64) {
	if s.TimeUnits == "days" || len(s.HourlyQueries) == 0 {
		return s.Queries, s.Blocked
	}
	for _, v := range tail(s.HourlyQueries, 24) {
		queries += v
	}
	for _, v := range tail(s.HourlyBlocked, 24) {
		blocked += v
	}
	return queries, blocked
}

func tail(v []float64, n int) []float64 {
	if len(v) > n {
		v = v[len(v)-n:]
	}
	return append([]float64{}, v...)
}

// top reads AdGuard's [{"name": count}, ...] rankings. Newer versions send
// objects with extra fields for clients; only the first numeric field counts.
func top(raw []json.RawMessage, n int) []integrations.TopEntry {
	out := []integrations.TopEntry{}
	for _, r := range raw {
		var m map[string]any
		if err := json.Unmarshal(r, &m); err != nil {
			continue
		}
		for k, v := range m {
			if f, ok := v.(float64); ok {
				out = append(out, integrations.TopEntry{Name: k, Count: f})
				break
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Count > out[j].Count })
	if len(out) > n {
		out = out[:n]
	}
	return out
}
