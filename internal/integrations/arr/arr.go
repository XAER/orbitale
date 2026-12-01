// Package arr reads the download queue, upcoming releases, missing items
// and health checks of Sonarr, Radarr and Lidarr with their API key. The
// app is detected from the API, so one integration type covers all three.
package arr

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
const Type = "arr"

func init() {
	integrations.Register(Definition())
}

// Definition describes the settings shown in the wizard.
func Definition() integrations.Definition {
	fields := integrations.TLSFields("http://192.168.1.30:8989")
	fields = append(fields[:1], append([]integrations.Field{
		{Key: "api_key", Type: integrations.FieldSecret, Required: true},
	}, fields[1:]...)...)
	return integrations.Definition{
		Type:            Type,
		Name:            "Sonarr, Radarr, Lidarr",
		Category:        integrations.CategoryMedia,
		Icon:            "sonarr",
		Fields:          fields,
		DefaultInterval: 60 * time.Second,
		New:             New,
	}
}

// Client polls one *arr app.
type Client struct {
	api *integrations.API
	now func() time.Time
	// prefix is /api/v3 (Sonarr, Radarr) or /api/v1 (Lidarr), found on the
	// first request.
	prefix string
	app    string
}

// New validates settings and builds a client.
func New(_ string, s integrations.Settings) (integrations.Instance, error) {
	api, err := integrations.NewAPI(s, "http://192.168.1.30:8989", 20*time.Second)
	if err != nil {
		return nil, err
	}
	key := strings.TrimSpace(s.String("api_key"))
	if key == "" {
		return nil, &integrations.FieldError{Field: "api_key", Reason: "required"}
	}
	api.Header.Set("X-Api-Key", key)
	api.Header.Set("Accept", "application/json")
	return &Client{api: api, now: time.Now}, nil
}

func (c *Client) get(ctx context.Context, path string, out any) error {
	err := c.api.GetJSON(ctx, path, out)
	var he *integrations.HTTPError
	if errors.As(err, &he) {
		switch he.Status {
		case http.StatusUnauthorized, http.StatusForbidden:
			return &integrations.FieldError{Field: "api_key", Reason: "the app rejected the API key (Settings → General → API Key)"}
		}
		return fmt.Errorf("%s returned %w", cmpOr(c.app, "the app"), he)
	}
	return err
}

type status struct {
	AppName      string `json:"appName"`
	InstanceName string `json:"instanceName"`
	Version      string `json:"version"`
}

// detect finds the API version and the app.
func (c *Client) detect(ctx context.Context) (status, error) {
	var st status
	var firstErr error
	for _, p := range []string{"/api/v3", "/api/v1"} {
		err := c.get(ctx, p+"/system/status", &st)
		var he *integrations.HTTPError
		if errors.As(err, &he) && he.Status == http.StatusNotFound {
			firstErr = cmpErr(firstErr, err)
			continue
		}
		if err != nil {
			return st, err
		}
		c.prefix, c.app = p, st.AppName
		switch st.AppName {
		case "Sonarr", "Radarr", "Lidarr":
			return st, nil
		case "":
			return st, errors.New("this does not look like Sonarr, Radarr or Lidarr")
		default:
			return st, fmt.Errorf("%s is not supported yet: Orbitale reads Sonarr, Radarr and Lidarr", st.AppName)
		}
	}
	return st, fmt.Errorf("no *arr API found at this address: %w", firstErr)
}

// Test checks the key and names the app.
func (c *Client) Test(ctx context.Context) (integrations.TestResult, error) {
	st, err := c.detect(ctx)
	if err != nil {
		return integrations.TestResult{}, err
	}
	var q queue
	if err := c.get(ctx, c.prefix+"/queue?pageSize=1", &q); err != nil {
		return integrations.TestResult{}, err
	}
	return integrations.TestResult{
		Summary: strings.TrimSpace(st.AppName + " " + st.Version),
		Counts:  map[string]int{"queue": q.TotalRecords},
	}, nil
}

