// Package plex reads active streams and library sizes from a Plex Media
// Server with an X-Plex-Token.
package plex

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/XAER/orbitale/internal/integrations"
)

// Type is the integration type id.
const Type = "plex"

func init() {
	integrations.Register(Definition())
}

// Definition describes the settings shown in the wizard.
func Definition() integrations.Definition {
	fields := integrations.TLSFields("http://192.168.1.30:32400")
	fields = append(fields[:1], append([]integrations.Field{
		{Key: "token", Type: integrations.FieldSecret, Required: true},
	}, fields[1:]...)...)
	return integrations.Definition{
		Type:            Type,
		Name:            "Plex",
		Category:        integrations.CategoryMedia,
		Icon:            "plex",
		Fields:          fields,
		DefaultInterval: 15 * time.Second,
		New:             New,
	}
}

// Client polls one Plex server.
type Client struct {
	api *integrations.API
	// Library sizes change slowly and cost one request per library: they
	// are read every few minutes only.
	libs     []integrations.MediaLibrary
	libsRead time.Time
	now      func() time.Time
}

// New validates settings and builds a client.
func New(_ string, s integrations.Settings) (integrations.Instance, error) {
	api, err := integrations.NewAPI(s, "http://192.168.1.30:32400", 15*time.Second)
	if err != nil {
		return nil, err
	}
	token := strings.TrimSpace(s.String("token"))
	if token == "" {
		return nil, &integrations.FieldError{Field: "token", Reason: "required"}
	}
	api.Header.Set("X-Plex-Token", token)
	api.Header.Set("Accept", "application/json")
	api.Header.Set("X-Plex-Product", "Orbitale")
	api.Header.Set("X-Plex-Client-Identifier", "orbitale-dashboard")
	return &Client{api: api, now: time.Now}, nil
}

func (c *Client) get(ctx context.Context, path string, out any) error {
	err := c.api.GetJSON(ctx, path, out)
	var he *integrations.HTTPError
	if errors.As(err, &he) {
		switch he.Status {
		case http.StatusUnauthorized, http.StatusForbidden:
			return &integrations.FieldError{Field: "token", Reason: "Plex rejected the token: use the X-Plex-Token of the server owner"}
		case http.StatusNotFound:
			return fmt.Errorf("%s not found: is this the Plex Media Server address (port 32400)?", he.Path)
		}
		return fmt.Errorf("Plex returned %w", he)
	}
	return err
}

type root struct {
	MediaContainer struct {
		FriendlyName string `json:"friendlyName"`
		Version      string `json:"version"`
	} `json:"MediaContainer"`
}

type sessions struct {
	MediaContainer struct {
		Metadata []struct {
			SessionKey       string `json:"sessionKey"`
			Title            string `json:"title"`
			GrandparentTitle string `json:"grandparentTitle"`
			ParentTitle      string `json:"parentTitle"`
			ParentIndex      *int   `json:"parentIndex"`
			Index            *int   `json:"index"`
			Type             string `json:"type"`
			Year             int    `json:"year"`
			Duration         int64  `json:"duration"`   // ms
			ViewOffset       int64  `json:"viewOffset"` // ms
			User             struct {
				Title string `json:"title"`
			} `json:"User"`
			Player struct {
				Title   string `json:"title"`
				Product string `json:"product"`
				State   string `json:"state"`
			} `json:"Player"`
			Session struct {
				ID        string  `json:"id"`
				Bandwidth float64 `json:"bandwidth"` // kbps
			} `json:"Session"`
			Transcode *struct {
				VideoDecision string `json:"videoDecision"`
				AudioDecision string `json:"audioDecision"`
			} `json:"TranscodeSession"`
		} `json:"Metadata"`
	} `json:"MediaContainer"`
}

type sections struct {
	MediaContainer struct {
		Directory []struct {
			Key   string `json:"key"`
			Title string `json:"title"`
			Type  string `json:"type"`
		} `json:"Directory"`
	} `json:"MediaContainer"`
}

type sized struct {
	MediaContainer struct {
		TotalSize int `json:"totalSize"`
		Size      int `json:"size"`
	} `json:"MediaContainer"`
}

