package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/XAER/orbitale/internal/icons"
)

const svgIcon = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1 1"><rect width="1" height="1"/></svg>`

func getIcon(srv *Server, typ string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/v1/integrations/types/"+typ+"/icon", nil)
	req.SetPathValue("type", typ)
	srv.handleIntegrationTypeIcon(rec, req)
	return rec
}

func TestIntegrationTypeIcon(t *testing.T) {
	var hits atomic.Int64
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path != "/svg/fake.svg" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/svg+xml")
		w.Write([]byte(svgIcon))
	}))
	defer cdn.Close()
	old := icons.DashboardIconsBase
	icons.DashboardIconsBase = cdn.URL
	defer func() { icons.DashboardIconsBase = old }()

	srv, _ := newTestServer(t)

	// The first request never waits for the CDN: 404, download in the background.
	if rec := getIcon(srv, "fake"); rec.Code != 404 {
		t.Fatalf("first request %d", rec.Code)
	}
	deadline := time.Now().Add(3 * time.Second)
	var rec *httptest.ResponseRecorder
	for time.Now().Before(deadline) {
		if rec = getIcon(srv, "fake"); rec.Code == 200 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if rec.Code != 200 || rec.Body.String() != svgIcon || rec.Header().Get("Content-Security-Policy") == "" {
		t.Fatalf("icon %d %q", rec.Code, rec.Header())
	}
	n := hits.Load()

	// A restarted server reads it from the database, with the CDN gone.
	cdn.Close()
	srv.typeIconCache = typeIcons{}
	if rec := getIcon(srv, "fake"); rec.Code != 200 {
		t.Fatalf("after restart %d", rec.Code)
	}
	if hits.Load() != n {
		t.Fatal("cached icon must not hit the CDN again")
	}
	if rec := getIcon(srv, "nope"); rec.Code != 404 {
		t.Fatalf("unknown type %d", rec.Code)
	}
}

func TestAppIcon(t *testing.T) {
	srv, _ := newTestServer(t)
	get := func(name string) int {
		req := httptest.NewRequest("GET", "/api/v1/icons/"+name, nil)
		req.SetPathValue("name", name)
		rec := httptest.NewRecorder()
		srv.handleAppIcon(rec, req)
		return rec.Code
	}
	// Known names are served once kept; anything else is refused without a fetch.
	b, _ := json.Marshal(icons.Icon{Mime: "image/svg+xml", Data: []byte(svgIcon)})
	if err := srv.store.SetKV(context.Background(), typeIconKey("radarr"), string(b)); err != nil {
		t.Fatal(err)
	}
	if code := get("Radarr"); code != 200 {
		t.Fatalf("radarr %d", code)
	}
	if code := get("not-an-app"); code != 404 {
		t.Fatalf("unknown name %d", code)
	}
}

func TestVersionEndpoint(t *testing.T) {
	srv, _ := newTestServer(t)
	srv.Version = "0.1.0"
	rec := httptest.NewRecorder()
	srv.handleVersion(rec, httptest.NewRequest("GET", "/api/v1/version", nil))
	if rec.Body.String() == "" || !strings.Contains(rec.Body.String(), `"0.1.0"`) {
		t.Fatalf("version %q", rec.Body.String())
	}
}
