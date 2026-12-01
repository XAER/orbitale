// Package forgejo reads a Forgejo or Gitea instance with an access token:
// open pull requests and issues, unread notifications, and the latest
// Actions run of chosen repositories, as values for the widgets.
package forgejo

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/XAER/orbitale/internal/integrations"
)

// Type is the integration type id.
const Type = "forgejo"

const example = "https://git.example.lan"

// maxRepos caps the repositories whose Actions runs are read each poll.
const maxRepos = 20

func init() {
	integrations.Register(Definition())
}

// Definition describes the settings shown in the wizard.
func Definition() integrations.Definition {
	fields := integrations.TLSFields(example)
	fields = append(fields[:1], append([]integrations.Field{
		{Key: "token", Type: integrations.FieldSecret, Required: true},
		{Key: "repos", Type: integrations.FieldText, Placeholder: "xaer/orbitale\nxaer/vinyltour"},
	}, fields[1:]...)...)
	return integrations.Definition{
		Type:            Type,
		Name:            "Forgejo / Gitea",
		Category:        integrations.CategoryMonitoring,
		Icon:            "forgejo",
		Fields:          fields,
		DefaultInterval: 60 * time.Second,
		New:             New,
	}
}

// Client polls one Forgejo or Gitea.
type Client struct {
	api   *integrations.API
	repos []string
}

// New validates settings and builds a client.
func New(_ string, s integrations.Settings) (integrations.Instance, error) {
	api, err := integrations.NewAPI(s, example, 15*time.Second)
	if err != nil {
		return nil, err
	}
	api.Base.Path = strings.TrimSuffix(api.Base.Path, "/api/v1")
	token := strings.TrimSpace(s.String("token"))
	if token == "" {
		return nil, &integrations.FieldError{Field: "token", Reason: "required"}
	}
	repos, err := ParseRepos(s.String("repos"))
	if err != nil {
		return nil, err
	}
	api.Header.Set("Authorization", "token "+token)
	api.Header.Set("Accept", "application/json")
	return &Client{api: api, repos: repos}, nil
}

// ParseRepos reads owner/name per line (commas work too); full URLs are
// accepted and trimmed to owner/name.
func ParseRepos(raw string) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	for _, line := range strings.FieldsFunc(raw, func(r rune) bool { return r == '\n' || r == ',' || r == '\r' }) {
		r := strings.TrimSpace(line)
		if r == "" || strings.HasPrefix(r, "#") {
			continue
		}
		if u, err := url.Parse(r); err == nil && u.Host != "" {
			r = strings.Trim(u.Path, "/")
		}
		r = strings.TrimSuffix(r, ".git")
		parts := strings.Split(r, "/")
		if len(parts) != 2 || parts[0] == "" || parts[1] == "" || strings.ContainsAny(r, " ?#") {
			return nil, &integrations.FieldError{Field: "repos", Reason: fmt.Sprintf("%q is not owner/name, e.g. xaer/orbitale", strings.TrimSpace(line))}
		}
		if !seen[strings.ToLower(r)] {
			seen[strings.ToLower(r)] = true
			out = append(out, r)
		}
	}
	if len(out) > maxRepos {
		return nil, &integrations.FieldError{Field: "repos", Reason: fmt.Sprintf("at most %d repositories", maxRepos)}
	}
	return out, nil
}

func (c *Client) get(ctx context.Context, p string, out any) error {
	err := c.api.GetJSON(ctx, p, out)
	var he *integrations.HTTPError
	if errors.As(err, &he) {
		switch he.Status {
		case http.StatusUnauthorized, http.StatusForbidden:
			return &integrations.FieldError{Field: "token", Reason: "the server refused the token (it needs read access to repositories, issues and notifications)"}
		case http.StatusNotFound:
			return fmt.Errorf("%s not found: is this the Forgejo or Gitea address?", he.Path)
		}
		return fmt.Errorf("the server returned %w", he)
	}
	return err
}

type version struct {
	Version string `json:"version"`
}

type user struct {
	Login string `json:"login"`
}

type issue struct {
	ID int64 `json:"id"`
}

type newCount struct {
	New int `json:"new"`
}

// run is an Actions run as /actions/tasks lists it (Gitea 1.22+, Forgejo
// 9+).
type run struct {
	Name         string    `json:"name"`
	DisplayTitle string    `json:"display_title"`
	Status       string    `json:"status"` // success, failure, running, waiting, cancelled, skipped...
	HeadBranch   string    `json:"head_branch"`
	UpdatedAt    time.Time `json:"updated_at"`
	RunStartedAt time.Time `json:"run_started_at"`
}

