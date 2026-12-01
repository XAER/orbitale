// Package speedtest reads the latest result of Speedtest Tracker
// (github.com/alexjustesen/speedtest-tracker) as values for the widgets.
package speedtest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/XAER/orbitale/internal/integrations"
)

// Type is the integration type id.
const Type = "speedtest"

const example = "http://192.168.1.30:8765"

func init() {
	integrations.Register(Definition())
}

// Definition describes the settings shown in the wizard.
func Definition() integrations.Definition {
	fields := integrations.TLSFields(example)
	fields = append(fields[:1], append([]integrations.Field{
		{Key: "token", Type: integrations.FieldSecret},
	}, fields[1:]...)...)
	return integrations.Definition{
		Type:            Type,
		Name:            "Speedtest Tracker",
		Category:        integrations.CategoryMonitoring,
		Icon:            "speedtest-tracker",
		Fields:          fields,
		DefaultInterval: 5 * time.Minute,
		New:             New,
	}
}

// Client polls one Speedtest Tracker.
type Client struct {
	api   *integrations.API
	token bool
}

// New validates settings and builds a client.
func New(_ string, s integrations.Settings) (integrations.Instance, error) {
	api, err := integrations.NewAPI(s, example, 15*time.Second)
	if err != nil {
		return nil, err
	}
	api.Header.Set("Accept", "application/json")
	token := strings.TrimSpace(s.String("token"))
	if token != "" {
		api.Header.Set("Authorization", "Bearer "+token)
	}
	return &Client{api: api, token: token != ""}, nil
}

// result covers both the v1 API (/api/v1/results/latest: download in bytes
// per second, plus download_bits) and the older /api/speedtest/latest
// (download in Mbit/s).
type result struct {
	Ping         *flexNum `json:"ping"`
	Download     *flexNum `json:"download"`
	Upload       *flexNum `json:"upload"`
	DownloadBits *flexNum `json:"download_bits"`
	UploadBits   *flexNum `json:"upload_bits"`
	Healthy      *bool    `json:"healthy"`
	Failed       *bool    `json:"failed"`
	Status       string   `json:"status"`
	CreatedAt    flexTime `json:"created_at"`
	ServerName   string   `json:"server_name"`
	// Data is the raw Ookla payload of the v1 API (jitter, server). It is
	// read leniently: some versions send it as a string.
	Data json.RawMessage `json:"data"`
}

type ooklaData struct {
	Ping *struct {
		Jitter *flexNum `json:"jitter"`
	} `json:"ping"`
	Server *struct {
		Name     string `json:"name"`
		Location string `json:"location"`
	} `json:"server"`
}

func (r result) failed() bool { return (r.Failed != nil && *r.Failed) || r.Status == "failed" }

// flexTime reads the time of a result. Older versions send RFC 3339; the v1
// API sends Laravel's "2006-01-02 15:04:05" with no zone, which is UTC
// (Speedtest Tracker keeps APP_TIMEZONE at UTC and converts only for display).
type flexTime struct{ time.Time }

var timeLayouts = []string{time.RFC3339Nano, "2006-01-02 15:04:05", "2006-01-02T15:04:05.999999", "2006-01-02 15:04:05.999999"}

func (t *flexTime) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	for _, layout := range timeLayouts {
		if x, err := time.Parse(layout, s); err == nil {
			t.Time = x
			return nil
		}
	}
	return nil // unreadable or null: leave it unset rather than failing the poll
}

// flexNum reads a number sent as a JSON number or as a string.
type flexNum float64

func (f *flexNum) UnmarshalJSON(b []byte) error {
	x, err := strconv.ParseFloat(strings.Trim(string(b), `"`), 64)
	if err != nil {
		return nil // unreadable: leave it as zero rather than failing the poll
	}
	*f = flexNum(x)
	return nil
}

func (f *flexNum) ptr() *float64 {
	if f == nil {
		return nil
	}
	x := float64(*f)
	return &x
}

type envelope struct {
	Data json.RawMessage `json:"data"`
}

// latest reads the newest result. v1 is true when it came from the v1 API.
func (c *Client) latest(ctx context.Context) (result, bool, error) {
	var r result
	var env envelope
	var he *integrations.HTTPError
	if c.token {
		err := c.api.GetJSON(ctx, "/api/v1/results/latest", &env)
		switch {
		case err == nil:
			return r, true, json.Unmarshal(env.Data, &r)
		case errors.As(err, &he) && (he.Status == http.StatusUnauthorized || he.Status == http.StatusForbidden):
			return r, false, &integrations.FieldError{Field: "token", Reason: "Speedtest Tracker refused the API token (it needs the results:read ability)"}
		case !errors.As(err, &he) || he.Status != http.StatusNotFound:
			return r, false, err
		}
	}
	err := c.api.GetJSON(ctx, "/api/speedtest/latest", &env)
	if errors.As(err, &he) {
		switch he.Status {
		case http.StatusUnauthorized, http.StatusForbidden:
			return r, false, &integrations.FieldError{Field: "token", Reason: "this version needs an API token: create one under API Tokens with the results:read ability"}
		case http.StatusNotFound:
			return r, false, errors.New("no result yet, or this is not the Speedtest Tracker address")
		}
		return r, false, fmt.Errorf("Speedtest Tracker returned %w", he)
	}
	if err != nil {
		return r, false, err
	}
	return r, false, json.Unmarshal(env.Data, &r)
}

