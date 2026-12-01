// Package traefik reads the HTTP routers and services of Traefik (v2 and v3)
// from its API, and checks the certificates of the routed hosts.
package traefik

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/XAER/orbitale/internal/integrations"
)

// Type is the integration type id.
const Type = "traefik"

const example = "http://192.168.1.13:8080"

func init() {
	integrations.Register(Definition())
}

// Definition describes the settings shown in the wizard.
func Definition() integrations.Definition {
	fields := integrations.TLSFields(example)
	extra := append([]integrations.Field{
		{Key: "username", Type: integrations.FieldString},
		{Key: "password", Type: integrations.FieldSecret},
	}, integrations.ProxyCertFields()...)
	fields = append(fields[:1], append(extra, fields[1:]...)...)
	return integrations.Definition{
		Type:            Type,
		Name:            "Traefik",
		Category:        integrations.CategoryNetwork,
		Icon:            "traefik",
		Fields:          fields,
		DefaultInterval: 30 * time.Second,
		New:             New,
	}
}

// Client polls one Traefik API.
type Client struct {
	api    *integrations.API
	prober *integrations.CertProber
}

// New validates settings and builds a client.
func New(_ string, s integrations.Settings) (integrations.Instance, error) {
	api, err := integrations.NewAPI(s, example, 15*time.Second)
	if err != nil {
		return nil, err
	}
	api.User = strings.TrimSpace(s.String("username"))
	api.Pass = s.String("password")
	// The dashboard URL works too: the API lives next to it.
	api.Base.Path = strings.TrimSuffix(strings.TrimSuffix(api.Base.Path, "/dashboard"), "/api")
	prober, err := integrations.NewProxyProber(s, api)
	if err != nil {
		return nil, err
	}
	return &Client{api: api, prober: prober}, nil
}

func (c *Client) get(ctx context.Context, p string, out any) error {
	err := c.api.GetJSON(ctx, p, out)
	var he *integrations.HTTPError
	if errors.As(err, &he) {
		switch he.Status {
		case http.StatusUnauthorized, http.StatusForbidden:
			return &integrations.FieldError{Field: "password", Reason: "Traefik refused the login: check the username and password of the dashboard"}
		case http.StatusNotFound:
			return fmt.Errorf("%s not found: is the API enabled (api.insecure or a router to api@internal) and is this its address?", he.Path)
		}
		return fmt.Errorf("Traefik returned %w", he)
	}
	return err
}

type version struct {
	Version string `json:"Version"`
}

type router struct {
	Name        string   `json:"name"`
	Provider    string   `json:"provider"`
	Status      string   `json:"status"`
	Rule        string   `json:"rule"`
	Service     string   `json:"service"`
	EntryPoints []string `json:"entryPoints"`
	TLS         *struct {
		CertResolver string `json:"certResolver"`
	} `json:"tls"`
	Middlewares []string `json:"middlewares"`
	Error       []string `json:"error"`
}

type service struct {
	Name         string            `json:"name"`
	Provider     string            `json:"provider"`
	Status       string            `json:"status"`
	ServerStatus map[string]string `json:"serverStatus"`
	LoadBalancer *struct {
		Servers []struct {
			URL string `json:"url"`
		} `json:"servers"`
	} `json:"loadBalancer"`
}

// Test reads the version and counts the routers.
func (c *Client) Test(ctx context.Context) (integrations.TestResult, error) {
	var v version
	if err := c.get(ctx, "/api/version", &v); err != nil {
		return integrations.TestResult{}, err
	}
	routes, err := c.routes(ctx)
	if err != nil {
		return integrations.TestResult{}, err
	}
	return integrations.TestResult{Summary: "Traefik " + v.Version, Counts: map[string]int{"routes": len(routes)}}, nil
}

// Poll reads routers and services, then the certificates.
func (c *Client) Poll(ctx context.Context) (integrations.Result, error) {
	var v version
	if err := c.get(ctx, "/api/version", &v); err != nil {
		return integrations.Result{}, err
	}
	routes, err := c.routes(ctx)
	if err != nil {
		return integrations.Result{}, err
	}
	integrations.AttachCerts(ctx, c.prober, routes)
	return integrations.Result{Proxy: &integrations.Proxy{Source: Type, App: "Traefik", Version: v.Version, Routes: routes}}, nil
}

