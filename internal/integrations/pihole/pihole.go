// Package pihole reads query statistics from Pi-hole v6 through its REST API,
// logging in with the web password or, better, an app password.
package pihole

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/XAER/orbitale/internal/integrations"
)

// Type is the integration type id.
const Type = "pihole"

func init() {
	integrations.Register(Definition())
}

// Definition describes the settings shown in the wizard.
func Definition() integrations.Definition {
	fields := integrations.TLSFields("http://192.168.1.53")
	fields = append(fields[:1], append([]integrations.Field{
		{Key: "password", Type: integrations.FieldSecret},
	}, fields[1:]...)...)
	return integrations.Definition{
		Type:            Type,
		Name:            "Pi-hole",
		Category:        integrations.CategoryNetwork,
		Icon:            "pi-hole",
		Fields:          fields,
		DefaultInterval: 60 * time.Second,
		New:             New,
	}
}

// Client polls one Pi-hole. It keeps its API session between polls: Pi-hole
// allows only a few sessions at a time, so logging in on every poll would
// use them up.
type Client struct {
	api      *integrations.API
	password string
	instance string
	now      func() time.Time

	mu       sync.Mutex
	sid      string
	loggedIn bool
}

// New validates settings and builds a client.
func New(instance string, s integrations.Settings) (integrations.Instance, error) {
	api, err := integrations.NewAPI(s, "http://192.168.1.53", 15*time.Second)
	if err != nil {
		return nil, err
	}
	api.Header.Set("Accept", "application/json")
	return &Client{api: api, password: s.String("password"), instance: instance, now: time.Now}, nil
}

type authResponse struct {
	Session struct {
		Valid   bool    `json:"valid"`
		TOTP    bool    `json:"totp"`
		SID     *string `json:"sid"`
		Message string  `json:"message"`
	} `json:"session"`
}

// login opens a session. A Pi-hole without a password answers valid with no
// session id, and every request works without one.
func (c *Client) login(ctx context.Context) error {
	var out authResponse
	err := c.api.PostJSON(ctx, "/api/auth", map[string]string{"password": c.password}, &out)
	var he *integrations.HTTPError
	if errors.As(err, &he) {
		switch he.Status {
		case http.StatusUnauthorized:
			if c.password == "" {
				return &integrations.FieldError{Field: "password", Reason: "this Pi-hole has a password: enter it, or an app password"}
			}
			return &integrations.FieldError{Field: "password", Reason: "Pi-hole rejected the password. With two-factor authentication on, use an app password"}
		case http.StatusTooManyRequests:
			return errors.New("Pi-hole has no free API session: wait a few minutes, or raise webserver.api.max_sessions")
		case http.StatusNotFound:
			return errors.New("/api/auth not found: Orbitale needs Pi-hole v6 or later")
		}
		return fmt.Errorf("Pi-hole returned %w", he)
	}
	if err != nil {
		return err
	}
	if !out.Session.Valid {
		if out.Session.TOTP {
			return &integrations.FieldError{Field: "password", Reason: "Pi-hole asks for a two-factor code: use an app password instead"}
		}
		return &integrations.FieldError{Field: "password", Reason: "Pi-hole did not accept the login"}
	}
	sid := ""
	if out.Session.SID != nil {
		sid = *out.Session.SID
	}
	c.mu.Lock()
	c.sid, c.loggedIn = sid, true
	if sid != "" {
		c.api.Header.Set("X-FTL-SID", sid)
	} else {
		c.api.Header.Del("X-FTL-SID")
	}
	c.mu.Unlock()
	return nil
}

// logout frees the session seat; errors do not matter, it expires anyway.
func (c *Client) logout(ctx context.Context) {
	c.mu.Lock()
	sid := c.sid
	c.mu.Unlock()
	if sid != "" {
		_ = c.api.Delete(ctx, "/api/auth")
	}
	c.mu.Lock()
	c.sid, c.loggedIn = "", false
	c.api.Header.Del("X-FTL-SID")
	c.mu.Unlock()
}

// get reads path with the current session, logging in again once when the
// session has expired.
func (c *Client) get(ctx context.Context, path string, out any) error {
	c.mu.Lock()
	loggedIn := c.loggedIn
	c.mu.Unlock()
	if !loggedIn {
		if err := c.login(ctx); err != nil {
			return err
		}
	}
	err := c.api.GetJSON(ctx, path, out)
	var he *integrations.HTTPError
	if errors.As(err, &he) && he.Status == http.StatusUnauthorized {
		if err := c.login(ctx); err != nil {
			return err
		}
		err = c.api.GetJSON(ctx, path, out)
	}
	if errors.As(err, &he) {
		if he.Status == http.StatusNotFound {
			return fmt.Errorf("%s not found: Orbitale needs Pi-hole v6 or later", he.Path)
		}
		return fmt.Errorf("Pi-hole returned %w", he)
	}
	return err
}

type summary struct {
	Queries struct {
		Total   float64 `json:"total"`
		Blocked float64 `json:"blocked"`
	} `json:"queries"`
}

type blocking struct {
	Blocking string `json:"blocking"`
}

type version struct {
	Version struct {
		Core struct {
			Local struct {
				Version string `json:"version"`
			} `json:"local"`
		} `json:"core"`
	} `json:"version"`
}

