package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/XAER/orbitale/internal/auth"
	"github.com/XAER/orbitale/internal/integrations"
	"github.com/XAER/orbitale/internal/metrics"
	"github.com/XAER/orbitale/internal/secrets"
)

var fakePolls atomic.Int64

type fakeInst struct{ id, secret string }

func (f fakeInst) Test(context.Context) (integrations.TestResult, error) {
	if f.secret != "s3cret" {
		return integrations.TestResult{}, &integrations.ErrUntrustedCert{Fingerprint: "AA:BB", Err: io.EOF}
	}
	return integrations.TestResult{Summary: "Fake 1.0", Counts: map[string]int{"vms": 1}}, nil
}

func (f fakeInst) Poll(context.Context) (integrations.Result, error) {
	fakePolls.Add(1)
	return integrations.Result{
		Hosts: []integrations.HostBatch{{Name: "node1", Batch: metrics.Batch{
			Host:    metrics.HostInfo{Hostname: "node1", Source: "fake"},
			Samples: []metrics.Sample{{Metric: metrics.CPUUsagePercent, Value: 12}},
		}}},
		Guests: []integrations.Guest{{ID: f.id + "/vm/1", Kind: "vm", Name: "web", Node: "node1", Status: "running", Instance: f.id}},
	}, nil
}

func init() {
	integrations.Register(integrations.Definition{
		Type: "fake", Name: "Fake", Icon: "fake", Category: integrations.CategoryHome,
		Fields: []integrations.Field{
			{Key: "url", Type: integrations.FieldURL, Required: true},
			{Key: "secret", Type: integrations.FieldSecret, Required: true},
		},
		DefaultInterval: time.Hour,
		New: func(id string, s integrations.Settings) (integrations.Instance, error) {
			return fakeInst{id: id, secret: s.String("secret")}, nil
		},
	})
}

type client struct {
	t    *testing.T
	base string
	http *http.Client
}

