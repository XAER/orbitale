// Package portainer reads Docker environments, stacks and containers from
// the Portainer API with an access token (My account → Access tokens).
package portainer

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/XAER/orbitale/internal/integrations"
	"github.com/XAER/orbitale/internal/integrations/dockerapi"
)

// Type is the integration type id.
const Type = "portainer"

func init() {
	integrations.Register(Definition())
}

// Definition describes the settings shown in the wizard.
func Definition() integrations.Definition {
	fields := integrations.TLSFields("https://192.168.1.67:9443")
	fields = append(fields[:1], append([]integrations.Field{
		{Key: "api_key", Type: integrations.FieldSecret, Required: true, Placeholder: "ptr_xxxxxxxxxxxxxxxx"},
		{Key: "container_stats", Type: integrations.FieldBool, Default: true},
	}, fields[1:]...)...)
	return integrations.Definition{
		Type:            Type,
		Name:            "Portainer",
		Category:        integrations.CategoryVirtualization,
		Icon:            "portainer",
		Fields:          fields,
		DefaultInterval: 30 * time.Second,
		New:             New,
	}
}

// Client polls one Portainer server.
type Client struct {
	api      *integrations.API
	instance string
	stats    bool

	stat dockerapi.Stats
}

// New validates settings and builds a client.
func New(instance string, s integrations.Settings) (integrations.Instance, error) {
	api, err := integrations.NewAPI(s, "https://192.168.1.67:9443", 15*time.Second)
	if err != nil {
		return nil, err
	}
	key := strings.TrimSpace(s.String("api_key"))
	if key == "" {
		return nil, &integrations.FieldError{Field: "api_key", Reason: "required"}
	}
	api.Header.Set("X-API-Key", key)
	api.Header.Set("Accept", "application/json")
	return &Client{api: api, instance: instance, stats: s.Bool("container_stats", true)}, nil
}

func (c *Client) get(ctx context.Context, path string, out any) error {
	err := c.api.GetJSON(ctx, path, out)
	var he *integrations.HTTPError
	if errors.As(err, &he) {
		switch he.Status {
		case http.StatusUnauthorized:
			return errors.New("Portainer rejected the access token: create one in My account → Access tokens")
		case http.StatusForbidden:
			return fmt.Errorf("the token's user cannot read %s: use a token of an administrator or of a user with access to the environments", he.Path)
		case http.StatusNotFound:
			return fmt.Errorf("%s not found: is this the Portainer URL?", he.Path)
		}
		return fmt.Errorf("Portainer returned %w", he)
	}
	return err
}

type endpoint struct {
	ID        int        `json:"Id"`
	Name      string     `json:"Name"`
	Type      int        `json:"Type"`
	Status    int        `json:"Status"`
	Snapshots []snapshot `json:"Snapshots"`
}

type snapshot struct {
	DockerVersion         string `json:"DockerVersion"`
	RunningContainerCount int    `json:"RunningContainerCount"`
	StoppedContainerCount int    `json:"StoppedContainerCount"`
	StackCount            int    `json:"StackCount"`
}

// docker reports whether the environment talks the Docker API (local
// socket, agent or edge agent), not Kubernetes or Azure.
func (e endpoint) docker() bool { return e.Type == 1 || e.Type == 2 || e.Type == 4 }

func (c *Client) endpoints(ctx context.Context) ([]endpoint, error) {
	var eps []endpoint
	if err := c.get(ctx, "/api/endpoints", &eps); err != nil {
		return nil, err
	}
	return eps, nil
}

// Test checks the token and counts environments and containers.
func (c *Client) Test(ctx context.Context) (integrations.TestResult, error) {
	var st struct {
		Version string `json:"Version"`
	}
	if err := c.get(ctx, "/api/system/status", &st); err != nil {
		return integrations.TestResult{}, err
	}
	eps, err := c.endpoints(ctx)
	if err != nil {
		return integrations.TestResult{}, err
	}
	envs, containers := 0, 0
	for _, e := range eps {
		if !e.docker() {
			continue
		}
		envs++
		if len(e.Snapshots) > 0 {
			containers += e.Snapshots[0].RunningContainerCount + e.Snapshots[0].StoppedContainerCount
		}
	}
	return integrations.TestResult{
		Summary: strings.TrimSpace("Portainer " + st.Version),
		Counts:  map[string]int{"environments": envs, "containers": containers},
	}, nil
}

// Poll lists the containers of every Docker environment that is up.
func (c *Client) Poll(ctx context.Context) (integrations.Result, error) {
	eps, err := c.endpoints(ctx)
	if err != nil {
		return integrations.Result{}, err
	}
	res := integrations.Result{Containers: []integrations.Container{}}
	read := 0
	var firstErr error
	for _, e := range eps {
		if !e.docker() {
			continue
		}
		if e.Status != 1 {
			res.Warnings = append(res.Warnings, fmt.Sprintf("environment %s is down", e.Name))
			continue
		}
		var list []dockerapi.Container
		if err := c.get(ctx, "/api/endpoints/"+strconv.Itoa(e.ID)+"/docker/containers/json?all=1", &list); err != nil {
			firstErr = cmpErr(firstErr, err)
			res.Warnings = append(res.Warnings, fmt.Sprintf("environment %s: %v", e.Name, err))
			continue
		}
		read++
		batch := make([]integrations.Container, 0, len(list))
		for _, d := range list {
			batch = append(batch, dockerapi.Convert(d, c.instance+"/"+strconv.Itoa(e.ID)+"/"+dockerapi.ShortID(d.ID), e.Name, Type, c.instance))
		}
		if c.stats {
			prefix := "/api/endpoints/" + strconv.Itoa(e.ID) + "/docker"
			get := func(ctx context.Context, path string, out any) error { return c.api.GetJSON(ctx, prefix+path, out) }
			c.stat.Add(ctx, get, strconv.Itoa(e.ID), batch, list)
		}
		res.Containers = append(res.Containers, batch...)
	}
	if read == 0 && firstErr != nil {
		return integrations.Result{}, fmt.Errorf("cannot read any environment: %w", firstErr)
	}
	c.stat.EndPoll()
	dockerapi.Sort(res.Containers)
	return res, nil
}

func cmpErr(a, b error) error {
	if a != nil {
		return a
	}
	return b
}