type queue struct {
	TotalRecords int `json:"totalRecords"`
	Records      []struct {
		Title                 string  `json:"title"`
		Status                string  `json:"status"`
		TrackedDownloadStatus string  `json:"trackedDownloadStatus"`
		TrackedDownloadState  string  `json:"trackedDownloadState"`
		Size                  float64 `json:"size"`
		SizeLeft              float64 `json:"sizeleft"`
		TimeLeft              string  `json:"timeleft"`
		ErrorMessage          string  `json:"errorMessage"`
		StatusMessages        []struct {
			Title    string   `json:"title"`
			Messages []string `json:"messages"`
		} `json:"statusMessages"`
		Series  *seriesRef  `json:"series"`
		Episode *episodeRef `json:"episode"`
		Movie   *movieRef   `json:"movie"`
		Artist  *artistRef  `json:"artist"`
		Album   *albumRef   `json:"album"`
	} `json:"records"`
}

type seriesRef struct {
	Title string `json:"title"`
}

type episodeRef struct {
	Season  int `json:"seasonNumber"`
	Episode int `json:"episodeNumber"`
}

type movieRef struct {
	Title string `json:"title"`
	Year  int    `json:"year"`
}

type artistRef struct {
	Name string `json:"artistName"`
}

type albumRef struct {
	Title string `json:"title"`
}

type calendarItem struct {
	// Sonarr
	Title   string                  `json:"title"`
	Season  int                     `json:"seasonNumber"`
	Episode int                     `json:"episodeNumber"`
	AirDate *time.Time              `json:"airDateUtc"`
	HasFile bool                    `json:"hasFile"`
	Series  *struct{ Title string } `json:"series"`
	// Radarr
	Year            int        `json:"year"`
	InCinemas       *time.Time `json:"inCinemas"`
	DigitalRelease  *time.Time `json:"digitalRelease"`
	PhysicalRelease *time.Time `json:"physicalRelease"`
	// Lidarr
	ReleaseDate *time.Time `json:"releaseDate"`
	Artist      *artistRef `json:"artist"`
	Statistics  *struct {
		TrackFileCount int `json:"trackFileCount"`
	} `json:"statistics"`
}

type health struct {
	Type    string `json:"type"`
	Message string `json:"message"`
}

// Poll reads queue, the next 7 days, missing items and health.
func (c *Client) Poll(ctx context.Context) (integrations.Result, error) {
	st, err := c.detect(ctx)
	if err != nil {
		return integrations.Result{}, err
	}
	m := &integrations.Media{Source: Type, Kind: integrations.MediaArr, App: st.AppName, Version: st.Version,
		Queue: []integrations.MediaQueueItem{}, Upcoming: []integrations.MediaUpcoming{}, Health: []integrations.MediaHealth{}}
	var res integrations.Result

	include := map[string]string{"Sonarr": "&includeSeries=true&includeEpisode=true", "Radarr": "&includeMovie=true", "Lidarr": "&includeArtist=true&includeAlbum=true"}[st.AppName]
	var q queue
	if err := c.get(ctx, c.prefix+"/queue?pageSize=20&sortKey=timeleft&sortDirection=ascending"+include, &q); err != nil {
		return integrations.Result{}, err
	}
	for _, r := range q.Records {
		it := integrations.MediaQueueItem{Title: queueTitle(st.AppName, r.Title, r.Series, r.Episode, r.Movie, r.Artist, r.Album), Status: strings.ToLower(cmpOr(r.TrackedDownloadState, r.Status)), TimeLeft: r.TimeLeft}
		if r.Size > 0 {
			it.Progress = (r.Size - r.SizeLeft) / r.Size * 100
		}
		if r.TrackedDownloadStatus == "warning" || r.TrackedDownloadStatus == "error" {
			it.Problem = r.ErrorMessage
			for _, sm := range r.StatusMessages {
				if it.Problem == "" && len(sm.Messages) > 0 {
					it.Problem = sm.Messages[0]
				}
			}
			if it.Problem == "" {
				it.Problem = r.TrackedDownloadStatus
			}
		}
		m.Queue = append(m.Queue, it)
	}

	now := c.now().UTC()
	start, end := now.Truncate(24*time.Hour), now.Add(7*24*time.Hour)
	calInclude := map[string]string{"Sonarr": "&includeSeries=true", "Lidarr": "&includeArtist=true"}[st.AppName]
	var cal []calendarItem
	if err := c.get(ctx, c.prefix+"/calendar?start="+url.QueryEscape(start.Format(time.RFC3339))+"&end="+url.QueryEscape(end.Format(time.RFC3339))+calInclude, &cal); err != nil {
		res.Warnings = append(res.Warnings, "calendar unavailable: "+err.Error())
	}
	for _, it := range cal {
		if u, ok := upcoming(st.AppName, it, start, end); ok {
			m.Upcoming = append(m.Upcoming, u)
		}
	}
	sort.SliceStable(m.Upcoming, func(i, j int) bool { return m.Upcoming[i].At < m.Upcoming[j].At })
	if len(m.Upcoming) > 15 {
		m.Upcoming = m.Upcoming[:15]
	}

	if n, err := c.missing(ctx, st.AppName); err != nil {
		res.Warnings = append(res.Warnings, "missing items unavailable: "+err.Error())
	} else {
		m.Missing = &n
	}

	var hs []health
	if err := c.get(ctx, c.prefix+"/health", &hs); err == nil {
		for _, h := range hs {
			if h.Type == "warning" || h.Type == "error" {
				m.Health = append(m.Health, integrations.MediaHealth{Level: h.Type, Message: h.Message})
			}
		}
	}
	res.Media = m
	return res, nil
}

