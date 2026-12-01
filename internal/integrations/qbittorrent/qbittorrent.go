// Package qbittorrent reads speeds and torrents from the qBittorrent Web UI
// API, logging in with the Web UI username and password.
package qbittorrent

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/XAER/orbitale/internal/integrations"
)

// Type is the integration type id.
const Type = "qbittorrent"

func init() {
	integrations.Register(Definition())
}

// Definition describes the settings shown in the wizard.
func Definition() integrations.Definition {
	fields := integrations.TLSFields("http://192.168.1.30:8080")
	fields = append(fields[:1], append([]integrations.Field{
		{Key: "username", Type: integrations.FieldString, Placeholder: "admin"},
		{Key: "password", Type: integrations.FieldSecret},
	}, fields[1:]...)...)
	return integrations.Definition{
		Type:            Type,
		Name:            "qBittorrent",
		Category:        integrations.CategoryMedia,
		Icon:            "qbittorrent",
		Fields:          fields,
		DefaultInterval: 10 * time.Second,
		New:             New,
	}
}

// Client polls one qBittorrent. The login cookie is kept between polls.
type Client struct {
	api        *integrations.API
	user, pass string

	mu       sync.Mutex
	loggedIn bool
}

// New validates settings and builds a client.
func New(_ string, s integrations.Settings) (integrations.Instance, error) {
	api, err := integrations.NewAPI(s, "http://192.168.1.30:8080", 15*time.Second)
	if err != nil {
		return nil, err
	}
	api.UseCookies()
	// qBittorrent refuses requests whose Referer or Origin is another host.
	api.Header.Set("Referer", api.Base.String())
	return &Client{api: api, user: strings.TrimSpace(s.String("username")), pass: s.String("password")}, nil
}

// login opens a session. Without a username, qBittorrent must allow the
// client without authentication (Web UI → bypass for whitelisted subnets).
func (c *Client) login(ctx context.Context) error {
	if c.user == "" {
		return nil
	}
	body, err := c.api.PostForm(ctx, "/api/v2/auth/login", url.Values{"username": {c.user}, "password": {c.pass}}, 1<<10)
	var he *integrations.HTTPError
	if errors.As(err, &he) {
		switch he.Status {
		case http.StatusForbidden:
			return errors.New("qBittorrent banned this address after failed logins: wait, or restart qBittorrent")
		case http.StatusNotFound:
			return errors.New("/api/v2 not found: is this the qBittorrent Web UI address?")
		}
		return fmt.Errorf("qBittorrent returned %w", he)
	}
	if err != nil {
		return err
	}
	if strings.TrimSpace(string(body)) == "Fails." {
		return &integrations.FieldError{Field: "password", Reason: "qBittorrent rejected the username or password"}
	}
	c.mu.Lock()
	c.loggedIn = true
	c.mu.Unlock()
	return nil
}

// get reads path, logging in first and again once when the session expired.
func (c *Client) get(ctx context.Context, path string, out any) error {
	c.mu.Lock()
	logged := c.loggedIn
	c.mu.Unlock()
	if !logged {
		if err := c.login(ctx); err != nil {
			return err
		}
	}
	read := func() error {
		if s, ok := out.(*string); ok {
			b, err := c.api.Get(ctx, path, 1<<10)
			*s = strings.TrimSpace(string(b))
			return err
		}
		return c.api.GetJSON(ctx, path, out)
	}
	err := read()
	var he *integrations.HTTPError
	if errors.As(err, &he) && he.Status == http.StatusForbidden {
		if c.user == "" {
			return &integrations.FieldError{Field: "username", Reason: "qBittorrent asks for a login: enter the Web UI username and password"}
		}
		if err := c.login(ctx); err != nil {
			return err
		}
		err = read()
	}
	if errors.As(err, &he) {
		return fmt.Errorf("qBittorrent returned %w", he)
	}
	return err
}

type transfer struct {
	Down float64 `json:"dl_info_speed"`
	Up   float64 `json:"up_info_speed"`
}

type torrent struct {
	Name     string  `json:"name"`
	State    string  `json:"state"`
	Progress float64 `json:"progress"`
	DlSpeed  float64 `json:"dlspeed"`
	UpSpeed  float64 `json:"upspeed"`
	ETA      int64   `json:"eta"`
	Size     float64 `json:"size"`
}

// Test logs in and counts torrents.
func (c *Client) Test(ctx context.Context) (integrations.TestResult, error) {
	var v string
	if err := c.get(ctx, "/api/v2/app/version", &v); err != nil {
		return integrations.TestResult{}, err
	}
	var ts []torrent
	if err := c.get(ctx, "/api/v2/torrents/info", &ts); err != nil {
		return integrations.TestResult{}, err
	}
	return integrations.TestResult{Summary: "qBittorrent " + v, Counts: map[string]int{"torrents": len(ts)}}, nil
}

// Poll reads speeds and torrents.
func (c *Client) Poll(ctx context.Context) (integrations.Result, error) {
	var v string
	if err := c.get(ctx, "/api/v2/app/version", &v); err != nil {
		return integrations.Result{}, err
	}
	var tr transfer
	if err := c.get(ctx, "/api/v2/transfer/info", &tr); err != nil {
		return integrations.Result{}, err
	}
	var ts []torrent
	if err := c.get(ctx, "/api/v2/torrents/info", &ts); err != nil {
		return integrations.Result{}, err
	}
	t := &integrations.MediaTransfer{DownBps: tr.Down, UpBps: tr.Up, Total: len(ts)}
	list := make([]integrations.MediaTorrent, 0, len(ts))
	for _, x := range ts {
		state := normState(x.State)
		switch state {
		case "downloading", "stalled", "queued", "checking":
			if x.Progress < 1 {
				t.Downloading++
			} else {
				t.Seeding++
			}
		case "seeding":
			t.Seeding++
		case "paused":
			t.Paused++
		case "error":
			t.Errored++
		}
		eta := x.ETA
		if eta >= 8640000 || eta < 0 { // qBittorrent's "infinity"
			eta = 0
		}
		list = append(list, integrations.MediaTorrent{Name: x.Name, State: state, Progress: x.Progress * 100, DownBps: x.DlSpeed, UpBps: x.UpSpeed, ETA: eta, Size: x.Size})
	}
	return integrations.Result{Media: &integrations.Media{
		Source: Type, Kind: integrations.MediaDownloads, App: "qBittorrent", Version: strings.TrimPrefix(v, "v"),
		Transfer: t, Torrents: integrations.ActiveTorrents(list, 10),
	}}, nil
}

// normState maps qBittorrent's states to Orbitale's.
func normState(s string) string {
	switch s {
	case "downloading", "forcedDL", "metaDL", "forcedMetaDL", "allocating":
		return "downloading"
	case "stalledDL":
		return "stalled"
	case "uploading", "forcedUP", "stalledUP":
		return "seeding"
	case "pausedDL", "pausedUP", "stoppedDL", "stoppedUP":
		return "paused"
	case "queuedDL", "queuedUP":
		return "queued"
	case "checkingDL", "checkingUP", "checkingResumeData", "moving":
		return "checking"
	case "error", "missingFiles":
		return "error"
	}
	return strings.ToLower(s)
}
