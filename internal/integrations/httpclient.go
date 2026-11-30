package integrations

import (
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"time"
)

// TLSOptions controls how an integration verifies the server certificate.
type TLSOptions struct {
	// Fingerprint, when set, pins the leaf certificate (SHA-256, hex, colons
	// optional). Homelab services often use self-signed certificates, and
	// pinning is safer than skipping checks. A certificate that does not match
	// is still accepted when it chains to a trusted CA, so renewals by a
	// reverse proxy with its own CA (Caddy "tls internal") keep working.
	Fingerprint string
	// Insecure skips verification entirely. Offered only as an escape hatch.
	Insecure bool
}

// NormalizeFingerprint lowercases and strips colons and spaces.
func NormalizeFingerprint(fp string) string {
	return strings.ToLower(strings.NewReplacer(":", "", " ", "").Replace(fp))
}

// FormatFingerprint renders a SHA-256 digest as AA:BB:...
func FormatFingerprint(sum []byte) string {
	h := strings.ToUpper(hex.EncodeToString(sum))
	parts := make([]string, 0, len(h)/2)
	for i := 0; i < len(h); i += 2 {
		parts = append(parts, h[i:i+2])
	}
	return strings.Join(parts, ":")
}

// extraRoots are CA certificates the admin trusts on top of the system ones,
// such as the local CA of a reverse proxy.
var extraRoots atomic.Pointer[x509.CertPool]

// SetExtraRoots replaces the admin-trusted CA certificates. Running
// integrations use them from their next connection.
func SetExtraRoots(certs []*x509.Certificate) {
	pool, err := x509.SystemCertPool()
	if err != nil || pool == nil {
		pool = x509.NewCertPool()
	}
	for _, c := range certs {
		pool.AddCert(c)
	}
	extraRoots.Store(pool)
}

func roots() *x509.CertPool {
	if p := extraRoots.Load(); p != nil {
		return p
	}
	return nil // system roots
}

// ErrCertChanged means a pinned certificate was replaced by one that no
// trusted CA vouches for.
type ErrCertChanged struct {
	Fingerprint string
}

func (e *ErrCertChanged) Error() string {
	return fmt.Sprintf("the server certificate changed (new fingerprint %s), probably because it was renewed: "+
		"trust the new one by testing the connection again, or add the CA that issues it under Settings → Trusted certificate authorities", e.Fingerprint)
}

// verifyChain checks the presented chain against the system and admin roots.
func verifyChain(cs tls.ConnectionState) error {
	certs := cs.PeerCertificates
	if len(certs) == 0 {
		return errors.New("no certificate presented")
	}
	inter := x509.NewCertPool()
	for _, c := range certs[1:] {
		inter.AddCert(c)
	}
	_, err := certs[0].Verify(x509.VerifyOptions{Roots: roots(), Intermediates: inter, DNSName: cs.ServerName})
	return err
}

// NewHTTPClient returns a client with sane timeouts and the TLS policy.
func NewHTTPClient(opts TLSOptions, timeout time.Duration) *http.Client {
	tlsCfg := &tls.Config{MinVersion: tls.VersionTLS12}
	want := NormalizeFingerprint(opts.Fingerprint)
	switch {
	case opts.Insecure && want == "":
		tlsCfg.InsecureSkipVerify = true
	default:
		// Verification is done here, so the admin's CAs apply as soon as
		// they change, and a pin can fall back to them.
		tlsCfg.InsecureSkipVerify = true
		tlsCfg.VerifyConnection = func(cs tls.ConnectionState) error {
			if len(cs.PeerCertificates) == 0 {
				return errors.New("no certificate presented")
			}
			if want != "" {
				sum := sha256.Sum256(cs.PeerCertificates[0].Raw)
				if subtle.ConstantTimeCompare([]byte(hex.EncodeToString(sum[:])), []byte(want)) == 1 {
					return nil
				}
				if verifyChain(cs) == nil {
					return nil
				}
				return &ErrCertChanged{Fingerprint: FormatFingerprint(sum[:])}
			}
			return verifyChain(cs)
		}
	}
	tr := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: 5 * time.Second}).DialContext,
		TLSClientConfig:       tlsCfg,
		TLSHandshakeTimeout:   5 * time.Second,
		ResponseHeaderTimeout: timeout,
		MaxIdleConnsPerHost:   2,
		IdleConnTimeout:       90 * time.Second,
	}
	return &http.Client{Transport: tr, Timeout: timeout}
}

// ClassifyTLSError turns a certificate verification failure into
// ErrUntrustedCert by fetching the leaf certificate from addr (host:port).
// Other errors are returned unchanged.
func ClassifyTLSError(err error, addr string) error {
	var unknown x509.UnknownAuthorityError
	var invalid x509.CertificateInvalidError
	var hostname x509.HostnameError
	var verify *tls.CertificateVerificationError
	var changed *ErrCertChanged
	if !errors.As(err, &unknown) && !errors.As(err, &invalid) && !errors.As(err, &hostname) && !errors.As(err, &verify) && !errors.As(err, &changed) {
		return err
	}
	conn, derr := tls.DialWithDialer(&net.Dialer{Timeout: 5 * time.Second}, "tcp", addr, &tls.Config{InsecureSkipVerify: true}) //nolint:gosec // only to read the certificate
	if derr != nil {
		return err
	}
	defer conn.Close()
	certs := conn.ConnectionState().PeerCertificates
	if len(certs) == 0 {
		return err
	}
	leaf := certs[0]
	sum := sha256.Sum256(leaf.Raw)
	selfSigned := bytes.Equal(leaf.RawIssuer, leaf.RawSubject)
	return &ErrUntrustedCert{Fingerprint: FormatFingerprint(sum[:]), Subject: leaf.Subject.CommonName, Issuer: leaf.Issuer.CommonName, SelfSigned: selfSigned, Err: err}
}
