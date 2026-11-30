package server

import (
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net/http"
	"strings"

	"github.com/XAER/orbitale/internal/integrations"
	"github.com/XAER/orbitale/internal/store"
)

// Trusted certificate authorities are CA certificates the admin adds, such
// as the root of Caddy's local CA. Integrations verify servers against them
// on top of the system roots, so certificates that a reverse proxy renews
// every few hours keep working without pinning each one.
const (
	kvTrustedCAs = "trusted_cas"
	maxCAs       = 20
)

// TrustedCA describes one stored certificate.
type TrustedCA struct {
	ID          string `json:"id"` // SHA-256 fingerprint, AA:BB:...
	Subject     string `json:"subject"`
	Issuer      string `json:"issuer"`
	NotAfter    int64  `json:"notAfter"`
	IsCA        bool   `json:"isCA"`
	SelfSigned  bool   `json:"selfSigned"`
	pem         string
	certificate *x509.Certificate
}

func describeCA(c *x509.Certificate) TrustedCA {
	sum := sha256.Sum256(c.Raw)
	name := func(n string, fallback string) string {
		if n != "" {
			return n
		}
		return fallback
	}
	return TrustedCA{
		ID:          integrations.FormatFingerprint(sum[:]),
		Subject:     name(c.Subject.CommonName, c.Subject.String()),
		Issuer:      name(c.Issuer.CommonName, c.Issuer.String()),
		NotAfter:    c.NotAfter.Unix(),
		IsCA:        c.IsCA,
		SelfSigned:  string(c.RawIssuer) == string(c.RawSubject),
		pem:         string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: c.Raw})),
		certificate: c,
	}
}

// parsePEM reads every certificate in a pasted PEM text.
func parsePEM(text string) ([]*x509.Certificate, error) {
	rest := []byte(strings.TrimSpace(text))
	var out []*x509.Certificate
	for len(rest) > 0 {
		var block *pem.Block
		block, rest = pem.Decode(rest)
		if block == nil {
			break
		}
		if block.Type != "CERTIFICATE" {
			if strings.Contains(block.Type, "PRIVATE KEY") {
				return nil, &integrations.FieldError{Field: "pem", Reason: "this is a private key: paste the certificate (root.crt), never the key"}
			}
			continue
		}
		c, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil, &integrations.FieldError{Field: "pem", Reason: "not a valid certificate: " + err.Error()}
		}
		out = append(out, c)
	}
	if len(out) == 0 {
		return nil, &integrations.FieldError{Field: "pem", Reason: "paste a certificate in PEM format, starting with -----BEGIN CERTIFICATE-----"}
	}
	return out, nil
}

func (s *Server) trustedCAs(ctx context.Context) ([]TrustedCA, error) {
	out := []TrustedCA{}
	raw, err := s.store.GetKV(ctx, kvTrustedCAs)
	if errors.Is(err, store.ErrNotFound) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	var pems []string
	if err := json.Unmarshal([]byte(raw), &pems); err != nil {
		return out, err
	}
	for _, p := range pems {
		certs, err := parsePEM(p)
		if err != nil {
			continue
		}
		out = append(out, describeCA(certs[0]))
	}
	return out, nil
}

func (s *Server) saveTrustedCAs(ctx context.Context, list []TrustedCA) error {
	pems := make([]string, 0, len(list))
	certs := make([]*x509.Certificate, 0, len(list))
	for _, c := range list {
		pems = append(pems, c.pem)
		certs = append(certs, c.certificate)
	}
	raw, _ := json.Marshal(pems)
	if err := s.store.SetKV(ctx, kvTrustedCAs, string(raw)); err != nil {
		return err
	}
	integrations.SetExtraRoots(certs)
	return nil
}

// loadTrustedCAs applies the stored CAs at startup.
func (s *Server) loadTrustedCAs(ctx context.Context) {
	list, err := s.trustedCAs(ctx)
	if err != nil {
		s.log.Error("read trusted CAs", "err", err)
		return
	}
	certs := make([]*x509.Certificate, 0, len(list))
	for _, c := range list {
		certs = append(certs, c.certificate)
	}
	integrations.SetExtraRoots(certs)
}

func (s *Server) handleCAs(w http.ResponseWriter, r *http.Request) {
	list, err := s.trustedCAs(r.Context())
	if err != nil {
		httpError(w, http.StatusInternalServerError, "could not read")
		return
	}
	writeJSON(w, map[string]any{"cas": list})
}

func (s *Server) handleCAAdd(w http.ResponseWriter, r *http.Request) {
	var in struct {
		PEM string `json:"pem"`
	}
	if err := decodeJSON(r, &in); err != nil {
		httpError(w, http.StatusBadRequest, "bad JSON: "+err.Error())
		return
	}
	certs, err := parsePEM(in.PEM)
	if err != nil {
		s.inputError(w, err)
		return
	}
	list, err := s.trustedCAs(r.Context())
	if err != nil {
		httpError(w, http.StatusInternalServerError, "could not read")
		return
	}
	seen := map[string]bool{}
	for _, c := range list {
		seen[c.ID] = true
	}
	for _, c := range certs {
		d := describeCA(c)
		if !seen[d.ID] {
			list = append(list, d)
			seen[d.ID] = true
		}
	}
	if len(list) > maxCAs {
		s.inputError(w, &integrations.FieldError{Field: "pem", Reason: "at most 20 certificates"})
		return
	}
	if err := s.saveTrustedCAs(r.Context(), list); err != nil {
		httpError(w, http.StatusInternalServerError, "could not save")
		return
	}
	writeJSON(w, map[string]any{"cas": list})
}

func (s *Server) handleCADelete(w http.ResponseWriter, r *http.Request) {
	list, err := s.trustedCAs(r.Context())
	if err != nil {
		httpError(w, http.StatusInternalServerError, "could not read")
		return
	}
	id := r.PathValue("id")
	kept := list[:0]
	for _, c := range list {
		if integrations.NormalizeFingerprint(c.ID) != integrations.NormalizeFingerprint(id) {
			kept = append(kept, c)
		}
	}
	if len(kept) == len(list) {
		httpError(w, http.StatusNotFound, "no such certificate")
		return
	}
	if err := s.saveTrustedCAs(r.Context(), kept); err != nil {
		httpError(w, http.StatusInternalServerError, "could not save")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
