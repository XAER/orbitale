package server

import (
	"context"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"testing"

	"github.com/XAER/orbitale/internal/auth"
	"github.com/XAER/orbitale/internal/secrets"
)

func adminClient(t *testing.T) (*Server, *client) {
	t.Helper()
	srv, ts := newTestServer(t)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	a, _ := auth.New(ctx, srv.store)
	box, _, _ := secrets.Load("", t.TempDir())
	if err := srv.EnableAdmin(ctx, a, box); err != nil {
		t.Fatal(err)
	}
	jar, _ := cookiejar.New(nil)
	c := &client{t: t, base: ts.URL, http: &http.Client{Jar: jar}}
	if code, _ := c.do("POST", "/api/v1/auth/setup", map[string]string{"code": a.SetupCode(), "password": "longenough1"}, ""); code != 204 {
		t.Fatal("setup")
	}
	return srv, c
}

func TestLinks(t *testing.T) {
	_, c := adminClient(t)
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/favicon.ico" {
			w.Write([]byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`))
			return
		}
		w.Write([]byte("<html></html>"))
	}))
	defer site.Close()

	code, body := c.do("POST", "/api/v1/links", map[string]any{"title": "", "url": site.URL, "icon": map[string]string{"source": "auto"}}, "")
	if code != 201 || body["iconError"] != nil {
		t.Fatalf("create %d %v", code, body)
	}
	first := body["id"].(string)
	code, body = c.do("POST", "/api/v1/links", map[string]any{"title": "NAS", "url": "nas.lan:5000", "icon": map[string]string{"source": "upload", "data": "data:image/png;base64,bm9wZQ=="}}, "")
	if code != 201 || body["iconError"] == nil {
		t.Fatalf("bad upload should save without icon: %d %v", code, body)
	}
	second := body["id"].(string)
	if code, body := c.do("POST", "/api/v1/links", map[string]any{"url": "javascript:alert(1)"}, ""); code != 400 || body["field"] != "url" {
		t.Fatalf("js url: %d %v", code, body)
	}

	anon := &client{t: t, base: c.base, http: http.DefaultClient}
	_, list := anon.do("GET", "/api/v1/links", nil, "")
	links := list["links"].([]any)
	if len(links) != 2 || links[0].(map[string]any)["id"] != first || links[1].(map[string]any)["url"] != "http://nas.lan:5000" {
		t.Fatalf("links %v", links)
	}
	iconURL := links[0].(map[string]any)["iconUrl"].(string)
	resp, err := http.Get(c.base + iconURL)
	if err != nil || resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "image/svg+xml" || resp.Header.Get("Content-Security-Policy") == "" {
		t.Fatalf("icon %v %v", resp, err)
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()

	if code, _ := c.do("PUT", "/api/v1/links/order", map[string]any{"ids": []string{second, first}}, ""); code != 204 {
		t.Fatal("order")
	}
	if code, _ := c.do("PUT", "/api/v1/links/"+first, map[string]any{"title": "Site", "url": site.URL, "size": "l", "newTab": true, "icon": map[string]string{"source": "keep"}}, ""); code != 200 {
		t.Fatal("update")
	}
	// Leaving newTab out keeps the stored choice.
	if code, _ := c.do("PUT", "/api/v1/links/"+first, map[string]any{"title": "Site", "url": site.URL, "size": "l", "icon": map[string]string{"source": "keep"}}, ""); code != 200 {
		t.Fatal("update without newTab")
	}
	if code, body := c.do("PUT", "/api/v1/links/"+first, map[string]any{"url": site.URL, "size": "xl"}, ""); code != 400 || body["field"] != "size" {
		t.Fatalf("bad size: %d %v", code, body)
	}
	_, list = anon.do("GET", "/api/v1/links", nil, "")
	links = list["links"].([]any)
	if links[0].(map[string]any)["id"] != second || links[1].(map[string]any)["title"] != "Site" || links[1].(map[string]any)["hasIcon"] != true ||
		links[1].(map[string]any)["size"] != "l" || links[0].(map[string]any)["size"] != "m" ||
		links[1].(map[string]any)["newTab"] != true || links[0].(map[string]any)["newTab"] != false {
		t.Fatalf("after reorder/update %v", links)
	}
	if code, _ := anon.do("DELETE", "/api/v1/links/"+first, nil, ""); code != 401 {
		t.Fatal("anonymous delete allowed")
	}
	if code, _ := c.do("DELETE", "/api/v1/links/"+first, nil, ""); code != 204 {
		t.Fatal("delete")
	}
}

func TestAppearance(t *testing.T) {
	_, c := adminClient(t)
	if code, body := c.do("PUT", "/api/v1/appearance", map[string]string{"accent": "red"}, ""); code != 400 || body["field"] != "accent" {
		t.Fatalf("bad accent %d %v", code, body)
	}
	if code, _ := c.do("PUT", "/api/v1/appearance", map[string]string{"accent": "#FF8800", "font": "mono", "radius": "round", "title": " Lab "}, ""); code != 200 {
		t.Fatal("save")
	}
	anon := &client{t: t, base: c.base, http: http.DefaultClient}
	_, a := anon.do("GET", "/api/v1/appearance", nil, "")
	if a["accent"] != "#ff8800" || a["title"] != "Lab" || a["radius"] != "round" {
		t.Fatalf("appearance %v", a)
	}
}