func (c *client) do(method, path string, body any, origin string) (int, map[string]any) {
	c.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, c.base+path, rd)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func TestAdminAndIntegrationsFlow(t *testing.T) {
	srv, ts := newTestServer(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a, err := auth.New(ctx, srv.store)
	if err != nil {
		t.Fatal(err)
	}
	box, _, err := secrets.Load("", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.EnableAdmin(ctx, a, box); err != nil {
		t.Fatal(err)
	}
	jar, _ := cookiejar.New(nil)
	c := &client{t: t, base: ts.URL, http: &http.Client{Jar: jar}}

	if code, body := c.do("GET", "/api/v1/auth", nil, ""); code != 200 || body["setupRequired"] != true {
		t.Fatalf("auth status %d %v", code, body)
	}
	if code, _ := c.do("GET", "/api/v1/integrations", nil, ""); code != 401 {
		t.Fatalf("want 401 before login, got %d", code)
	}
	if code, _ := c.do("POST", "/api/v1/auth/setup", map[string]string{"code": a.SetupCode(), "password": "longenough1"}, "http://evil.example"); code != 403 {
		t.Fatalf("cross-origin setup: %d", code)
	}
	if code, body := c.do("POST", "/api/v1/auth/setup", map[string]string{"code": a.SetupCode(), "password": "longenough1"}, ts.URL); code != 204 {
		t.Fatalf("setup %d %v", code, body)
	}

	// Test with the wrong secret reports the certificate, like Proxmox would.
	code, body := c.do("POST", "/api/v1/integrations/test", map[string]any{"type": "fake", "settings": map[string]any{"url": "https://x", "secret": "nope"}}, "")
	if code != 200 || body["ok"] != false || body["untrustedCert"] == nil {
		t.Fatalf("test %d %v", code, body)
	}
	code, body = c.do("POST", "/api/v1/integrations", map[string]any{"type": "fake", "name": "Lab", "settings": map[string]any{"url": "https://x", "secret": "s3cret"}}, "")
	if code != 201 {
		t.Fatalf("create %d %v", code, body)
	}
	id := body["id"].(string)
	if !strings.HasPrefix(id, "fake-") {
		t.Fatalf("id %q", id)
	}
	if sec := body["settings"].(map[string]any)["secret"]; sec.(map[string]any)["set"] != true {
		t.Fatalf("secret not redacted: %v", body["settings"])
	}
	stored, _ := srv.store.Integration(ctx, id)
	if v := stored.Settings["secret"].(string); !secrets.IsSealed(v) {
		t.Fatalf("secret stored in clear: %q", v)
	}

	// The poller ran: host and guest are visible without login.
	deadline := time.Now().Add(2 * time.Second)
	for len(srv.state.guests.all()) == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	anon := &client{t: t, base: ts.URL, http: http.DefaultClient}
	_, hosts := anon.do("GET", "/api/v1/hosts", nil, "")
	if gs := hosts["guests"].([]any); len(gs) != 1 {
		t.Fatalf("guests %v", hosts["guests"])
	}
	if hs := hosts["hosts"].([]any); len(hs) != 1 || hs[0].(map[string]any)["info"].(map[string]any)["source"] != "fake" {
		t.Fatalf("hosts %v", hosts["hosts"])
	}

	// Re-testing and updating an existing instance keeps the stored secret.
	code, body = c.do("POST", "/api/v1/integrations/test", map[string]any{"id": id, "type": "fake", "settings": map[string]any{"url": "https://x", "secret": map[string]bool{"set": true}}}, "")
	if body["ok"] != true {
		t.Fatalf("retest %d %v", code, body)
	}
	code, body = c.do("PUT", "/api/v1/integrations/"+id, map[string]any{"name": "Lab 2", "settings": map[string]any{"url": "https://y"}, "enabled": false}, "")
	if code != 200 || body["name"] != "Lab 2" || body["enabled"] != false || body["status"].(map[string]any)["state"] != "disabled" {
		t.Fatalf("update %d %v", code, body)
	}
	stored, _ = srv.store.Integration(ctx, id)
	if plain, _ := box.Open(stored.Settings["secret"].(string)); plain != "s3cret" {
		t.Fatal("secret lost on update")
	}
	// Toggling only "enabled" keeps every setting.
	if code, body := c.do("PUT", "/api/v1/integrations/"+id, map[string]any{"enabled": true}, ""); code != 200 || body["settings"].(map[string]any)["url"] != "https://y" {
		t.Fatalf("enable %d %v", code, body)
	}
	if code, body := c.do("POST", "/api/v1/integrations", map[string]any{"type": "fake", "settings": map[string]any{"url": "https://x"}}, ""); code != 400 || body["field"] != "secret" {
		t.Fatalf("missing secret: %d %v", code, body)
	}

	if code, _ := c.do("DELETE", "/api/v1/integrations/"+id, nil, ""); code != 204 {
		t.Fatalf("delete %d", code)
	}
	if len(srv.state.guests.all()) != 0 {
		t.Fatal("guests survived delete")
	}
	if code, _ := c.do("POST", "/api/v1/auth/logout", nil, ""); code != 204 {
		t.Fatal("logout")
	}
	if code, _ := c.do("GET", "/api/v1/integrations", nil, ""); code != 401 {
		t.Fatal("still logged in after logout")
	}
}

func TestAgentWinsOverIntegration(t *testing.T) {
	srv, ts := newTestServer(t)
	now := time.Now().Unix()
	if resp := post(t, ts.URL, token, false, batch("node1", now, 77)); resp.StatusCode != 204 {
		t.Fatal(resp.Status)
	}
	srv.ApplyResult("fake-x", "fake", integrations.Result{Hosts: []integrations.HostBatch{{Name: "node1", Batch: metrics.Batch{
		Host: metrics.HostInfo{Hostname: "node1", Source: "fake"}, Samples: []metrics.Sample{{Metric: metrics.CPUUsagePercent, Value: 1}},
	}}}}, time.Now())
	snap := srv.live.Snapshot()
	if len(snap) != 1 || snap[0].CPUPercent != 77 || snap[0].Info.Source != "" {
		t.Fatalf("agent data overwritten: %+v", snap)
	}
}