func queueTitle(app, raw string, series *seriesRef, ep *episodeRef, movie *movieRef, artist *artistRef, album *albumRef) string {
	switch {
	case app == "Sonarr" && series != nil:
		if ep != nil {
			return fmt.Sprintf("%s · S%02dE%02d", series.Title, ep.Season, ep.Episode)
		}
		return series.Title
	case app == "Radarr" && movie != nil:
		if movie.Year > 0 {
			return fmt.Sprintf("%s (%d)", movie.Title, movie.Year)
		}
		return movie.Title
	case app == "Lidarr" && artist != nil && album != nil:
		return artist.Name + " · " + album.Title
	}
	return raw
}

// upcoming turns a calendar entry into a release inside [start, end).
func upcoming(app string, it calendarItem, start, end time.Time) (integrations.MediaUpcoming, bool) {
	in := func(t *time.Time) bool { return t != nil && !t.Before(start) && t.Before(end) }
	switch app {
	case "Sonarr":
		if !in(it.AirDate) {
			return integrations.MediaUpcoming{}, false
		}
		title := it.Title
		sub := fmt.Sprintf("S%02dE%02d", it.Season, it.Episode)
		if it.Series != nil {
			title, sub = it.Series.Title, sub+" · "+it.Title
		}
		return integrations.MediaUpcoming{Title: title, Subtitle: sub, At: it.AirDate.Unix(), HasFile: it.HasFile}, true
	case "Radarr":
		// The first release that falls in the window.
		for _, r := range []struct {
			at   *time.Time
			kind string
		}{{it.DigitalRelease, "digital"}, {it.PhysicalRelease, "physical"}, {it.InCinemas, "cinema"}} {
			if in(r.at) {
				title := it.Title
				if it.Year > 0 {
					title = fmt.Sprintf("%s (%d)", it.Title, it.Year)
				}
				return integrations.MediaUpcoming{Title: title, Subtitle: r.kind, At: r.at.Unix(), HasFile: it.HasFile}, true
			}
		}
	case "Lidarr":
		if !in(it.ReleaseDate) {
			return integrations.MediaUpcoming{}, false
		}
		title := it.Title
		if it.Artist != nil {
			title = it.Artist.Name + " · " + it.Title
		}
		has := it.Statistics != nil && it.Statistics.TrackFileCount > 0
		return integrations.MediaUpcoming{Title: title, At: it.ReleaseDate.Unix(), HasFile: has}, true
	}
	return integrations.MediaUpcoming{}, false
}

// missing counts monitored items without a file. Radarr has no wanted
// endpoint in older versions, so the movie list is counted instead.
func (c *Client) missing(ctx context.Context, app string) (int, error) {
	var w struct {
		TotalRecords int `json:"totalRecords"`
	}
	err := c.get(ctx, c.prefix+"/wanted/missing?pageSize=1&monitored=true", &w)
	var he *integrations.HTTPError
	if err == nil {
		return w.TotalRecords, nil
	}
	if app != "Radarr" || !errors.As(err, &he) || he.Status != http.StatusNotFound {
		return 0, err
	}
	var movies []struct {
		Monitored   bool `json:"monitored"`
		HasFile     bool `json:"hasFile"`
		IsAvailable bool `json:"isAvailable"`
	}
	if err := c.get(ctx, c.prefix+"/movie", &movies); err != nil {
		return 0, err
	}
	n := 0
	for _, mv := range movies {
		if mv.Monitored && !mv.HasFile && mv.IsAvailable {
			n++
		}
	}
	return n, nil
}

func cmpOr(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

func cmpErr(a, b error) error {
	if a != nil {
		return a
	}
	return b
}
