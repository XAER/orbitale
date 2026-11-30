package integrations

import (
	"context"
	"crypto/x509"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCertProber(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer srv.Close()
	addr := strings.TrimPrefix(srv.URL, "https://")

	// Unknown CA: the certificate is read but not valid. Wildcards and
	// names without a dot are not probed.
	p := NewCertProber(addr)
	got := p.Probe(context.Background(), []string{"example.com", "*.wild.lan", "nodot"})
	c := got["example.com"]
	if len(got) != 1 || c == nil || c.NotAfter == 0 || c.Valid == nil || *c.Valid || c.Reason != "untrusted" {
		t.Fatalf("untrusted: %v %+v", got, c)
	}

	// Trusted CA: valid for its name, "another name" for others.
	SetExtraRoots([]*x509.Certificate{srv.Certificate()})
	defer extraRoots.Store(nil)
	p = NewCertProber(addr)
	got = p.Probe(context.Background(), []string{"example.com", "other.lan"})
	if c := got["example.com"]; c == nil || c.Valid == nil || !*c.Valid || c.Error != "" {
		t.Fatalf("trusted: %+v", c)
	}
	if c := got["other.lan"]; c == nil || *c.Valid || c.Reason != "name" {
		t.Fatalf("wrong name: %+v", c)
	}

	// Cached: closing the server does not change the answer.
	srv.Close()
	again := p.Probe(context.Background(), []string{"example.com"})
	if c := again["example.com"]; c == nil || !*c.Valid {
		t.Fatalf("cache: %+v", c)
	}
	// Unreachable: an error, kept for a shorter time.
	q := NewCertProber(addr)
	if c := q.Probe(context.Background(), []string{"example.com"})["example.com"]; c == nil || c.Error == "" || c.Valid != nil {
		t.Fatalf("unreachable: %+v", c)
	}
}