// Test reads the latest result.
func (c *Client) Test(ctx context.Context) (integrations.TestResult, error) {
	res, err := c.Poll(ctx)
	if err != nil {
		return integrations.TestResult{}, err
	}
	summary := "Speedtest Tracker"
	for _, v := range res.Values {
		if v.Key == "download" {
			summary += ", last download " + v.Value + " " + v.Unit
		}
	}
	return integrations.TestResult{Summary: summary, Counts: map[string]int{"values": len(res.Values)}}, nil
}

func mbps(bits *float64, v1Bytes *float64, legacyMbps *float64, v1 bool) *float64 {
	var x float64
	switch {
	case bits != nil && *bits > 0:
		x = *bits / 1e6
	case v1 && v1Bytes != nil:
		x = *v1Bytes * 8 / 1e6
	case legacyMbps != nil:
		x = *legacyMbps
	default:
		return nil
	}
	x = math.Round(x*10) / 10
	return &x
}

// Poll reads the latest result.
func (c *Client) Poll(ctx context.Context) (integrations.Result, error) {
	r, v1, err := c.latest(ctx)
	if err != nil {
		return integrations.Result{}, err
	}
	var out []integrations.Value
	num := func(key, label string, n *float64, unit string) {
		v := integrations.Value{Key: key, Label: label, Unit: unit, Kind: "speedtest"}
		if n == nil {
			v.State = "unavailable"
		} else {
			v.Number = n
			v.Value = strconv.FormatFloat(*n, 'f', -1, 64)
		}
		out = append(out, v)
	}
	num("download", "Download", mbps(r.DownloadBits.ptr(), r.Download.ptr(), r.Download.ptr(), v1), "Mbit/s")
	num("upload", "Upload", mbps(r.UploadBits.ptr(), r.Upload.ptr(), r.Upload.ptr(), v1), "Mbit/s")
	var ping *float64
	if p := r.Ping.ptr(); p != nil {
		x := math.Round(*p*10) / 10
		ping = &x
	}
	num("ping", "Ping", ping, "ms")
	if !r.CreatedAt.IsZero() {
		out = append(out, integrations.Value{Key: "tested_at", Label: "Last test", Value: r.CreatedAt.UTC().Format(time.RFC3339), Kind: "speedtest"})
	}
	problem := integrations.Value{Key: "healthy", Label: "Last test result", Kind: "speedtest", DeviceClass: "problem", State: "off", Value: "ok"}
	switch {
	case r.failed():
		problem.State, problem.Value = "on", "failed"
	case r.Healthy != nil && !*r.Healthy:
		problem.State, problem.Value = "on", "below threshold"
	}
	out = append(out, problem)
	return integrations.Result{Values: out}, nil
}

// historyPages caps how many pages one history read fetches.
const historyPages = 40

// SpeedtestHistory lists the tests run between from and to through the v1
// API, newest first page by page, until it reaches tests older than from.
func (c *Client) SpeedtestHistory(ctx context.Context, from, to time.Time) ([]integrations.SpeedtestPoint, error) {
	if !c.token {
		return nil, integrations.ErrNoHistory
	}
	var out []integrations.SpeedtestPoint
	for page := 1; page <= historyPages; page++ {
		q := url.Values{}
		q.Set("filter[start_at]", from.UTC().Format("2006-01-02"))
		q.Set("sort", "-created_at")
		q.Set("per.page", "500")
		q.Set("page", strconv.Itoa(page))
		var resp struct {
			Data []result `json:"data"`
			Meta struct {
				LastPage int `json:"last_page"`
			} `json:"meta"`
		}
		var he *integrations.HTTPError
		err := c.api.GetJSON(ctx, "/api/v1/results?"+q.Encode(), &resp)
		switch {
		case errors.As(err, &he) && he.Status == http.StatusNotFound:
			return nil, integrations.ErrNoHistory
		case errors.As(err, &he) && (he.Status == http.StatusUnauthorized || he.Status == http.StatusForbidden):
			return nil, errors.New("Speedtest Tracker refused the API token (it needs the results:read ability)")
		case err != nil:
			return nil, err
		}
		older := false
		for _, r := range resp.Data {
			t := r.CreatedAt.Time
			switch {
			case t.IsZero() || t.After(to):
				continue
			case t.Before(from):
				older = true
				continue
			}
			out = append(out, point(r, t))
		}
		if older || len(resp.Data) == 0 || page >= resp.Meta.LastPage {
			break
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].T < out[j].T })
	return out, nil
}

func point(r result, t time.Time) integrations.SpeedtestPoint {
	p := integrations.SpeedtestPoint{T: t.Unix(), Failed: r.failed(), Unhealthy: r.Healthy != nil && !*r.Healthy}
	if !p.Failed {
		p.Download = mbps(r.DownloadBits.ptr(), r.Download.ptr(), nil, true)
		p.Upload = mbps(r.UploadBits.ptr(), r.Upload.ptr(), nil, true)
		p.Ping = round1(r.Ping.ptr())
	}
	var d ooklaData
	if len(r.Data) > 0 && json.Unmarshal(r.Data, &d) == nil {
		if d.Ping != nil {
			p.Jitter = round1(d.Ping.Jitter.ptr())
		}
		if sv := d.Server; sv != nil {
			p.Server = strings.Join(nonEmpty(strings.TrimSpace(sv.Name), strings.TrimSpace(sv.Location)), " · ")
		}
	}
	return p
}

func round1(x *float64) *float64 {
	if x == nil {
		return nil
	}
	v := math.Round(*x*10) / 10
	return &v
}

func nonEmpty(s ...string) []string {
	var out []string
	for _, x := range s {
		if x != "" {
			out = append(out, x)
		}
	}
	return out
}
