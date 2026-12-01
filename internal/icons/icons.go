// Package icons finds an icon for a web address: the site's own favicon,
// or one from the Dashboard Icons collection by name.
package icons

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// MaxBytes is the largest icon accepted.
const MaxBytes = 512 << 10

// DashboardIconsBase serves icons by name (https://github.com/homarr-labs/dashboard-icons).
var DashboardIconsBase = "https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons"

// SelfhstIconsBase is the fallback collection (https://github.com/selfhst/icons),
// for names Dashboard Icons does not have (immich, home-assistant, plex).
var SelfhstIconsBase = "https://cdn.jsdelivr.net/gh/selfhst/icons"

// Icon is an image and its MIME type.
type Icon struct {
	Mime string
	Data []byte
}

// Fetcher downloads icons.
type Fetcher struct{ client *http.Client }

// New returns a fetcher. Homelab services often use self-signed
// certificates, so certificate checks are skipped here: the result is only
// an image, validated before it is stored, and no credentials are sent.
func New() *Fetcher {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // see comment above
	return &Fetcher{client: &http.Client{
		Transport: tr,
		Timeout:   8 * time.Second,
		CheckRedirect: func(_ *http.Request, via []*http.Request) error {
			if len(via) >= 4 {
				return errors.New("too many redirects")
			}
			return nil
		},
	}}
}

var (
	linkTag = regexp.MustCompile(`(?is)<link\b[^>]*>`)
	attr    = regexp.MustCompile(`(?is)\b(rel|href|sizes|type)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>]+))`)
)

type candidate struct {
	href  string
	score int
}

// candidates parses <link> icon tags, best first.
func candidates(html []byte) []candidate {
	var out []candidate
	for _, tag := range linkTag.FindAll(html, -1) {
		attrs := map[string]string{}
		for _, m := range attr.FindAllSubmatch(tag, -1) {
			v := string(m[2]) + string(m[3]) + string(m[4])
			attrs[strings.ToLower(string(m[1]))] = strings.TrimSpace(v)
		}
		rel := strings.ToLower(attrs["rel"])
		if attrs["href"] == "" || !strings.Contains(rel, "icon") || strings.Contains(rel, "mask-icon") {
			continue
		}
		score := 10
		if strings.Contains(rel, "apple-touch-icon") {
			score = 180
		}
		if strings.Contains(attrs["type"], "svg") || strings.HasSuffix(strings.ToLower(attrs["href"]), ".svg") {
			score = 200
		}
		for _, sz := range strings.Fields(attrs["sizes"]) {
			if w, _, ok := strings.Cut(strings.ToLower(sz), "x"); ok {
				if n, err := strconv.Atoi(w); err == nil && n > score {
					score = min(n, 256) // very large images aren't better for a tile
				}
			}
		}
		out = append(out, candidate{attrs["href"], score})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].score > out[j].score })
	return out
}

func (f *Fetcher) get(ctx context.Context, u string, limit int64) ([]byte, string, *url.URL, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, "", nil, err
	}
	req.Header.Set("User-Agent", "Orbitale (icon fetcher)")
	resp, err := f.client.Do(req)
	if err != nil {
		return nil, "", nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, "", nil, fmt.Errorf("HTTP %d from %s", resp.StatusCode, u)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, "", nil, err
	}
	if int64(len(body)) > limit {
		return nil, "", nil, errors.New("file too large")
	}
	return body, resp.Header.Get("Content-Type"), resp.Request.URL, nil
}

// Validate checks that data is an image Orbitale can show and returns its
// MIME type.
func Validate(data []byte, declared string) (string, error) {
	if len(data) == 0 {
		return "", errors.New("empty image")
	}
	if len(data) > MaxBytes {
		return "", errors.New("image larger than 512 KB")
	}
	head := bytes.TrimSpace(data[:min(len(data), 512)])
	if bytes.HasPrefix(head, []byte("<?xml")) || bytes.HasPrefix(head, []byte("<svg")) || strings.Contains(declared, "svg") && bytes.Contains(data[:min(len(data), 2048)], []byte("<svg")) {
		return "image/svg+xml", nil
	}
	switch sniff := http.DetectContentType(data); {
	case sniff == "image/png", sniff == "image/jpeg", sniff == "image/gif", sniff == "image/webp", sniff == "image/x-icon", sniff == "image/vnd.microsoft.icon":
		return sniff, nil
	case bytes.HasPrefix(data, []byte{0, 0, 1, 0}):
		return "image/x-icon", nil
	}
	return "", errors.New("not a supported image (PNG, JPEG, GIF, WebP, ICO or SVG)")
}

// FromSite finds the icon of the page at rawURL: <link rel=icon> tags first,
// then /favicon.ico.
func (f *Fetcher) FromSite(ctx context.Context, rawURL string) (Icon, error) {
	page, _, final, err := f.get(ctx, rawURL, 1<<20)
	tried := []string{}
	base, _ := url.Parse(rawURL)
	if err == nil {
		base = final
		for _, c := range candidates(page) {
			ref, err := url.Parse(c.href)
			if err != nil {
				continue
			}
			if ic, err := f.image(ctx, base.ResolveReference(ref).String()); err == nil {
				return ic, nil
			}
			tried = append(tried, c.href)
		}
	}
	if base == nil || base.Host == "" {
		return Icon{}, errors.New("invalid URL")
	}
	fav := &url.URL{Scheme: base.Scheme, Host: base.Host, Path: "/favicon.ico"}
	if ic, ferr := f.image(ctx, fav.String()); ferr == nil {
		return ic, nil
	}
	if err != nil {
		return Icon{}, fmt.Errorf("cannot reach the site: %w", err)
	}
	return Icon{}, errors.New("the site has no usable icon")
}

func (f *Fetcher) image(ctx context.Context, u string) (Icon, error) {
	data, ct, _, err := f.get(ctx, u, MaxBytes)
	if err != nil {
		return Icon{}, err
	}
	mime, err := Validate(data, ct)
	if err != nil {
		return Icon{}, err
	}
	return Icon{Mime: mime, Data: data}, nil
}

var nameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

// ErrBadName rejects names outside the collection's naming scheme.
var ErrBadName = errors.New("icon names use lowercase letters, digits and dashes, e.g. proxmox or home-assistant")

// FromDashboardIcons fetches an icon by name, SVG first, then PNG, from
// Dashboard Icons and then from selfh.st.
func (f *Fetcher) FromDashboardIcons(ctx context.Context, name string) (Icon, error) {
	name = strings.ToLower(strings.TrimSpace(name))
	if !nameRe.MatchString(name) {
		return Icon{}, ErrBadName
	}
	for _, base := range []string{DashboardIconsBase, SelfhstIconsBase} {
		for _, p := range []string{"/svg/" + name + ".svg", "/png/" + name + ".png"} {
			if ic, err := f.image(ctx, base+p); err == nil {
				return ic, nil
			}
		}
	}
	return Icon{}, fmt.Errorf("no icon called %q in Dashboard Icons or selfh.st", name)
}
