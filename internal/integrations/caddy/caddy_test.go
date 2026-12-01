package caddy

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/XAER/orbitale/internal/integrations"
)

// adapted is what `caddy adapt` makes of a Caddyfile with two proxied
// sites (one split by path), a file server and a redirect.
const adapted = `{"apps":{"http":{"servers":{"srv0":{"listen":[":443"],"routes":[
 {"match":[{"host":["jelly.lan"]}],"handle":[{"handler":"subroute","routes":[
   {"handle":[{"handler":"reverse_proxy","upstreams":[{"dial":"192.168.1.30:8096"}]}]}]}],"terminal":true},
 {"match":[{"host":["app.lan"]}],"handle":[{"handler":"subroute","routes":[
   {"match":[{"path":["/api/*"]}],"handle":[{"handler":"reverse_proxy","upstreams":[{"dial":"10.0.0.2:9000"},{"dial":"10.0.0.3:9000"}]}]},
   {"handle":[{"handler":"headers","response":{"set":{"X-Frame-Options":["DENY"]}}},{"handler":"reverse_proxy","headers":{"request":{"set":{"X-Real-Ip":["{http.request.remote.host}"]}}},"upstreams":[{"dial":"10.0.0.2:3000"}]}]}]}],"terminal":true},
 {"match":[{"host":["Docs.lan"]}],"handle":[{"handler":"subroute","routes":[{"handle":[{"handler":"vars","root":"/srv"},{"handler":"file_server"}]}]}],"terminal":true},
 {"match":[{"host":["www.lan"]}],"handle":[{"handler":"subroute","routes":[{"handle":[{"handler":"static_response","headers":{"Location":["https://app.lan{http.request.uri}"]},"status_code":302}]}]}],"terminal":true}
]},"srv1":{"listen":[":8081"],"automatic_https":{"disable":true},"routes":[
 {"handle":[{"handler":"reverse_proxy","upstreams":[{"dial":"localhost:9090"}]}]}]}}}}}`

func TestCaddy(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/config/":
			w.Write([]byte(adapted))
		case "/reverse_proxy/upstreams":
			w.Write([]byte(`[{"address":"10.0.0.3:9000","num_requests":0,"fails":2},{"address":"192.168.1.30:8096","num_requests":1,"fails":0}]`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	inst, err := New("c", integrations.Settings{"url": srv.URL, "check_certs": false})
	if err != nil {
		t.Fatal(err)
	}
	tr, err := inst.Test(context.Background())
	if err != nil || tr.Counts["routes"] != 6 {
		t.Fatalf("test: %+v %v", tr, err)
	}
	res, err := inst.Poll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	r := res.Proxy.Routes
	if len(r) != 6 {
		t.Fatalf("routes: %+v", r)
	}
	app, api, docs, jelly, www, catch := r[0], r[1], r[2], r[3], r[4], r[5]
	if app.Hosts[0] != "app.lan" || app.Path != "" || len(app.Upstreams) != 1 || !app.TLS {
		t.Errorf("app: %+v", app)
	}
	if api.Path != "/api/*" || len(api.Upstreams) != 2 || api.Upstreams[1].Status != "down" || api.Upstreams[0].Status != "" {
		t.Errorf("api: %+v", api)
	}
	if docs.Hosts[0] != "docs.lan" || docs.Kind != "files" {
		t.Errorf("docs: %+v", docs)
	}
	if jelly.Upstreams[0].Address != "192.168.1.30:8096" {
		t.Errorf("jelly: %+v", jelly)
	}
	if www.Kind != "redirect" || !strings.HasPrefix(www.Target, "https://app.lan") {
		t.Errorf("www: %+v", www)
	}
	if len(catch.Hosts) != 0 || catch.TLS || catch.ID != "srv1/0" {
		t.Errorf("catch-all: %+v", catch)
	}
}

func TestCaddyOrigins(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":"host not allowed"}`, http.StatusForbidden)
	}))
	defer srv.Close()
	inst, _ := New("c", integrations.Settings{"url": srv.URL})
	if _, err := inst.Test(context.Background()); err == nil || !strings.Contains(err.Error(), "origins") {
		t.Fatalf("want origins hint, got %v", err)
	}
}

func TestAdminWindowHidden(t *testing.T) {
	var cfg config
	if err := json.Unmarshal([]byte(`{"apps":{"http":{"servers":{"srv1":{"listen":[":2020"],"routes":[
	 {"match":[{"remote_ip":{"ranges":["192.168.1.67"]},"method":["GET"],"path":["/config/*","/reverse_proxy/upstreams"]}],
	  "handle":[{"handler":"subroute","routes":[{"handle":[{"handler":"reverse_proxy","headers":{"request":{"set":{"Host":["localhost:2019"]}}},"upstreams":[{"dial":"localhost:2019"}]}]}]}]},
	 {"handle":[{"handler":"static_response","status_code":403}]}]}}}}}`), &cfg); err != nil {
		t.Fatal(err)
	}
	if routes := Routes(cfg); len(routes) != 0 {
		t.Errorf("the read-only admin site should not be listed: %+v", routes)
	}
}
