package server

import (
	"net/http"
	"testing"
	"time"

	"github.com/XAER/orbitale/internal/integrations"
	"github.com/XAER/orbitale/internal/metrics"
)

func TestMonitorsContainersDNS(t *testing.T) {
	srv, ts := newTestServer(t)
	srv.state.setName("ag", "AdGuard casa")
	up := 12.0
	now := time.Now()
	srv.ApplyResult("uk", "uptimekuma", integrations.Result{
		Monitors: []integrations.Monitor{{ID: "uk/b", Name: "beta", Status: "down"}, {ID: "uk/a", Name: "Alpha", Status: "up", ResponseMs: &up}},
		Samples: []integrations.HostSamples{{Host: integrations.MonitorHost, Samples: []metrics.Sample{
			{Metric: "monitor_up", Labels: map[string]string{"monitor": "uk/a"}, Value: 1},
		}}},
	}, now)
	srv.ApplyResult("pt", "portainer", integrations.Result{Containers: []integrations.Container{{ID: "pt/1/x", Name: "x", Environment: "e"}}}, now)
	srv.ApplyResult("ag", "adguard", integrations.Result{DNS: &integrations.DNSStats{Instance: "ag", Queries: 10}}, now)
	srv.ApplyResult("nas", "synology", integrations.Result{Storage: []integrations.Storage{{Host: "nas", Instance: "nas", Volumes: []integrations.StorageVolume{{ID: "v1", Status: "normal"}}}}}, now)

	c := &client{t: t, base: ts.URL, http: http.DefaultClient}
	_, body := c.do("GET", "/api/v1/hosts", nil, "")
	mons := body["monitors"].([]any)
	if len(mons) != 2 || mons[0].(map[string]any)["name"] != "Alpha" {
		t.Fatalf("monitors sorted by name: %v", mons)
	}
	if n := len(body["containers"].([]any)); n != 1 {
		t.Fatalf("containers: %d", n)
	}
	dns := body["dns"].([]any)
	if len(dns) != 1 || dns[0].(map[string]any)["name"] != "AdGuard casa" {
		t.Fatalf("dns gets the integration name: %v", dns)
	}
	if st := body["storage"].([]any); len(st) != 1 || st[0].(map[string]any)["host"] != "nas" {
		t.Fatalf("storage: %v", st)
	}
	// Monitor history lives under the pseudo-host and is not a machine.
	_, series := c.do("GET", "/api/v1/series?metric=monitor_up&range=1h&host="+integrations.MonitorHost, nil, "")
	if s := series["series"].([]any); len(s) != 1 {
		t.Fatalf("monitor series: %v", series)
	}
	if hosts := body["hosts"].([]any); len(hosts) != 0 {
		t.Fatalf("monitors must not create hosts: %v", hosts)
	}

	srv.Forget("uk")
	srv.Forget("ag")
	srv.Forget("nas")
	_, body = c.do("GET", "/api/v1/storage", nil, "")
	if n := len(body["storage"].([]any)); n != 0 {
		t.Fatalf("forget storage: %d", n)
	}
	_, body = c.do("GET", "/api/v1/monitors", nil, "")
	if n := len(body["monitors"].([]any)); n != 0 {
		t.Fatalf("forget monitors: %d", n)
	}
	_, body = c.do("GET", "/api/v1/dns", nil, "")
	if n := len(body["dns"].([]any)); n != 0 {
		t.Fatalf("forget dns: %d", n)
	}
	_, body = c.do("GET", "/api/v1/containers", nil, "")
	if n := len(body["containers"].([]any)); n != 1 {
		t.Fatalf("other instances stay: %d", n)
	}
}