// Test checks the token and reads the server name.
func (c *Client) Test(ctx context.Context) (integrations.TestResult, error) {
	var r root
	if err := c.get(ctx, "/", &r); err != nil {
		return integrations.TestResult{}, err
	}
	var s sessions
	if err := c.get(ctx, "/status/sessions", &s); err != nil {
		return integrations.TestResult{}, err
	}
	return integrations.TestResult{
		Summary: strings.TrimSpace(fmt.Sprintf("Plex %s on %s", shortVersion(r.MediaContainer.Version), r.MediaContainer.FriendlyName)),
		Counts:  map[string]int{"streams": len(s.MediaContainer.Metadata)},
	}, nil
}

// shortVersion drops Plex's build hash: 1.41.3.9314-a0bfb8370 → 1.41.3.
func shortVersion(v string) string {
	v, _, _ = strings.Cut(v, "-")
	if parts := strings.Split(v, "."); len(parts) > 3 {
		v = strings.Join(parts[:3], ".")
	}
	return v
}

// Poll reads streams, and library sizes every 10 minutes.
func (c *Client) Poll(ctx context.Context) (integrations.Result, error) {
	var r root
	if err := c.get(ctx, "/", &r); err != nil {
		return integrations.Result{}, err
	}
	var s sessions
	if err := c.get(ctx, "/status/sessions", &s); err != nil {
		return integrations.Result{}, err
	}
	m := &integrations.Media{Source: Type, Kind: integrations.MediaServer, App: "Plex", Version: shortVersion(r.MediaContainer.Version), Streams: []integrations.MediaStream{}}
	for _, x := range s.MediaContainer.Metadata {
		st := integrations.MediaStream{
			ID: cmpOr(x.Session.ID, x.SessionKey), User: x.User.Title, Title: x.Title,
			Device: x.Player.Title, Client: x.Player.Product, Paused: x.Player.State == "paused",
			Kbps: x.Session.Bandwidth,
		}
		if x.Transcode != nil {
			st.Transcode = x.Transcode.VideoDecision == "transcode" || x.Transcode.AudioDecision == "transcode"
		}
		switch x.Type {
		case "episode":
			st.Type = "episode"
			st.Subtitle = x.GrandparentTitle
			if x.ParentIndex != nil && x.Index != nil {
				st.Subtitle += fmt.Sprintf(" · S%02dE%02d", *x.ParentIndex, *x.Index)
			}
		case "movie":
			st.Type = "movie"
			if x.Year > 0 {
				st.Subtitle = fmt.Sprint(x.Year)
			}
		case "track":
			st.Type = "music"
			st.Subtitle = strings.Trim(x.GrandparentTitle+" · "+x.ParentTitle, " ·")
		default:
			st.Type = "misc"
		}
		if x.Duration > 0 {
			st.Progress = float64(x.ViewOffset) / float64(x.Duration) * 100
		}
		m.Streams = append(m.Streams, st)
	}
	sort.SliceStable(m.Streams, func(i, j int) bool { return m.Streams[i].User < m.Streams[j].User })

	var res integrations.Result
	if c.libs == nil || c.now().Sub(c.libsRead) > 10*time.Minute {
		libs, err := c.libraries(ctx)
		if err != nil {
			res.Warnings = append(res.Warnings, "library sizes unavailable: "+err.Error())
		} else {
			c.libs, c.libsRead = libs, c.now()
		}
	}
	m.Libraries = c.libs
	res.Media = m
	return res, nil
}

func (c *Client) libraries(ctx context.Context) ([]integrations.MediaLibrary, error) {
	var secs sections
	if err := c.get(ctx, "/library/sections", &secs); err != nil {
		return nil, err
	}
	out := []integrations.MediaLibrary{}
	for _, d := range secs.MediaContainer.Directory {
		var n sized
		if err := c.get(ctx, "/library/sections/"+url.PathEscape(d.Key)+"/all?X-Plex-Container-Start=0&X-Plex-Container-Size=0", &n); err != nil {
			return nil, err
		}
		count := n.MediaContainer.TotalSize
		if count == 0 {
			count = n.MediaContainer.Size
		}
		out = append(out, integrations.MediaLibrary{Name: d.Title, Type: libType(d.Type), Count: count})
	}
	return out, nil
}

func libType(t string) string {
	switch t {
	case "movie":
		return "movies"
	case "show":
		return "shows"
	case "artist":
		return "music"
	case "photo":
		return "photos"
	}
	return "misc"
}

func cmpOr(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}
