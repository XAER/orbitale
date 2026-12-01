// Package npm reads the proxy and redirection hosts of Nginx Proxy Manager,
// with their certificates, logging in with a user's email and password.
package npm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/XAER/orbitale/internal/integrations"
)

// Type is the integration type id.
const Type = "npm"

const example = "http://192.168.1.13:81"

func init() {
	integrations.Register(Definition())
}

// Definition describes the settings shown in the wizard.
func Definition() integrations.Definition {
	fields := integrations.TLSFields(example)
	fields = append(fields[:1], append([]integrations.Field{
		{Key: "email", Type: integrations.FieldString, Required: true, Placeholder: "admin@example.com"},
		{Key: "password", Type: integrations.FieldSecret, Required: true},
	}, fields[1:]...)...)
	return integrations.Definition{
		Type:            Type,
		Name:            "Nginx Proxy Manager",
		Category:        integrations.CategoryNetwork,
		Icon:            "nginx-proxy-manager",
		Fields:          fields,
		DefaultInterval: 60 * time.Second,
		New:             New,
	}
}

// Client polls one Nginx Proxy Manager. The token is kept between polls
// and renewed when NPM refuses it.
type Client struct {
	api         *integrations.API
	email, pass string

	mu    sync.Mutex
	token string
}

// New validates settings and builds a client.
func New(_ string, s integrations.Settings) (integrations.Instance, error) {
	api, err := integrations.NewAPI(s, example, 15*time.Second)
	if err != nil {
		return nil, err
	}
	api.Base.Path = strings.TrimSuffix(api.Base.Path, "/api")
	email := strings.TrimSpace(s.String("email"))
	if email == "" {
		return nil, &integrations.FieldError{Field: "email", Reason: "required"}
	}
	if s.String("password") == "" {
		return nil, &integrations.FieldError{Field: "password", Reason: "required"}
	}
	return &Client{api: api, email: email, pass: s.String("password")}, nil
}

type tokenResp struct {
	Token        string `json:"token"`
	Requires2FA  bool   `json:"requires_2fa"`
	ChallengeTok string `json:"challenge_token"`
}

func (c *Client) login(ctx context.Context) error {
	var out tokenResp
	c.api.Header.Del("Authorization")
	err := c.api.PostJSON(ctx, "/api/tokens", map[string]string{"identity": c.email, "secret": c.pass, "scope": "user"}, &out)
	var he *integrations.HTTPError
	if errors.As(err, &he) {
		switch he.Status {
		case http.StatusUnauthorized, http.StatusBadRequest, http.StatusForbidden:
			return &integrations.FieldError{Field: "password", Reason: "Nginx Proxy Manager refused the email or password"}
		case http.StatusNotFound:
			return errors.New("/api/tokens not found: is this the Nginx Proxy Manager admin address (port 81)?")
		}
		return fmt.Errorf("Nginx Proxy Manager returned %w", he)
	}
	if err != nil {
		return err
	}
	if out.Token == "" {
		if out.Requires2FA || out.ChallengeTok != "" {
			return &integrations.FieldError{Field: "email", Reason: "this user has two-factor authentication: create a user without it for Orbitale"}
		}
		return errors.New("Nginx Proxy Manager answered without a token")
	}
	c.token = out.Token
	return nil
}

// get fetches path with the token, logging in first or again when needed.
func (c *Client) get(ctx context.Context, p string, out any) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	for attempt := 0; attempt < 2; attempt++ {
		if c.token == "" {
			if err := c.login(ctx); err != nil {
				return err
			}
		}
		c.api.Header.Set("Authorization", "Bearer "+c.token)
		err := c.api.GetJSON(ctx, p, out)
		var he *integrations.HTTPError
		if errors.As(err, &he) && (he.Status == http.StatusUnauthorized || he.Status == http.StatusForbidden) && attempt == 0 {
			c.token = ""
			continue
		}
		if errors.As(err, &he) {
			return fmt.Errorf("Nginx Proxy Manager returned %w", he)
		}
		return err
	}
	return errors.New("Nginx Proxy Manager keeps refusing the token")
}

type status struct {
	Version struct {
		Major, Minor, Revision int
	} `json:"version"`
}

// flexBool reads true/false and 1/0, which differ across NPM versions.
type flexBool bool

func (b *flexBool) UnmarshalJSON(data []byte) error {
	s := strings.Trim(string(data), `"`)
	*b = flexBool(s == "true" || s == "1")
	return nil
}

type certificate struct {
	NiceName  string `json:"nice_name"`
	Provider  string `json:"provider"`
	ExpiresOn string `json:"expires_on"`
}

type meta struct {
	NginxOnline *bool  `json:"nginx_online"`
	NginxErr    string `json:"nginx_err"`
}

type proxyHost struct {
	ID            int             `json:"id"`
	DomainNames   []string        `json:"domain_names"`
	ForwardScheme string          `json:"forward_scheme"`
	ForwardHost   string          `json:"forward_host"`
	ForwardPort   int             `json:"forward_port"`
	CertificateID json.RawMessage `json:"certificate_id"`
	Certificate   *certificate    `json:"certificate"`
	Enabled       flexBool        `json:"enabled"`
	Meta          meta            `json:"meta"`
	Locations     []struct {
		Path          string `json:"path"`
		ForwardScheme string `json:"forward_scheme"`
		ForwardHost   string `json:"forward_host"`
		ForwardPort   int    `json:"forward_port"`
	} `json:"locations"`
}

