package icons

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"testing"
)

// 1x1 PNG.
var png, _ = base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==")

func TestFromSite(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(`<html><head><link rel="icon" href="/small.ico" sizes="16x16"><link rel='apple-touch-icon' href=/img/touch.png></head></html>`))
	})
	mux.HandleFunc("/img/touch.png", func(w http.ResponseWriter, _ *http.Request) { w.Write(png) })
	srv := httptest.NewTLSServer(mux) // self-signed, like most homelab services
	defer srv.Close()
	ic, err := New().FromSite(context.Background(), srv.URL)
	if err != nil || ic.Mime != "image/png" {
		t.Fatalf("icon %q %v", ic.Mime, err)
	}
}

func TestFallbackFavicon(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/app/", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("<html>no icons</html>")) })
	mux.HandleFunc("/favicon.ico", func(w http.ResponseWriter, _ *http.Request) { w.Write(png) })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	if _, err := New().FromSite(context.Background(), srv.URL+"/app/"); err != nil {
		t.Fatal(err)
	}
}

func TestDashboardIcons(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/png/proxmox.png", func(w http.ResponseWriter, _ *http.Request) { w.Write(png) })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	old := DashboardIconsBase
	DashboardIconsBase = srv.URL
	defer func() { DashboardIconsBase = old }()
	if _, err := New().FromDashboardIcons(context.Background(), "Proxmox"); err != nil {
		t.Fatal(err)
	}
	// Names Dashboard Icons lacks come from selfh.st.
	fb := http.NewServeMux()
	fb.HandleFunc("/png/immich.png", func(w http.ResponseWriter, _ *http.Request) { w.Write(png) })
	fallback := httptest.NewServer(fb)
	defer fallback.Close()
	oldFB := SelfhstIconsBase
	SelfhstIconsBase = fallback.URL
	defer func() { SelfhstIconsBase = oldFB }()
	if _, err := New().FromDashboardIcons(context.Background(), "immich"); err != nil {
		t.Fatalf("fallback: %v", err)
	}
	if _, err := New().FromDashboardIcons(context.Background(), "nothing-here"); err == nil {
		t.Fatal("missing icon found")
	}
	if _, err := New().FromDashboardIcons(context.Background(), "../etc"); err != ErrBadName {
		t.Fatalf("want ErrBadName, got %v", err)
	}
}

func TestValidate(t *testing.T) {
	if m, err := Validate([]byte(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`), ""); err != nil || m != "image/svg+xml" {
		t.Fatal(m, err)
	}
	if _, err := Validate([]byte("<html>"), "text/html"); err == nil {
		t.Fatal("html accepted")
	}
}