func (c *Client) routes(ctx context.Context) ([]integrations.ProxyRoute, error) {
	var routers []router
	if err := c.get(ctx, "/api/http/routers?per_page=1000", &routers); err != nil {
		return nil, err
	}
	var services []service
	if err := c.get(ctx, "/api/http/services?per_page=1000", &services); err != nil {
		return nil, err
	}
	return Routes(routers, services), nil
}

// Routes turns routers into routes: internal ones (dashboard, API) are left
// out, and a plain-HTTP router that only redirects to HTTPS is folded into
// its HTTPS twin.
func Routes(routers []router, services []service) []integrations.ProxyRoute {
	svc := map[string]service{}
	for _, s := range services {
		svc[s.Name] = s
	}
	byKey := map[string]int{}
	var out []integrations.ProxyRoute
	sorted := append([]router(nil), routers...)
	// TLS routers first, so their plain twins fold into them.
	sort.SliceStable(sorted, func(i, j int) bool {
		if (sorted[i].TLS != nil) != (sorted[j].TLS != nil) {
			return sorted[i].TLS != nil
		}
		return sorted[i].Name < sorted[j].Name
	})
	for _, r := range sorted {
		if r.Provider == "internal" || strings.HasSuffix(r.Service, "@internal") {
			continue
		}
		hosts, path := ParseRule(r.Rule)
		key := strings.Join(hosts, ",") + "|" + path
		if i, ok := byKey[key]; ok && r.TLS == nil && out[i].TLS {
			continue
		}
		rt := integrations.ProxyRoute{
			ID:       r.Name,
			Hosts:    hosts,
			Path:     path,
			Kind:     "proxy",
			TLS:      r.TLS != nil,
			Status:   "enabled",
			Provider: r.Provider,
			Problem:  strings.Join(r.Error, "; "),
		}
		switch r.Status {
		case "disabled":
			rt.Status = "disabled"
		case "warning":
			rt.Status = "error"
		}
		if rt.Problem != "" && rt.Status == "enabled" {
			rt.Status = "error"
		}
		name := r.Service
		if name != "" && !strings.Contains(name, "@") && r.Provider != "" {
			name += "@" + r.Provider
		}
		if s, ok := svc[name]; ok && s.LoadBalancer != nil {
			for _, srv := range s.LoadBalancer.Servers {
				u := integrations.ProxyUpstream{Address: srv.URL}
				switch s.ServerStatus[srv.URL] {
				case "UP":
					u.Status = "up"
				case "DOWN":
					u.Status = "down"
				}
				rt.Upstreams = append(rt.Upstreams, u)
			}
		} else if name != "" && len(rt.Upstreams) == 0 {
			rt.Target = strings.TrimSuffix(name, "@"+r.Provider)
		}
		if len(rt.Upstreams) == 0 && rt.Target == "" {
			for _, m := range r.Middlewares {
				if strings.Contains(strings.ToLower(m), "redirect") {
					rt.Kind = "redirect"
				}
			}
		}
		byKey[key] = len(out)
		out = append(out, rt)
	}
	sort.SliceStable(out, func(i, j int) bool { return first(out[i].Hosts) < first(out[j].Hosts) })
	return out
}

func first(s []string) string {
	if len(s) == 0 {
		return "￿" // catch-all routes last
	}
	return s[0]
}

var (
	hostRe = regexp.MustCompile(`\bHost\(([^)]*)\)`)
	pathRe = regexp.MustCompile(`\b(?:PathPrefix|Path)\(([^)]*)\)`)
	argRe  = regexp.MustCompile("`([^`]*)`|\"([^\"]*)\"")
)

// ParseRule reads the hosts and the first path of a router rule such as
// Host(`a.lan`) || Host(`b.lan`) && PathPrefix(`/api`). HostRegexp rules
// give no host.
func ParseRule(rule string) ([]string, string) {
	hosts := []string{}
	seen := map[string]bool{}
	for _, m := range hostRe.FindAllStringSubmatch(rule, -1) {
		for _, a := range argRe.FindAllStringSubmatch(m[1], -1) {
			h := strings.ToLower(a[1] + a[2])
			if h != "" && !seen[h] {
				seen[h] = true
				hosts = append(hosts, h)
			}
		}
	}
	path := ""
	if m := pathRe.FindStringSubmatch(rule); m != nil {
		if a := argRe.FindStringSubmatch(m[1]); a != nil {
			path = a[1] + a[2]
		}
		if path == "/" {
			path = ""
		}
	}
	return hosts, path
}
