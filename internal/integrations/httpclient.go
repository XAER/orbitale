package integrations

import (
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
	"time"
)

// TLSOptions controls how an integration verifies the server certificate.
type TLSOptions struct {
	// Fingerprint, when set, pins the leaf certificate (SHA-256, hex, colons
	// optional) and replaces chain verification. Homelab services often use
	// self-signed certificates, and pinning is safer than skipping checks.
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

// NewHTTPClient returns a client with sane timeouts and the TLS policy.
func NewHTTPClient(opts TLSOptions, timeout time.Duration) *http.Client {
	tlsCfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if want := NormalizeFingerprint(opts.Fingerprint); want != "" {
		tlsCfg.InsecureSkipVerify = true // replaced by the pin check below
		tlsCfg.VerifyPeerCertificate = func(raw [][]byte, _ [][]*x509.Certificate) error {
			if len(raw) == 0 {
				return errors.New("no certificate presented")
			}
			sum := sha256.Sum256(raw[0])
			got := hex.EncodeToString(sum[:])
			if subtle.ConstantTimeCompare([]byte(got), []byte(want)) != 1 {
				return fmt.Errorf("certificate fingerprint %s does not match the trusted one", FormatFingerprint(sum[:]))
			}
			return nil
		}
	} else if opts.Insecure {
		tlsCfg.InsecureSkipVerify = true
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
	if !errors.As(err, &unknown) && !errors.As(err, &invalid) && !errors.As(err, &hostname) && !errors.As(err, &verify) {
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
	sum := sha256.Sum256(certs[0].Raw)
	return &ErrUntrustedCert{Fingerprint: FormatFingerprint(sum[:]), Subject: certs[0].Subject.CommonName, Err: err}
}
