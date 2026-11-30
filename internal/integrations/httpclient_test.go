package integrations

import (
	"crypto/x509"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestTrustedCAsAndRenewedPins(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) }))
	defer srv.Close()
	t.Cleanup(func() { extraRoots.Store(nil) })
	get := func(opts TLSOptions) error {
		resp, err := NewHTTPClient(opts, 5*time.Second).Get(srv.URL)
		if err == nil {
			resp.Body.Close()
		}
		return err
	}
	stale := strings.Repeat("AB:", 31) + "AB"

	// Unknown CA, no pin: refused as an unknown authority.
	var unknown x509.UnknownAuthorityError
	if err := get(TLSOptions{}); !errors.As(err, &unknown) {
		t.Fatalf("want unknown authority, got %v", err)
	}
	// A stale pin is reported as a changed certificate.
	var changed *ErrCertChanged
	if err := get(TLSOptions{Fingerprint: stale}); !errors.As(err, &changed) {
		t.Fatalf("want changed certificate, got %v", err)
	}

	// Once the CA is trusted, both work: a renewed certificate is accepted.
	SetExtraRoots([]*x509.Certificate{srv.Certificate()})
	if err := get(TLSOptions{}); err != nil {
		t.Fatalf("trusted CA: %v", err)
	}
	if err := get(TLSOptions{Fingerprint: stale}); err != nil {
		t.Fatalf("stale pin with trusted CA: %v", err)
	}
	// Insecure still skips everything.
	SetExtraRoots(nil)
	if err := get(TLSOptions{Insecure: true}); err != nil {
		t.Fatalf("insecure: %v", err)
	}
}
