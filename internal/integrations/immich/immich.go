// Package immich reads Immich with an API key: library counts and size,
// storage use and background jobs, as values for the widgets.
package immich

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/XAER/orbitale/internal/integrations"
)

// Type is the integration type id.
const Type = "immich"

const example = "http://192.168.1.30:2283"

func init() {
	integrations.Register(Definition())
}

// Definition describes the settings shown in the wizard.
func Definition() integrations.Definition {
	fields := integrations.TLSFields(example)
	fields = append(fields[:1], append([]integrations.Field{
		{Key: "api_key", Type: integrations.FieldSecret, Required: true},
	}, fields[1:]...)...)
	return integrations.Definition{
		Type:            Type,
		Name:            "Immich",
		Category:        integrations.CategoryMedia,
		Icon:            "immich",
		Fields:          fields,
		DefaultInterval: 60 * time.Second,
		New:             New,
	}
}

// Client polls one Immich server.
type Client struct {
	api *integrations.API
	// legacy is true for servers before 1.118, whose endpoints live under
	// /api/server-info.
	legacy bool
}

// New validates settings and builds a client.
func New(_ string, s integrations.Settings) (integrations.Instance, error) {
	api, err := integrations.NewAPI(s, example, 15*time.Second)
	if err != nil {
		return nil, err
	}
	api.Base.Path = strings.TrimSuffix(api.Base.Path, "/api")
	key := strings.TrimSpace(s.String("api_key"))
	if key == "" {
		return nil, &integrations.FieldError{Field: "api_key", Reason: "required"}
	}
	api.Header.Set("x-api-key", key)
	api.Header.Set("Accept", "application/json")
	return &Client{api: api}, nil
}

func (c *Client) get(ctx context.Context, p string, out any) error {
	path := "/api/server" + p
	if c.legacy {
		path = "/api/server-info" + p
	}
	err := c.api.GetJSON(ctx, path, out)
	var he *integrations.HTTPError
	if errors.As(err, &he) && he.Status == http.StatusNotFound && !c.legacy {
		c.legacy = true
		return c.get(ctx, p, out)
	}
	return c.check(err)
}

func (c *Client) check(err error) error {
	var he *integrations.HTTPError
	if errors.As(err, &he) {
		switch he.Status {
		case http.StatusUnauthorized:
			return &integrations.FieldError{Field: "api_key", Reason: "Immich refused the API key"}
		case http.StatusForbidden:
			return &integrations.FieldError{Field: "api_key", Reason: "the key's user is not an admin: library totals need an admin's API key"}
		case http.StatusNotFound:
			return fmt.Errorf("%s not found: is this the Immich address?", he.Path)
		}
		return fmt.Errorf("Immich returned %w", he)
	}
	return err
}

type version struct {
	Major, Minor, Patch int
}

type stats struct {
	Photos int     `json:"photos"`
	Videos int     `json:"videos"`
	Usage  float64 `json:"usage"`
}

type storage struct {
	DiskSizeRaw         float64 `json:"diskSizeRaw"`
	DiskUseRaw          float64 `json:"diskUseRaw"`
	DiskAvailableRaw    float64 `json:"diskAvailableRaw"`
	DiskUsagePercentage float64 `json:"diskUsagePercentage"`
}

type job struct {
	JobCounts struct {
		Active, Waiting, Failed, Delayed int
	} `json:"jobCounts"`
}

// Test reads the version and the library totals.
func (c *Client) Test(ctx context.Context) (integrations.TestResult, error) {
	res, err := c.Poll(ctx)
	if err != nil {
		return integrations.TestResult{}, err
	}
	var v version
	_ = c.get(ctx, "/version", &v)
	summary := "Immich"
	if v.Major+v.Minor+v.Patch > 0 {
		summary = fmt.Sprintf("Immich %d.%d.%d", v.Major, v.Minor, v.Patch)
	}
	return integrations.TestResult{Summary: summary, Counts: map[string]int{"values": len(res.Values)}}, nil
}

// Poll reads statistics, storage and jobs.
func (c *Client) Poll(ctx context.Context) (integrations.Result, error) {
	var st stats
	if err := c.get(ctx, "/statistics", &st); err != nil {
		return integrations.Result{}, err
	}
	out := []integrations.Value{
		integrations.CountValue("photos", "Photos", st.Photos),
		integrations.CountValue("videos", "Videos", st.Videos),
		integrations.SizeValue("library.size", "Library size", st.Usage),
	}
	var warnings []string
	var disk storage
	if err := c.get(ctx, "/storage", &disk); err == nil && disk.DiskSizeRaw > 0 {
		pct := disk.DiskUsagePercentage
		out = append(out,
			integrations.Value{Key: "disk.used_percent", Label: "Disk used", Value: strconv.FormatFloat(pct, 'f', -1, 64), Number: &pct, Unit: "%"},
			integrations.SizeValue("disk.free", "Disk free", disk.DiskAvailableRaw),
		)
	} else if err != nil {
		warnings = append(warnings, "storage: "+err.Error())
	}
	var jobs map[string]job
	if err := c.check(c.api.GetJSON(ctx, "/api/jobs", &jobs)); err == nil {
		queued, failed := 0, 0
		for _, j := range jobs {
			queued += j.JobCounts.Active + j.JobCounts.Waiting + j.JobCounts.Delayed
			failed += j.JobCounts.Failed
		}
		out = append(out, integrations.CountValue("jobs.queued", "Jobs in queue", queued), integrations.CountValue("jobs.failed", "Failed jobs", failed))
	} else {
		warnings = append(warnings, "jobs: "+err.Error())
	}
	for i := range out {
		out[i].Kind = "immich"
	}
	return integrations.Result{Values: out, Warnings: warnings}, nil
}