type redirHost struct {
	ID                int             `json:"id"`
	DomainNames       []string        `json:"domain_names"`
	ForwardScheme     string          `json:"forward_scheme"`
	ForwardDomainName string          `json:"forward_domain_name"`
	CertificateID     json.RawMessage `json:"certificate_id"`
	Certificate       *certificate    `json:"certificate"`
	Enabled           flexBool        `json:"enabled"`
	Meta              meta            `json:"meta"`
}

func (c *Client) version(ctx context.Context) string {
	var st status
	if err := c.api.GetJSON(ctx, "/api/", &st); err != nil || st.Version.Major == 0 {
		return ""
	}
	return fmt.Sprintf("%d.%d.%d", st.Version.Major, st.Version.Minor, st.Version.Revision)
}

// Test logs in and counts the hosts.
func (c *Client) Test(ctx context.Context) (integrations.TestResult, error) {
	routes, err := c.routes(ctx)
	if err != nil {
		return integrations.TestResult{}, err
	}
	summary := "Nginx Proxy Manager"
	if v := c.version(ctx); v != "" {
		summary += " " + v
	}
	return integrations.TestResult{Summary: summary, Counts: map[string]int{"routes": len(routes)}}, nil
}

// Poll reads proxy and redirection hosts.
func (c *Client) Poll(ctx context.Context) (integrations.Result, error) {
	routes, err := c.routes(ctx)
	if err != nil {
		return integrations.Result{}, err
	}
	return integrations.Result{Proxy: &integrations.Proxy{Source: Type, App: "Nginx Proxy Manager", Version: c.version(ctx), Routes: routes}}, nil
}

func (c *Client) routes(ctx context.Context) ([]integrations.ProxyRoute, error) {
	var proxies []proxyHost
	if err := c.get(ctx, "/api/nginx/proxy-hosts?expand=certificate", &proxies); err != nil {
		return nil, err
	}
	var redirs []redirHost
	if err := c.get(ctx, "/api/nginx/redirection-hosts?expand=certificate", &redirs); err != nil {
		return nil, err
	}
	return Routes(proxies, redirs, time.Now()), nil
}

// Routes turns hosts into routes; custom locations become routes of their
// own with a path.
func Routes(proxies []proxyHost, redirs []redirHost, now time.Time) []integrations.ProxyRoute {
	var out []integrations.ProxyRoute
	for _, p := range proxies {
		r := base("proxy", p.ID, p.DomainNames, p.Enabled, p.Meta, p.CertificateID, p.Certificate, now)
		r.Upstreams = []integrations.ProxyUpstream{{Address: target(p.ForwardScheme, p.ForwardHost, p.ForwardPort)}}
		out = append(out, r)
		for i, l := range p.Locations {
			lr := r
			lr.ID = fmt.Sprintf("proxy/%d/%d", p.ID, i)
			lr.Path = l.Path
			lr.Upstreams = []integrations.ProxyUpstream{{Address: target(l.ForwardScheme, l.ForwardHost, l.ForwardPort)}}
			out = append(out, lr)
		}
	}
	for _, d := range redirs {
		r := base("redirect", d.ID, d.DomainNames, d.Enabled, d.Meta, d.CertificateID, d.Certificate, now)
		r.Kind = "redirect"
		r.Target = d.ForwardScheme + "://" + d.ForwardDomainName
		if d.ForwardScheme == "" || d.ForwardScheme == "auto" {
			r.Target = d.ForwardDomainName
		}
		out = append(out, r)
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

func base(kind string, id int, domains []string, enabled flexBool, m meta, certID json.RawMessage, cert *certificate, now time.Time) integrations.ProxyRoute {
	hosts := make([]string, 0, len(domains))
	for _, d := range domains {
		hosts = append(hosts, strings.ToLower(d))
	}
	r := integrations.ProxyRoute{
		ID:     fmt.Sprintf("%s/%d", kind, id),
		Hosts:  hosts,
		Kind:   "proxy",
		TLS:    hasCert(certID),
		Status: "enabled",
	}
	switch {
	case !bool(enabled):
		r.Status = "disabled"
	case m.NginxOnline != nil && !*m.NginxOnline:
		r.Status = "error"
		r.Problem = strings.TrimSpace(m.NginxErr)
		if r.Problem == "" {
			r.Problem = "nginx rejected this host's config"
		}
	}
	if r.TLS && cert != nil {
		c := &integrations.ProxyCert{Name: cert.NiceName, Issuer: cert.Provider}
		if cert.Provider == "letsencrypt" {
			c.Issuer = "Let's Encrypt"
		}
		if t, ok := parseTime(cert.ExpiresOn); ok {
			c.NotAfter = t.Unix()
			if t.Before(now) {
				valid := false
				c.Valid = &valid
				c.Reason, c.Error = "expired", "expired"
			}
		}
		r.Cert = c
	}
	return r
}

func hasCert(raw json.RawMessage) bool {
	s := strings.Trim(string(raw), `"`)
	if s == "" || s == "null" || s == "0" || s == "false" {
		return false
	}
	if n, err := strconv.Atoi(s); err == nil {
		return n > 0
	}
	return true // "new" while being requested
}

func target(scheme, host string, port int) string {
	if scheme == "" {
		scheme = "http"
	}
	if port == 0 {
		return scheme + "://" + host
	}
	return fmt.Sprintf("%s://%s:%d", scheme, host, port)
}

func parseTime(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	for _, layout := range []string{time.RFC3339, "2006-01-02 15:04:05", "2006-01-02T15:04:05", "2006-01-02 15:04:05Z07:00"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

func first(s []string) string {
	if len(s) == 0 {
		return "\uffff"
	}
	return s[0]
}
