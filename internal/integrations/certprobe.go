package integrations

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"strings"
	"sync"
	"time"
)

// CertProber reads the certificate a TLS server presents for each host name
// (SNI), for reverse proxies whose API does not expose certificates. Answers
// are cached, so a poll every few seconds does not open a TLS connection
// per site each time.
type CertProber struct {
	// Addr is the host:port to connect to, e.g. the proxy's address on 443.
	Addr string
	// TTL is how long a good answer is kept; errors are kept a tenth of it.
	TTL time.Duration
	// MaxPerRound caps the new handshakes of one Probe call; the rest are
	// done on the next calls.
	MaxPerRound int

	mu    sync.Mutex
	cache map[string]probeEntry
}

type probeEntry struct {
	cert *ProxyCert
	at   time.Time
	ttl  time.Duration
}

// NewCertProber probes addr (host or host:port, port 443 by default).
func NewCertProber(addr string) *CertProber {
	if _, _, err := net.SplitHostPort(addr); err != nil {
		addr = net.JoinHostPort(strings.Trim(addr, "[]"), "443")
	}
	return &CertProber{Addr: addr, TTL: time.Hour, MaxPerRound: 16, cache: map[string]probeEntry{}}
}

// Probable tells whether a host name can be probed: wildcards and regular
// expressions cannot.
func Probable(host string) bool {
	return host != "" && !strings.ContainsAny(host, "*?{}[]()^$\\| ") && strings.Contains(host, ".")
}

// Probe returns the certificate of every probable host it knows, probing
// the ones missing or stale. Hosts it could not reach yet are left out.
func (p *CertProber) Probe(ctx context.Context, hosts []string) map[string]*ProxyCert {
	now := time.Now()
	out := map[string]*ProxyCert{}
	var todo []string
	p.mu.Lock()
	seen := map[string]bool{}
	for _, h := range hosts {
		h = strings.ToLower(h)
		if seen[h] || !Probable(h) {
			continue
		}
		seen[h] = true
		e, ok := p.cache[h]
		if ok {
			out[h] = e.cert
		}
		if !ok || now.Sub(e.at) > e.ttl {
			todo = append(todo, h)
		}
	}
	p.mu.Unlock()
	if len(todo) > p.MaxPerRound {
		todo = todo[:p.MaxPerRound]
	}
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	var mu sync.Mutex
	for _, h := range todo {
		wg.Add(1)
		sem <- struct{}{}
		go func(h string) {
			defer wg.Done()
			defer func() { <-sem }()
			c := p.probe(ctx, h)
			ttl := p.TTL
			if c.Error != "" {
				ttl = p.TTL / 10
			}
			mu.Lock()
			out[h] = c
			mu.Unlock()
			p.mu.Lock()
			p.cache[h] = probeEntry{cert: c, at: time.Now(), ttl: ttl}
			p.mu.Unlock()
		}(h)
	}
	wg.Wait()
	// Forget hosts that are no longer routed.
	p.mu.Lock()
	for h := range p.cache {
		if !seen[h] {
			delete(p.cache, h)
		}
	}
	p.mu.Unlock()
	return out
}

func (p *CertProber) probe(ctx context.Context, host string) *ProxyCert {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	d := tls.Dialer{
		NetDialer: &net.Dialer{Timeout: 4 * time.Second},
		// Verification is done below, so an untrusted certificate is still
		// read and its expiry shown.
		Config: &tls.Config{ServerName: host, InsecureSkipVerify: true, MinVersion: tls.VersionTLS12}, //nolint:gosec
	}
	conn, err := d.DialContext(ctx, "tcp", p.Addr)
	if err != nil {
		msg := err.Error()
		var ne net.Error
		if errors.As(err, &ne) && ne.Timeout() {
			msg = "no answer on " + p.Addr
		}
		return &ProxyCert{Error: msg}
	}
	defer conn.Close()
	cs := conn.(*tls.Conn).ConnectionState()
	if len(cs.PeerCertificates) == 0 {
		return &ProxyCert{Error: "no certificate presented"}
	}
	leaf := cs.PeerCertificates[0]
	c := &ProxyCert{Name: leaf.Subject.CommonName, Issuer: leaf.Issuer.CommonName, NotAfter: leaf.NotAfter.Unix()}
	if c.Issuer == "" && len(leaf.Issuer.Organization) > 0 {
		c.Issuer = leaf.Issuer.Organization[0]
	}
	if c.Name == "" && len(leaf.DNSNames) > 0 {
		c.Name = leaf.DNSNames[0]
	}
	inter := x509.NewCertPool()
	for _, ic := range cs.PeerCertificates[1:] {
		inter.AddCert(ic)
	}
	_, verr := leaf.Verify(x509.VerifyOptions{Roots: roots(), Intermediates: inter, DNSName: host})
	valid := verr == nil
	c.Valid = &valid
	if verr != nil {
		c.Reason, c.Error = certProblem(verr)
	}
	return c
}

// certProblem words a verification error for the UI.
func certProblem(err error) (string, string) {
	var unknown x509.UnknownAuthorityError
	var invalid x509.CertificateInvalidError
	var host x509.HostnameError
	switch {
	case errors.As(err, &host):
		return "name", "the certificate is for another name"
	case errors.As(err, &invalid) && invalid.Reason == x509.Expired:
		return "expired", "expired or not yet valid"
	case errors.As(err, &unknown):
		return "untrusted", "issued by a CA Orbitale does not trust (add it under Settings → Trusted certificate authorities)"
	}
	return "other", err.Error()
}

// ProxyCertFields are the certificate settings shared by reverse proxies
// whose API does not list certificates: whether to check them, and where.
func ProxyCertFields() []Field {
	return []Field{
		{Key: "check_certs", Type: FieldBool, Default: true},
		{Key: "tls_address", Type: FieldString, Placeholder: "192.168.1.13:443"},
	}
}

// NewProxyProber builds the prober from those settings: tls_address, or the
// API host on port 443. It returns nil when checks are off.
func NewProxyProber(s Settings, api *API) (*CertProber, error) {
	if !s.Bool("check_certs", true) {
		return nil, nil
	}
	addr := strings.TrimSpace(s.String("tls_address"))
	if addr == "" {
		addr = api.Base.Hostname()
	}
	if strings.Contains(addr, "/") {
		return nil, &FieldError{Field: "tls_address", Reason: "must be host or host:port, e.g. 192.168.1.13:443"}
	}
	return NewCertProber(addr), nil
}

// AttachCerts fills Cert on every TLS route from the prober, using the
// route's first probable host.
func AttachCerts(ctx context.Context, p *CertProber, routes []ProxyRoute) {
	if p == nil {
		return
	}
	var hosts []string
	for _, r := range routes {
		if r.TLS && r.Status != "disabled" {
			hosts = append(hosts, r.Hosts...)
		}
	}
	certs := p.Probe(ctx, hosts)
	for i := range routes {
		if !routes[i].TLS || routes[i].Cert != nil {
			continue
		}
		for _, h := range routes[i].Hosts {
			if c, ok := certs[strings.ToLower(h)]; ok {
				routes[i].Cert = c
				break
			}
		}
	}
}
