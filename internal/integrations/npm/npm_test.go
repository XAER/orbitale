package npm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/XAER/orbitale/internal/integrations"
)

func TestNPM(t *testing.T) {
	logins := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		enc := json.NewEncoder(w)
		switch r.URL.Path {
		case "/api/":
			enc.Encode(map[string]any{"status": "OK", "version": map[string]any{"major": 2, "minor": 12, "revision": 3}})
			return
		case "/api/tokens":
			var in map[string]string
			json.NewDecoder(r.Body).Decode(&in)
			if in["identity"] != "a@b.c" || in["secret"] != "pw" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			logins++
			enc.Encode(map[string]any{"token": "tok" + string(rune('0'+logins)), "expires": "2030-01-01T00:00:00Z"})
			return
		}
		// The first token expires after one use, to check the renewal.
		if a := r.Header.Get("Authorization"); a == "" || a == "Bearer tok1" && r.URL.Path == "/api/nginx/redirection-hosts" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api/nginx/proxy-hosts":
			if r.URL.Query().Get("expand") != "certificate" {
				t.Errorf("expand missing: %s", r.URL.RawQuery)
			}
			w.Write([]byte(`[
 {"id":1,"domain_names":["Jelly.example.com"],"forward_scheme":"http","forward_host":"192.168.1.30","forward_port":8096,"certificate_id":3,"enabled":true,
  "meta":{"nginx_online":true,"nginx_err":null},"certificate":{"nice_name":"jelly.example.com","provider":"letsencrypt","expires_on":"2020-01-02 03:04:05"},
  "locations":[{"path":"/socket","forward_scheme":"http","forward_host":"192.168.1.30","forward_port":8097}]},
 {"id":2,"domain_names":["nas.lan","nas2.lan"],"forward_scheme":"https","forward_host":"192.168.1.20","forward_port":5001,"certificate_id":0,"enabled":0,"meta":{}},
 {"id":3,"domain_names":["bad.lan"],"forward_scheme":"http","forward_host":"x","forward_port":1,"certificate_id":"0","enabled":1,"meta":{"nginx_online":false,"nginx_err":"nginx: [emerg] host not found"}}
]`))
		case "/api/nginx/redirection-hosts":
			w.Write([]byte(`[{"id":7,"domain_names":["www.example.com"],"forward_scheme":"https","forward_domain_name":"example.com","certificate_id":4,"enabled":true,
 "certificate":{"nice_name":"www","provider":"other","expires_on":"2099-01-01T00:00:00.000Z"}}]`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	inst, err := New("n", integrations.Settings{"url": srv.URL + "/api", "email": "a@b.c", "password": "pw"})
	if err != nil {
		t.Fatal(err)
	}
	tr, err := inst.Test(context.Background())
	if err != nil || tr.Summary != "Nginx Proxy Manager 2.12.3" || tr.Counts["routes"] != 5 {
		t.Fatalf("test: %+v %v", tr, err)
	}
	if logins != 2 {
		t.Errorf("logins = %d, want a renewal", logins)
	}
	res, err := inst.Poll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	r := res.Proxy.Routes
	if len(r) != 5 || res.Proxy.Version != "2.12.3" {
		t.Fatalf("routes: %+v", res.Proxy)
	}
	bad, jelly, sock, nas, www := r[0], r[1], r[2], r[3], r[4]
	if bad.Status != "error" || !strings.Contains(bad.Problem, "host not found") || bad.TLS {
		t.Errorf("bad: %+v", bad)
	}
	if jelly.Hosts[0] != "jelly.example.com" || !jelly.TLS || jelly.Upstreams[0].Address != "http://192.168.1.30:8096" ||
		jelly.Cert == nil || jelly.Cert.Issuer != "Let's Encrypt" || jelly.Cert.Valid == nil || *jelly.Cert.Valid ||
		jelly.Cert.NotAfter != time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC).Unix() {
		t.Errorf("jelly: %+v %+v", jelly, jelly.Cert)
	}
	if sock.Path != "/socket" || sock.Upstreams[0].Address != "http://192.168.1.30:8097" || sock.ID != "proxy/1/0" {
		t.Errorf("location: %+v", sock)
	}
	if nas.Status != "disabled" || nas.TLS || len(nas.Hosts) != 2 {
		t.Errorf("nas: %+v", nas)
	}
	if www.Kind != "redirect" || www.Target != "https://example.com" || www.Cert == nil || www.Cert.Valid != nil {
		t.Errorf("www: %+v %+v", www, www.Cert)
	}

	wrong, _ := New("n", integrations.Settings{"url": srv.URL, "email": "a@b.c", "password": "no"})
	if _, err := wrong.Test(context.Background()); err == nil || !strings.Contains(err.Error(), "refused") {
		t.Errorf("wrong password: %v", err)
	}
}
