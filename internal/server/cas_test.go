package server

import (
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestTrustedCAs(t *testing.T) {
	_, c := adminClient(t)
	anon := &client{t: t, base: c.base, http: http.DefaultClient}
	tlsSrv := httptest.NewTLSServer(http.NotFoundHandler())
	defer tlsSrv.Close()
	certPEM := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: tlsSrv.Certificate().Raw}))

	if code, _ := anon.do("GET", "/api/v1/settings/cas", nil, ""); code != 401 {
		t.Fatal("CAs need admin")
	}
	if code, body := c.do("POST", "/api/v1/settings/cas", map[string]string{"pem": "-----BEGIN PRIVATE KEY-----\nAAAA\n-----END PRIVATE KEY-----"}, ""); code != 400 || body["field"] != "pem" {
		t.Fatalf("private key accepted: %d %v", code, body)
	}
	if code, _ := c.do("POST", "/api/v1/settings/cas", map[string]string{"pem": "hello"}, ""); code != 400 {
		t.Fatal("garbage accepted")
	}
	code, body := c.do("POST", "/api/v1/settings/cas", map[string]string{"pem": certPEM + "\n" + certPEM}, "")
	if code != 200 {
		t.Fatalf("add: %d %v", code, body)
	}
	cas := body["cas"].([]any)
	if len(cas) != 1 {
		t.Fatalf("duplicates are merged: %v", cas)
	}
	id := cas[0].(map[string]any)["id"].(string)
	_, body = c.do("GET", "/api/v1/settings/cas", nil, "")
	if len(body["cas"].([]any)) != 1 {
		t.Fatalf("list: %v", body)
	}
	if code, _ := c.do("DELETE", "/api/v1/settings/cas/"+url.PathEscape(id), nil, ""); code != 204 {
		t.Fatalf("delete: %d", code)
	}
	_, body = c.do("GET", "/api/v1/settings/cas", nil, "")
	if len(body["cas"].([]any)) != 0 {
		t.Fatalf("after delete: %v", body)
	}
}
