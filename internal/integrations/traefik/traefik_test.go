package traefik

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/XAER/orbitale/internal/integrations"
)

func TestParseRule(t *testing.T) {
	cases := []struct {
		rule  string
		hosts []string
		path  string
	}{
		{"Host(`a.lan`)", []string{"a.lan"}, ""},
		{"Host(`g.lan`) && PathPrefix(`/`)", []string{"g.lan"}, ""},
		{"Host(`A.lan`) || Host(`b.lan`) && PathPrefix(`/api`)", []string{"a.lan", "b.lan"}, "/api"},
		{"Host(`a.lan`, `c.lan`)", []string{"a.lan", "c.lan"}, ""}, // v2 syntax
		{`Host("q.lan")`, []string{"q.lan"}, ""},
		{"HostRegexp(`{sub:[a-z]+}.lan`)", []string{}, ""},
		{"PathPrefix(`/x`)", []string{}, "/x"},
	}
	for _, c := range cases {
		h, p := ParseRule(c.rule)
		if !reflect.DeepEqual(h, c.hosts) || p != c.path {
			t.Errorf("%s: %v %q", c.rule, h, p)
		}
	}
}

func TestTraefik(t *testing.T) {
	// The routed site, served over TLS: the prober reads its certificate.
	site := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer site.Close()
	siteAddr := strings.TrimPrefix(site.URL, "https://")

	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, p, ok := r.BasicAuth(); !ok || u != "admin" || p != "pw" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		enc := json.NewEncoder(w)
		switch r.URL.Path {
		case "/api/version":
			enc.Encode(map[string]any{"Version": "3.2.1", "Codename": "x"})
		case "/api/http/routers":
			enc.Encode([]map[string]any{
				{"name": "dash@internal", "provider": "internal", "status": "enabled", "rule": "PathPrefix(`/api`)", "service": "api@internal"},
				{"name": "jelly@docker", "provider": "docker", "status": "enabled", "rule": "Host(`jelly.lan`)", "service": "jelly", "tls": map[string]any{}},
				{"name": "jelly-http@docker", "provider": "docker", "status": "enabled", "rule": "Host(`jelly.lan`)", "service": "jelly", "middlewares": []string{"https-redirect@file"}},
				{"name": "broken@file", "provider": "file", "status": "disabled", "rule": "Host(`old.lan`)", "service": "gone", "error": []string{"the service \"gone@file\" does not exist"}},
				{"name": "redir@file", "provider": "file", "status": "enabled", "rule": "Host(`www.lan`)", "middlewares": []string{"to-root-redirect"}},
			})
		case "/api/http/services":
			enc.Encode([]map[string]any{
				{"name": "jelly@docker", "provider": "docker", "status": "enabled",
					"loadBalancer": map[string]any{"servers": []map[string]any{{"url": "http://172.18.0.5:8096"}, {"url": "http://172.18.0.6:8096"}}},
					"serverStatus": map[string]any{"http://172.18.0.5:8096": "UP", "http://172.18.0.6:8096": "DOWN"}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer api.Close()

	inst, err := New("t", integrations.Settings{"url": api.URL + "/dashboard/", "username": "admin", "password": "pw", "tls_address": siteAddr})
	if err != nil {
		t.Fatal(err)
	}
	tr, err := inst.Test(context.Background())
	if err != nil || tr.Summary != "Traefik 3.2.1" || tr.Counts["routes"] != 3 {
		t.Fatalf("test: %+v %v", tr, err)
	}
	res, err := inst.Poll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	p := res.Proxy
	if p == nil || p.App != "Traefik" || len(p.Routes) != 3 {
		t.Fatalf("proxy: %+v", p)
	}
	j, old, www := p.Routes[0], p.Routes[1], p.Routes[2]
	if j.ID != "jelly@docker" || !j.TLS || j.Status != "enabled" || len(j.Upstreams) != 2 || j.Upstreams[0].Status != "up" || j.Upstreams[1].Status != "down" || j.Provider != "docker" {
		t.Errorf("jelly: %+v", j)
	}
	// httptest's certificate is for example.com and from an unknown CA: it
	// is read but not valid for jelly.lan.
	if j.Cert == nil || j.Cert.NotAfter == 0 || j.Cert.Valid == nil || *j.Cert.Valid || j.Cert.Error == "" {
		t.Errorf("jelly cert: %+v", j.Cert)
	}
	if old.Status != "disabled" || !strings.Contains(old.Problem, "does not exist") || old.Cert != nil {
		t.Errorf("old: %+v", old)
	}
	if www.Kind != "redirect" || www.TLS {
		t.Errorf("www: %+v", www)
	}

	bad, _ := New("t", integrations.Settings{"url": api.URL, "username": "admin", "password": "no", "check_certs": false})
	if _, err := bad.Test(context.Background()); err == nil || !strings.Contains(err.Error(), "refused") {
		t.Errorf("bad password: %v", err)
	}
}
