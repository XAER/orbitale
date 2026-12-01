// Package caddy reads the sites of Caddy 2 from its admin API (the JSON
// config, which a Caddyfile is adapted to) and checks their certificates.
package caddy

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
)

// Type is the integration type id.
const Type = "caddy"

const example = "http://192.168.1.13:2020"

func init() {
	integrations.Register(Definition())
}

// Definition describes the settings shown in the wizard.
func Definition() integrations.Definition {
	fields := integrations.TLSFields(example)
	fields = append(fields[:1], append(integrations.ProxyCertFields(), fields[1:]...)...)
	return integrations.Definition{
		Type:            Type,
		Name:            "Caddy",
		Category:        integrations.CategoryNetwork,
		Icon:            "caddy",
		Fields:          fields,
		DefaultInterval: 30 * time.Second,
		New:             New,
	}
}

// Client polls one Caddy admin API.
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
		case http.StatusForbidden:
			return fmt.Errorf("Caddy refused the request (403): with the read-only site from the README, check that it allows this server's address; with the admin API itself, add %s to its origins", c.api.Base.Host)
		case http.StatusNotFound:
			return fmt.Errorf("%s not found: is this the Caddy admin API, or the read-only site from the README?", he.Path)
		}
		return fmt.Errorf("Caddy returned %w", he)
	}
	return err
}

type config struct {
	Apps struct {
		HTTP struct {
			Servers map[string]server `json:"servers"`
		} `json:"http"`
	} `json:"apps"`
}

type server struct {
	Listen         []string        `json:"listen"`
	Routes         []route         `json:"routes"`
	TLSPolicies    json.RawMessage `json:"tls_connection_policies"`
	AutomaticHTTPS *struct {
		Disable bool     `json:"disable"`
		Skip    []string `json:"skip"`
	} `json:"automatic_https"`
}

type route struct {
	Match  []matcher `json:"match"`
	Handle []handler `json:"handle"`
}

type matcher struct {
	Host []string `json:"host"`
	Path []string `json:"path"`
}

type handler struct {
	Handler    string          `json:"handler"`
	Routes     []route         `json:"routes"`
	Upstreams  []upstream      `json:"upstreams"`
	StatusCode json.RawMessage `json:"status_code"`
	// Headers is a map of values for static_response but an object of
	// operations for reverse_proxy (header_up) and headers, so it is read
	// only where it is needed.
	Headers json.RawMessage `json:"headers"`
}

// location is the redirect target of a static_response, if any.
func (h handler) location() string {
	var hs map[string][]string
	if json.Unmarshal(h.Headers, &hs) != nil {
		return ""
	}
	if loc := hs["Location"]; len(loc) > 0 {
		return loc[0]
	}
	return ""
}

type upstream struct {
	Dial string `json:"dial"`
}

type upstreamState struct {
	Address string `json:"address"`
	Fails   int    `json:"fails"`
	Healthy *bool  `json:"healthy"` // older Caddy versions
}

// Test reads the config and counts the sites.
func (c *Client) Test(ctx context.Context) (integrations.TestResult, error) {
	routes, err := c.routes(ctx)
	if err != nil {
		return integrations.TestResult{}, err
	}
	return integrations.TestResult{Summary: "Caddy admin API on " + c.api.Base.Host, Counts: map[string]int{"routes": len(routes)}}, nil
}

// Poll reads the config, the upstream counters and the certificates.
func (c *Client) Poll(ctx context.Context) (integrations.Result, error) {
	routes, err := c.routes(ctx)
	if err != nil {
		return integrations.Result{}, err
	}
	var warnings []string
	var states []upstreamState
	if err := c.get(ctx, "/reverse_proxy/upstreams", &states); err != nil {
		warnings = append(warnings, "upstream health: "+err.Error())
	}
	fails := map[string]upstreamState{}
	for _, s := range states {
		fails[s.Address] = s
	}
	for i := range routes {
		for j := range routes[i].Upstreams {
			u := &routes[i].Upstreams[j]
			if s, ok := fails[u.Address]; ok {
				switch {
				case s.Healthy != nil && !*s.Healthy, s.Fails > 0:
					u.Status = "down"
				case s.Healthy != nil:
					u.Status = "up"
				}
			}
		}
	}
	integrations.AttachCerts(ctx, c.prober, routes)
	return integrations.Result{Proxy: &integrations.Proxy{Source: Type, App: "Caddy", Routes: routes}, Warnings: warnings}, nil
}