func TestMedia(t *testing.T) {
	srv, ts := newTestServer(t)
	srv.state.setName("jf", "Jellyfin")
	srv.state.setName("son", "Sonarr")
	srv.state.setName("qb", "qBittorrent")
	now := time.Now()
	srv.ApplyResult("son", "arr", integrations.Result{Media: &integrations.Media{Kind: integrations.MediaArr, App: "Sonarr"}}, now)
	srv.ApplyResult("qb", "qbittorrent", integrations.Result{Media: &integrations.Media{Kind: integrations.MediaDownloads, Transfer: &integrations.MediaTransfer{Total: 3}}}, now)
	srv.ApplyResult("jf", "jellyfin", integrations.Result{Media: &integrations.Media{Kind: integrations.MediaServer, Streams: []integrations.MediaStream{{ID: "s", Title: "Dune"}}}}, now)

	c := &client{t: t, base: ts.URL, http: http.DefaultClient}
	_, body := c.do("GET", "/api/v1/media", nil, "")
	list := body["media"].([]any)
	kinds := []string{}
	for _, m := range list {
		mm := m.(map[string]any)
		kinds = append(kinds, mm["kind"].(string)+":"+mm["name"].(string)+":"+mm["instance"].(string))
	}
	if len(kinds) != 3 || kinds[0] != "server:Jellyfin:jf" || kinds[1] != "downloads:qBittorrent:qb" || kinds[2] != "arr:Sonarr:son" {
		t.Fatalf("media order and names: %v", kinds)
	}
	srv.Forget("jf")
	_, body = c.do("GET", "/api/v1/media", nil, "")
	if n := len(body["media"].([]any)); n != 2 {
		t.Fatalf("forgotten instance still listed: %d", n)
	}
}

func TestValues(t *testing.T) {
	srv, ts := newTestServer(t)
	srv.state.setName("ha", "Home Assistant")
	srv.state.setName("j", "Router")
	now := time.Now()
	n := 21.5
	srv.ApplyResult("j", "json", integrations.Result{Values: []integrations.Value{{Key: "wan.up", Label: "WAN", Value: "true", State: "on"}}}, now)
	srv.ApplyResult("ha", "homeassistant", integrations.Result{Values: []integrations.Value{{Key: "sensor.t", Label: "T", Value: "21.5", Number: &n, Unit: "°C"}}}, now)
	srv.ApplyResult("ha", "homeassistant", integrations.Result{}, now) // a type without values leaves them alone

	c := &client{t: t, base: ts.URL, http: http.DefaultClient}
	_, body := c.do("GET", "/api/v1/values", nil, "")
	list := body["values"].([]any)
	if len(list) != 2 {
		t.Fatalf("values: %v", list)
	}
	first := list[0].(map[string]any)
	if first["name"] != "Home Assistant" || first["source"] != "homeassistant" || first["instance"] != "ha" || first["updated"].(float64) == 0 {
		t.Fatalf("first set: %v", first)
	}
	if v := first["values"].([]any)[0].(map[string]any); v["number"] != 21.5 || v["unit"] != "°C" {
		t.Errorf("value: %v", v)
	}
	srv.Forget("ha")
	_, body = c.do("GET", "/api/v1/values", nil, "")
	if n := len(body["values"].([]any)); n != 1 {
		t.Fatalf("forgotten instance still listed: %d", n)
	}
}

func TestProxies(t *testing.T) {
	srv, ts := newTestServer(t)
	srv.state.setName("tr", "Traefik")
	srv.ApplyResult("tr", "traefik", integrations.Result{Proxy: &integrations.Proxy{Source: "traefik", App: "Traefik", Routes: []integrations.ProxyRoute{
		{ID: "a@docker", Hosts: []string{"a.lan"}, Kind: "proxy", TLS: true, Status: "enabled"},
	}}}, time.Now())
	c := &client{t: t, base: ts.URL, http: http.DefaultClient}
	_, body := c.do("GET", "/api/v1/proxies", nil, "")
	list := body["proxies"].([]any)
	if len(list) != 1 {
		t.Fatalf("proxies: %v", list)
	}
	p := list[0].(map[string]any)
	if p["name"] != "Traefik" || p["instance"] != "tr" || len(p["routes"].([]any)) != 1 || p["updated"].(float64) == 0 {
		t.Fatalf("proxy: %v", p)
	}
	srv.Forget("tr")
	_, body = c.do("GET", "/api/v1/proxies", nil, "")
	if n := len(body["proxies"].([]any)); n != 0 {
		t.Fatalf("forgotten proxy still listed: %d", n)
	}
}