type history struct {
	History []struct {
		Timestamp float64 `json:"timestamp"`
		Total     float64 `json:"total"`
		Blocked   float64 `json:"blocked"`
	} `json:"history"`
}

type topDomains struct {
	Domains []struct {
		Domain string  `json:"domain"`
		Count  float64 `json:"count"`
	} `json:"domains"`
}

type topClients struct {
	Clients []struct {
		IP    string  `json:"ip"`
		Name  string  `json:"name"`
		Count float64 `json:"count"`
	} `json:"clients"`
}

type upstreams struct {
	Upstreams []struct {
		Count      float64 `json:"count"`
		Statistics struct {
			Response float64 `json:"response"` // seconds
		} `json:"statistics"`
	} `json:"upstreams"`
}

// Test logs in, reads the summary and logs out again, so that a test does
// not hold one of Pi-hole's few session seats.
func (c *Client) Test(ctx context.Context) (integrations.TestResult, error) {
	defer c.logout(context.WithoutCancel(ctx))
	var s summary
	if err := c.get(ctx, "/api/stats/summary", &s); err != nil {
		return integrations.TestResult{}, err
	}
	var v version
	_ = c.get(ctx, "/api/info/version", &v)
	return integrations.TestResult{
		Summary: strings.TrimSpace("Pi-hole " + v.Version.Core.Local.Version),
		Counts:  map[string]int{"queries": int(s.Queries.Total)},
	}, nil
}

// Poll reads the blocking state and the statistics of the last 24 hours.
func (c *Client) Poll(ctx context.Context) (integrations.Result, error) {
	var s summary
	if err := c.get(ctx, "/api/stats/summary", &s); err != nil {
		return integrations.Result{}, err
	}
	var b blocking
	if err := c.get(ctx, "/api/dns/blocking", &b); err != nil {
		return integrations.Result{}, err
	}
	var v version
	_ = c.get(ctx, "/api/info/version", &v)
	var h history
	if err := c.get(ctx, "/api/history", &h); err != nil {
		return integrations.Result{}, err
	}
	var qd, bd topDomains
	var tc topClients
	var up upstreams
	for _, r := range []struct {
		path string
		out  any
	}{
		{"/api/stats/top_domains?count=10", &qd},
		{"/api/stats/top_domains?blocked=true&count=10", &bd},
		{"/api/stats/top_clients?count=10", &tc},
		{"/api/stats/upstreams", &up},
	} {
		if err := c.get(ctx, r.path, r.out); err != nil {
			return integrations.Result{}, err
		}
	}
	now := c.now()
	queries, blocked := hourly(h, now)
	d := &integrations.DNSStats{
		Instance:      c.instance,
		Source:        Type,
		Version:       v.Version.Core.Local.Version,
		Protection:    b.Blocking == "enabled",
		Queries:       s.Queries.Total,
		Blocked:       s.Queries.Blocked,
		AvgMs:         avgMs(up),
		HourlyQueries: queries,
		HourlyBlocked: blocked,
		PeriodHours:   24,
		TopQueried:    domains(qd),
		TopBlocked:    domains(bd),
		TopClients:    clients(tc),
		Updated:       now.Unix(),
	}
	res := integrations.Result{DNS: d}
	if b.Blocking == "failed" {
		res.Warnings = []string{"blocking failed to start: check Pi-hole's diagnosis page"}
	}
	return res, nil
}

// hourly folds Pi-hole's 10-minute history into 24 hourly buckets, oldest
// first, ending with the current hour.
func hourly(h history, now time.Time) (queries, blocked []float64) {
	queries, blocked = make([]float64, 24), make([]float64, 24)
	last := now.Unix() / 3600
	for _, e := range h.History {
		i := 23 - int(last-int64(e.Timestamp)/3600)
		if i < 0 || i > 23 {
			continue
		}
		queries[i] += e.Total
		blocked[i] += e.Blocked
	}
	return queries, blocked
}

// avgMs is the mean answer time over all destinations, weighted by query
// count. Cache and blocklist answers count as instant, as in AdGuard.
func avgMs(u upstreams) float64 {
	var n, sum float64
	for _, e := range u.Upstreams {
		n += e.Count
		sum += e.Count * e.Statistics.Response
	}
	if n == 0 {
		return 0
	}
	return sum / n * 1000
}

func domains(t topDomains) []integrations.TopEntry {
	out := make([]integrations.TopEntry, 0, len(t.Domains))
	for _, d := range t.Domains {
		out = append(out, integrations.TopEntry{Name: d.Domain, Count: d.Count})
	}
	return sorted(out)
}

func clients(t topClients) []integrations.TopEntry {
	out := make([]integrations.TopEntry, 0, len(t.Clients))
	for _, c := range t.Clients {
		name := c.Name
		if name == "" {
			name = c.IP
		}
		out = append(out, integrations.TopEntry{Name: name, Count: c.Count})
	}
	return sorted(out)
}

func sorted(out []integrations.TopEntry) []integrations.TopEntry {
	sort.SliceStable(out, func(i, j int) bool { return out[i].Count > out[j].Count })
	if len(out) > 10 {
		out = out[:10]
	}
	return out
}
