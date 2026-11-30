package integrations

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"time"
)

// API is a small HTTP client for JSON or text APIs behind a base URL, with
// the TLS policy from an instance's settings (fields url, insecure_tls and
// tls_fingerprint).
type API struct {
	Base   *url.URL
	Addr   string // host:port, for certificate lookups
	HTTP   *http.Client
	Header http.Header
	// User and Pass, when User or Pass is set, are sent as basic auth.
	User, Pass string
}

// NewAPI parses the "url" setting. example is shown when it is invalid.
func NewAPI(s Settings, example string, timeout time.Duration) (*API, error) {
	raw := strings.TrimRight(strings.TrimSpace(s.String("url")), "/")
	if raw != "" && !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return nil, &FieldError{Field: "url", Reason: "must be a URL like " + example}
	}
	u.RawQuery, u.Fragment = "", ""
	addr := u.Host
	if u.Port() == "" {
		port := "443"
		if u.Scheme == "http" {
			port = "80"
		}
		addr = net.JoinHostPort(u.Hostname(), port)
	}
	tlsOpts := TLSOptions{Fingerprint: s.String("tls_fingerprint"), Insecure: s.Bool("insecure_tls", false)}
	return &API{Base: u, Addr: addr, HTTP: NewHTTPClient(tlsOpts, timeout), Header: http.Header{}}, nil
}

// TLSFields are the URL and certificate fields every HTTP integration has.
func TLSFields(placeholder string) []Field {
	return []Field{
		{Key: "url", Type: FieldURL, Required: true, Placeholder: placeholder},
		{Key: "insecure_tls", Type: FieldBool, Default: false},
		{Key: "tls_fingerprint", Type: FieldHidden},
	}
}

// HTTPError is a non-2xx answer.
type HTTPError struct {
	Status int
	Path   string
	// Header is the answer's header, e.g. for a session id that an API
	// hands out with an error (Transmission's 409).
	Header http.Header
}

func (e *HTTPError) Error() string { return fmt.Sprintf("HTTP %d for %s", e.Status, e.Path) }

// Get fetches path (which may carry a query) and returns at most limit bytes
// of the body.
func (a *API) Get(ctx context.Context, path string, limit int64) ([]byte, error) {
	return a.do(ctx, http.MethodGet, path, nil, "", limit)
}

// PostForm sends form as application/x-www-form-urlencoded, which keeps
// credentials out of URLs and server access logs.
func (a *API) PostForm(ctx context.Context, path string, form url.Values, limit int64) ([]byte, error) {
	return a.do(ctx, http.MethodPost, path, strings.NewReader(form.Encode()), "application/x-www-form-urlencoded", limit)
}

// PostJSON sends in as a JSON body and decodes the answer into out (unless
// out is nil).
func (a *API) PostJSON(ctx context.Context, path string, in, out any) error {
	raw, err := json.Marshal(in)
	if err != nil {
		return err
	}
	body, err := a.do(ctx, http.MethodPost, path, bytes.NewReader(raw), "application/json", 8<<20)
	if err != nil || out == nil {
		return err
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("decode %s: %w", path, err)
	}
	return nil
}

// Post sends a raw body and returns at most limit bytes of the answer.
func (a *API) Post(ctx context.Context, path string, body []byte, contentType string, limit int64) ([]byte, error) {
	return a.do(ctx, http.MethodPost, path, bytes.NewReader(body), contentType, limit)
}

// UseCookies keeps cookies between requests, for APIs with a login session.
func (a *API) UseCookies() {
	jar, _ := cookiejar.New(nil)
	a.HTTP.Jar = jar
}

// Delete sends a DELETE request, e.g. to end a session.
func (a *API) Delete(ctx context.Context, path string) error {
	_, err := a.do(ctx, http.MethodDelete, path, nil, "", 1<<20)
	return err
}

func (a *API) do(ctx context.Context, method, path string, body io.Reader, contentType string, limit int64) ([]byte, error) {
	u := *a.Base
	p, query, _ := strings.Cut(path, "?")
	u.Path = strings.TrimRight(u.Path, "/") + p
	u.RawQuery = query
	req, err := http.NewRequestWithContext(ctx, method, u.String(), body)
	if err != nil {
		return nil, err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	for k, vs := range a.Header {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	if a.User != "" || a.Pass != "" {
		req.SetBasicAuth(a.User, a.Pass)
	}
	resp, err := a.HTTP.Do(req)
	if err != nil {
		if a.Base.Scheme == "https" {
			return nil, ClassifyTLSError(err, a.Addr)
		}
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10)) //nolint:errcheck
		return nil, &HTTPError{Status: resp.StatusCode, Path: p, Header: resp.Header}
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%s: response larger than %d bytes", p, limit)
	}
	return data, nil
}

// GetJSON fetches path and decodes the JSON body into out.
func (a *API) GetJSON(ctx context.Context, path string, out any) error {
	body, err := a.Get(ctx, path, 32<<20)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("decode %s: %w", path, err)
	}
	return nil
}
