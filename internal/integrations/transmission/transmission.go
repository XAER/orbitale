// Package transmission reads speeds and torrents through Transmission's RPC
// interface, with the RPC username and password when one is set.
package transmission

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/XAER/orbitale/internal/integrations"
)

// Type is the integration type id.
const Type = "transmission"

const rpcPath = "/transmission/rpc"

func init() {
	integrations.Register(Definition())
}

// Definition describes the settings shown in the wizard.
func Definition() integrations.Definition {
	fields := integrations.TLSFields("http://192.168.1.30:9091")
	fields = append(fields[:1], append([]integrations.Field{
		{Key: "username", Type: integrations.FieldString},
		{Key: "password", Type: integrations.FieldSecret},
	}, fields[1:]...)...)
	return integrations.Definition{
		Type:            Type,
		Name:            "Transmission",
		Category:        integrations.CategoryMedia,
		Icon:            "transmission",
		Fields:          fields,
		DefaultInterval: 10 * time.Second,
		New:             New,
	}
}

// Client polls one Transmission daemon.
type Client struct {
	api *integrations.API
	mu  sync.Mutex
	sid string // X-Transmission-Session-Id, handed out with a 409
}

// New validates settings and builds a client. A URL that already ends in
// /transmission/rpc (or /transmission/web) is accepted too.
func New(_ string, s integrations.Settings) (integrations.Instance, error) {
	settings := integrations.Settings{}
	for k, v := range s {
		settings[k] = v
	}
	raw := strings.TrimRight(strings.TrimSpace(s.String("url")), "/")
	for _, suffix := range []string{"/transmission/rpc", "/transmission/web", "/transmission"} {
		raw = strings.TrimSuffix(raw, suffix)
	}
	settings["url"] = raw
	api, err := integrations.NewAPI(settings, "http://192.168.1.30:9091", 15*time.Second)
	if err != nil {
		return nil, err
	}
	api.User, api.Pass = strings.TrimSpace(s.String("username")), s.String("password")
	return &Client{api: api}, nil
}

type rpcResponse struct {
	Result    string          `json:"result"`
	Arguments json.RawMessage `json:"arguments"`
}

// call runs an RPC method, fetching a session id first when needed.
func (c *Client) call(ctx context.Context, method string, args, out any) error {
	req, _ := json.Marshal(map[string]any{"method": method, "arguments": args})
	for attempt := 0; ; attempt++ {
		c.mu.Lock()
		if c.sid != "" {
			c.api.Header.Set("X-Transmission-Session-Id", c.sid)
		}
		c.mu.Unlock()
		body, err := c.api.Post(ctx, rpcPath, req, "application/json", 32<<20)
		var he *integrations.HTTPError
		if errors.As(err, &he) && he.Status == http.StatusConflict && attempt == 0 {
			c.mu.Lock()
			c.sid = he.Header.Get("X-Transmission-Session-Id")
			c.mu.Unlock()
			continue
		}
		if errors.As(err, &he) {
			switch he.Status {
			case http.StatusUnauthorized:
				return &integrations.FieldError{Field: "password", Reason: "Transmission rejected the username or password"}
			case http.StatusForbidden:
				return errors.New("Transmission refused this address: add Orbitale's IP to rpc-whitelist, or turn rpc-whitelist-enabled off")
			case http.StatusNotFound:
				return fmt.Errorf("%s not found: is this the Transmission address (port 9091)?", rpcPath)
			}
			return fmt.Errorf("Transmission returned %w", he)
		}
		if err != nil {
			return err
		}
		var resp rpcResponse
		if err := json.Unmarshal(body, &resp); err != nil {
			return fmt.Errorf("%s: bad answer: %w", method, err)
		}
		if resp.Result != "success" {
			return fmt.Errorf("%s: %s", method, resp.Result)
		}
		return json.Unmarshal(resp.Arguments, out)
	}
}

type session struct {
	Version string `json:"version"`
}

type stats struct {
	Down   float64 `json:"downloadSpeed"`
	Up     float64 `json:"uploadSpeed"`
	Active int     `json:"activeTorrentCount"`
	Paused int     `json:"pausedTorrentCount"`
	Total  int     `json:"torrentCount"`
}

type torrents struct {
	Torrents []struct {
		Name    string  `json:"name"`
		Status  int     `json:"status"`
		Percent float64 `json:"percentDone"`
		Down    float64 `json:"rateDownload"`
		Up      float64 `json:"rateUpload"`
		ETA     int64   `json:"eta"`
		Size    float64 `json:"totalSize"`
		Error   int     `json:"error"`
	} `json:"torrents"`
}

var torrentFields = []string{"name", "status", "percentDone", "rateDownload", "rateUpload", "eta", "totalSize", "error"}

// Test reads the version and counts torrents.
func (c *Client) Test(ctx context.Context) (integrations.TestResult, error) {
	var s session
	if err := c.call(ctx, "session-get", map[string]any{"fields": []string{"version"}}, &s); err != nil {
		return integrations.TestResult{}, err
	}
	var st stats
	if err := c.call(ctx, "session-stats", nil, &st); err != nil {
		return integrations.TestResult{}, err
	}
	return integrations.TestResult{Summary: "Transmission " + version(s.Version), Counts: map[string]int{"torrents": st.Total}}, nil
}

// version drops the build hash: "4.0.6 (38c1649)" → "4.0.6".
func version(v string) string {
	v, _, _ = strings.Cut(v, " ")
	return v
}

// Poll reads speeds and torrents.
func (c *Client) Poll(ctx context.Context) (integrations.Result, error) {
	var s session
	if err := c.call(ctx, "session-get", map[string]any{"fields": []string{"version"}}, &s); err != nil {
		return integrations.Result{}, err
	}
	var st stats
	if err := c.call(ctx, "session-stats", nil, &st); err != nil {
		return integrations.Result{}, err
	}
	var ts torrents
	if err := c.call(ctx, "torrent-get", map[string]any{"fields": torrentFields}, &ts); err != nil {
		return integrations.Result{}, err
	}
	t := &integrations.MediaTransfer{DownBps: st.Down, UpBps: st.Up, Total: len(ts.Torrents)}
	list := make([]integrations.MediaTorrent, 0, len(ts.Torrents))
	for _, x := range ts.Torrents {
		state := stateName(x.Status, x.Error)
		switch state {
		case "downloading", "queued", "checking":
			if x.Percent < 1 {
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
		if eta < 0 {
			eta = 0
		}
		list = append(list, integrations.MediaTorrent{Name: x.Name, State: state, Progress: x.Percent * 100, DownBps: x.Down, UpBps: x.Up, ETA: eta, Size: x.Size})
	}
	return integrations.Result{Media: &integrations.Media{
		Source: Type, Kind: integrations.MediaDownloads, App: "Transmission", Version: version(s.Version),
		Transfer: t, Torrents: integrations.ActiveTorrents(list, 10),
	}}, nil
}

// stateName maps Transmission's status numbers; a torrent with a tracker
// or local error counts as an error.
func stateName(status, errCode int) string {
	if errCode == 3 { // local error, e.g. disk full
		return "error"
	}
	switch status {
	case 0:
		return "paused"
	case 1, 2:
		return "checking"
	case 3, 5:
		return "queued"
	case 4:
		return "downloading"
	case 6:
		return "seeding"
	}
	return "other"
}
