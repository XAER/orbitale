// Package jellyfin reads active streams and library counts from Jellyfin
// (and Emby, which shares the API) with an API key.
package jellyfin

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/XAER/orbitale/internal/integrations"
)

// Type is the integration type id.
const Type = "jellyfin"

func init() {
	integrations.Register(Definition())
}

// Definition describes the settings shown in the wizard.
func Definition() integrations.Definition {
	fields := integrations.TLSFields("http://192.168.1.30:8096")
	fields = append(fields[:1], append([]integrations.Field{
		{Key: "api_key", Type: integrations.FieldSecret, Required: true},
	}, fields[1:]...)...)
	return integrations.Definition{
		Type:            Type,
		Name:            "Jellyfin",
		Category:        integrations.CategoryMedia,
		Icon:            "jellyfin",
		Fields:          fields,
		DefaultInterval: 15 * time.Second,
		New:             New,
	}
}

// Client polls one Jellyfin server.
type Client struct {
	api *integrations.API
}

// New validates settings and builds a client.
func New(_ string, s integrations.Settings) (integrations.Instance, error) {
	api, err := integrations.NewAPI(s, "http://192.168.1.30:8096", 15*time.Second)
	if err != nil {
		return nil, err
	}
	key := strings.TrimSpace(s.String("api_key"))
	if key == "" {
		return nil, &integrations.FieldError{Field: "api_key", Reason: "required"}
	}
	api.Header.Set("Authorization", `MediaBrowser Token="`+key+`"`)
	api.Header.Set("X-Emby-Token", key) // Emby and older Jellyfin
	api.Header.Set("Accept", "application/json")
	return &Client{api: api}, nil
}

func (c *Client) get(ctx context.Context, path string, out any) error {
	err := c.api.GetJSON(ctx, path, out)
	var he *integrations.HTTPError
	if errors.As(err, &he) {
		switch he.Status {
		case http.StatusUnauthorized, http.StatusForbidden:
			return &integrations.FieldError{Field: "api_key", Reason: "Jellyfin rejected the API key"}
		case http.StatusNotFound:
			return fmt.Errorf("%s not found: is this the Jellyfin address?", he.Path)
		}
		return fmt.Errorf("Jellyfin returned %w", he)
	}
	return err
}

type systemInfo struct {
	ServerName  string `json:"ServerName"`
	Version     string `json:"Version"`
	ProductName string `json:"ProductName"`
}

type session struct {
	ID         string `json:"Id"`
	UserName   string `json:"UserName"`
	Client     string `json:"Client"`
	DeviceName string `json:"DeviceName"`
	NowPlaying *struct {
		Name         string `json:"Name"`
		SeriesName   string `json:"SeriesName"`
		Album        string `json:"Album"`
		AlbumArtist  string `json:"AlbumArtist"`
		Season       *int   `json:"ParentIndexNumber"`
		Episode      *int   `json:"IndexNumber"`
		Type         string `json:"Type"`
		ProductionYr int    `json:"ProductionYear"`
		RunTimeTicks int64  `json:"RunTimeTicks"`
	} `json:"NowPlayingItem"`
	PlayState struct {
		PositionTicks int64  `json:"PositionTicks"`
		IsPaused      bool   `json:"IsPaused"`
		PlayMethod    string `json:"PlayMethod"`
	} `json:"PlayState"`
	Transcoding *struct {
		Bitrate float64 `json:"Bitrate"` // bits per second
	} `json:"TranscodingInfo"`
}

type counts struct {
	Movies   int `json:"MovieCount"`
	Series   int `json:"SeriesCount"`
	Episodes int `json:"EpisodeCount"`
	Songs    int `json:"SongCount"`
	Albums   int `json:"AlbumCount"`
	Books    int `json:"BookCount"`
}

// Test checks the key and reads the server name.
func (c *Client) Test(ctx context.Context) (integrations.TestResult, error) {
	var info systemInfo
	if err := c.get(ctx, "/System/Info", &info); err != nil {
		return integrations.TestResult{}, err
	}
	var sessions []session
	if err := c.get(ctx, "/Sessions?activeWithinSeconds=960", &sessions); err != nil {
		return integrations.TestResult{}, err
	}
	return integrations.TestResult{
		Summary: strings.TrimSpace(fmt.Sprintf("%s %s on %s", product(info), info.Version, info.ServerName)),
		Counts:  map[string]int{"streams": len(streams(sessions))},
	}, nil
}

func product(info systemInfo) string {
	if strings.Contains(strings.ToLower(info.ProductName), "emby") {
		return "Emby"
	}
	return "Jellyfin"
}

// Poll reads streams and library counts.
func (c *Client) Poll(ctx context.Context) (integrations.Result, error) {
	var info systemInfo
	if err := c.get(ctx, "/System/Info", &info); err != nil {
		return integrations.Result{}, err
	}
	var sessions []session
	if err := c.get(ctx, "/Sessions?activeWithinSeconds=960", &sessions); err != nil {
		return integrations.Result{}, err
	}
	m := &integrations.Media{Source: Type, Kind: integrations.MediaServer, App: product(info), Version: info.Version, Streams: streams(sessions)}
	var res integrations.Result
	var n counts
	if err := c.get(ctx, "/Items/Counts", &n); err != nil {
		res.Warnings = append(res.Warnings, "library counts unavailable: "+err.Error())
	} else {
		// Jellyfin counts by item type; the UI names them by Type.
		for _, l := range []integrations.MediaLibrary{
			{Type: "movies", Count: n.Movies},
			{Type: "shows", Count: n.Series},
			{Type: "episodes", Count: n.Episodes},
			{Type: "music", Count: n.Albums},
			{Type: "songs", Count: n.Songs},
			{Type: "books", Count: n.Books},
		} {
			if l.Count > 0 {
				m.Libraries = append(m.Libraries, l)
			}
		}
	}
	res.Media = m
	return res, nil
}

func streams(sessions []session) []integrations.MediaStream {
	out := []integrations.MediaStream{}
	for _, s := range sessions {
		it := s.NowPlaying
		if it == nil {
			continue
		}
		st := integrations.MediaStream{
			ID: s.ID, User: s.UserName, Title: it.Name, Device: s.DeviceName, Client: s.Client,
			Paused: s.PlayState.IsPaused, Transcode: s.PlayState.PlayMethod == "Transcode",
		}
		switch it.Type {
		case "Episode":
			st.Type = "episode"
			st.Subtitle = it.SeriesName
			if it.Season != nil && it.Episode != nil {
				st.Subtitle += fmt.Sprintf(" · S%02dE%02d", *it.Season, *it.Episode)
			}
		case "Movie":
			st.Type = "movie"
			if it.ProductionYr > 0 {
				st.Subtitle = fmt.Sprint(it.ProductionYr)
			}
		case "Audio":
			st.Type = "music"
			st.Subtitle = strings.Trim(it.AlbumArtist+" · "+it.Album, " ·")
		default:
			st.Type = "misc"
		}
		if it.RunTimeTicks > 0 {
			st.Progress = float64(s.PlayState.PositionTicks) / float64(it.RunTimeTicks) * 100
		}
		if s.Transcoding != nil && s.Transcoding.Bitrate > 0 {
			st.Kbps = s.Transcoding.Bitrate / 1000
		}
		out = append(out, st)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].User < out[j].User })
	return out
}