func (c *Client) routes(ctx context.Context) ([]integrations.ProxyRoute, error) {
	var cfg config
	if err := c.get(ctx, "/config/", &cfg); err != nil {
		return nil, err
	}
	return Routes(cfg), nil
}

// Routes flattens the servers' route trees into one route per site and
// path, in host order.
func Routes(cfg config) []integrations.ProxyRoute {
	names := make([]string, 0, len(cfg.Apps.HTTP.Servers))
	for n := range cfg.Apps.HTTP.Servers {
		names = append(names, n)
	}
	sort.Strings(names)
	var out []integrations.ProxyRoute
	index := map[string]int{}
	for _, n := range names {
		srv := cfg.Apps.HTTP.Servers[n]
		tls := len(srv.TLSPolicies) > 0 && string(srv.TLSPolicies) != "null"
		for _, l := range srv.Listen {
			if strings.HasSuffix(l, ":443") {
				tls = true
			}
		}
		if srv.AutomaticHTTPS != nil && srv.AutomaticHTTPS.Disable && len(srv.TLSPolicies) == 0 {
			tls = false
		}
		w := walker{server: n, tls: tls, out: &out, index: index}
		for i, r := range srv.Routes {
			w.route(r, nil, "", strconv.Itoa(i))
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := first(out[i].Hosts), first(out[j].Hosts)
		if a != b {
			return a < b
		}
		return out[i].Path < out[j].Path
	})
	return out
}

func first(s []string) string {
	if len(s) == 0 {
		return "￿"
	}
	return s[0]
}

type walker struct {
	server string
	tls    bool
	out    *[]integrations.ProxyRoute
	index  map[string]int
}

// route visits one route with the hosts and path its parents matched.
func (w walker) route(r route, hosts []string, path, id string) {
	for _, m := range r.Match {
		if len(m.Host) > 0 {
			hosts = lower(m.Host)
		}
		if len(m.Path) > 0 && path == "" {
			path = m.Path[0]
		}
	}
	for hi, h := range r.Handle {
		switch h.Handler {
		case "subroute":
			for i, sub := range h.Routes {
				w.route(sub, hosts, path, fmt.Sprintf("%s/%d/%d", id, hi, i))
			}
		case "reverse_proxy":
			var ups []integrations.ProxyUpstream
			for _, u := range h.Upstreams {
				ups = append(ups, integrations.ProxyUpstream{Address: u.Dial})
			}
			if adminWindow(ups) {
				continue // the read-only site Orbitale reads Caddy through
			}
			w.add(hosts, path, id, "proxy", ups, "")
		case "file_server":
			w.add(hosts, path, id, "files", nil, "")
		case "static_response":
			if loc := h.location(); loc != "" {
				w.add(hosts, path, id, "redirect", nil, loc)
			}
		}
	}
}

func (w walker) add(hosts []string, path, id, kind string, ups []integrations.ProxyUpstream, target string) {
	key := w.server + "|" + strings.Join(hosts, ",") + "|" + path + "|" + kind
	if i, ok := w.index[key]; ok {
		(*w.out)[i].Upstreams = append((*w.out)[i].Upstreams, ups...)
		return
	}
	w.index[key] = len(*w.out)
	*w.out = append(*w.out, integrations.ProxyRoute{
		ID:        w.server + "/" + id,
		Hosts:     append([]string{}, hosts...),
		Path:      path,
		Kind:      kind,
		Upstreams: ups,
		Target:    target,
		TLS:       w.tls && len(hosts) > 0,
		Status:    "enabled",
	})
}

func lower(in []string) []string {
	out := make([]string, len(in))
	for i, s := range in {
		out[i] = strings.ToLower(s)
	}
	return out
}

// adminWindow reports whether a proxy only forwards to Caddy's own admin API
// on this machine, like the read-only site the README suggests for Orbitale.
func adminWindow(ups []integrations.ProxyUpstream) bool {
	if len(ups) == 0 {
		return false
	}
	for _, u := range ups {
		switch u.Address {
		case "localhost:2019", "127.0.0.1:2019", "[::1]:2019":
		default:
			return false
		}
	}
	return true
}