type runs struct {
	WorkflowRuns []run `json:"workflow_runs"`
}

// Test checks the token and names the user.
func (c *Client) Test(ctx context.Context) (integrations.TestResult, error) {
	var v version
	if err := c.get(ctx, "/api/v1/version", &v); err != nil {
		return integrations.TestResult{}, err
	}
	var u user
	if err := c.get(ctx, "/api/v1/user", &u); err != nil {
		return integrations.TestResult{}, err
	}
	res, err := c.Poll(ctx)
	if err != nil {
		return integrations.TestResult{}, err
	}
	summary := product(v.Version) + " " + v.Version + " as " + u.Login
	if len(res.Warnings) > 0 {
		summary += " (" + strings.Join(res.Warnings, "; ") + ")"
	}
	return integrations.TestResult{Summary: summary, Counts: map[string]int{"values": len(res.Values)}}, nil
}

// product tells Forgejo from Gitea by the version string Forgejo reports
// (e.g. "9.0.1+gitea-1.22.0").
func product(v string) string {
	if strings.Contains(v, "+gitea") || strings.Contains(strings.ToLower(v), "forgejo") {
		return "Forgejo"
	}
	return "Gitea"
}

// Poll reads counters and the latest run of each listed repository.
func (c *Client) Poll(ctx context.Context) (integrations.Result, error) {
	var out []integrations.Value
	var warnings []string
	count := func(key, label, p string) error {
		var list []issue
		if err := c.get(ctx, p, &list); err != nil {
			return err
		}
		n := float64(len(list))
		v := integrations.Value{Key: key, Label: label, Value: strconv.Itoa(len(list)), Number: &n, Kind: "forgejo"}
		if len(list) >= 50 {
			v.Value = "50+"
		}
		out = append(out, v)
		return nil
	}
	if err := count("pulls.open", "Open pull requests", "/api/v1/repos/issues/search?state=open&type=pulls&limit=50"); err != nil {
		return integrations.Result{}, err
	}
	if err := count("issues.open", "Open issues", "/api/v1/repos/issues/search?state=open&type=issues&limit=50"); err != nil {
		return integrations.Result{}, err
	}
	var nc newCount
	if err := c.get(ctx, "/api/v1/notifications/new", &nc); err == nil {
		n := float64(nc.New)
		out = append(out, integrations.Value{Key: "notifications.new", Label: "Unread notifications", Value: strconv.Itoa(nc.New), Number: &n, Kind: "forgejo"})
	} else {
		warnings = append(warnings, "notifications: "+err.Error())
	}
	failing := 0
	for _, repo := range c.repos {
		var r runs
		err := c.get(ctx, "/api/v1/repos/"+repo+"/actions/tasks?limit=1", &r)
		if err != nil {
			var fe *integrations.FieldError
			if errors.As(err, &fe) {
				return integrations.Result{}, err
			}
			warnings = append(warnings, repo+": "+err.Error()+" (Actions runs need Gitea 1.22+ or Forgejo 9+)")
			out = append(out, integrations.Value{Key: "actions." + repo, Label: repo + " · last run", State: "unavailable", Kind: "forgejo", DeviceClass: "problem"})
			continue
		}
		v := integrations.Value{Key: "actions." + repo, Label: repo + " · last run", Kind: "forgejo", DeviceClass: "problem"}
		if len(r.WorkflowRuns) == 0 {
			v.Value = "no runs"
			out = append(out, v)
			continue
		}
		last := r.WorkflowRuns[0]
		v.Value = last.Status
		switch last.Status {
		case "success":
			v.State = "off"
		case "failure", "cancelled":
			v.State = "on"
			failing++
		}
		if t := last.UpdatedAt; !t.IsZero() {
			v.Changed = t.Unix()
			out = append(out, v, integrations.Value{Key: "actions." + repo + ":time", Label: repo + " · last run at", Value: t.UTC().Format(time.RFC3339), Kind: "forgejo"})
			continue
		}
		out = append(out, v)
	}
	if len(c.repos) > 0 {
		n := float64(failing)
		v := integrations.Value{Key: "actions.failing", Label: "Repositories with a failed run", Value: strconv.Itoa(failing), Number: &n, Kind: "forgejo"}
		out = append(out, v)
	}
	return integrations.Result{Values: out, Warnings: warnings}, nil
}
