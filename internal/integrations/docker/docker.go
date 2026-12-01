// Package docker reads containers straight from a Docker Engine, through the
// mounted socket, a socket proxy or a TCP address, without Portainer.
package docker

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"syscall"
	"time"

	"github.com/XAER/orbitale/internal/integrations"
	"github.com/XAER/orbitale/internal/integrations/dockerapi"
)

// Type is the integration type id.
const Type = "docker"

const example = "unix:///var/run/docker.sock or http://docker-proxy:2375"

func init() {
	integrations.Register(Definition())
}

// Definition describes the settings shown in the wizard.
func Definition() integrations.Definition {
	fields := integrations.TLSFields("unix:///var/run/docker.sock")
	fields[0].Type = integrations.FieldString // also takes unix:// and tcp://
	fields = append(fields[:1], append([]integrations.Field{
		{Key: "container_stats", Type: integrations.FieldBool, Default: true},
	}, fields[1:]...)...)
	return integrations.Definition{
		Type:            Type,
		Name:            "Docker",
		Category:        integrations.CategoryVirtualization,
		Icon:            "docker",
		Fields:          fields,
		DefaultInterval: 30 * time.Second,
		New:             New,
	}
}

// Client polls one Docker Engine.
type Client struct {
	api      *integrations.API
	socket   string // set when reading a unix socket
	instance string
	stats    bool
	stat     dockerapi.Stats
}

// New validates settings and builds a client.
func New(instance string, s integrations.Settings) (integrations.Instance, error) {
	raw := strings.TrimSpace(s.String("url"))
	c := &Client{instance: instance, stats: s.Bool("container_stats", true)}
	switch {
	case raw == "":
		return nil, &integrations.FieldError{Field: "url", Reason: "required, e.g. " + example}
	case strings.HasPrefix(raw, "unix://") || strings.HasPrefix(raw, "/"):
		path := strings.TrimPrefix(raw, "unix://")
		if !strings.HasPrefix(path, "/") {
			return nil, &integrations.FieldError{Field: "url", Reason: "a socket path must be absolute, e.g. unix:///var/run/docker.sock"}
		}
		c.socket = path
		c.api = &integrations.API{
			Base:   &url.URL{Scheme: "http", Host: "docker"},
			Addr:   "docker:80",
			HTTP:   socketClient(path, 15*time.Second),
			Header: http.Header{},
		}
	default:
		// tcp:// is Docker's own spelling of a plain TCP address.
		if rest, ok := strings.CutPrefix(raw, "tcp://"); ok {
			raw = "http://" + rest
		}
		settings := integrations.Settings{}
		for k, v := range s {
			settings[k] = v
		}
		settings["url"] = raw
		api, err := integrations.NewAPI(settings, example, 15*time.Second)
		if err != nil {
			return nil, err
		}
		c.api = api
	}
	c.api.Header.Set("Accept", "application/json")
	return c, nil
}

func socketClient(path string, timeout time.Duration) *http.Client {
	d := &net.Dialer{Timeout: 5 * time.Second}
	tr := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return d.DialContext(ctx, "unix", path)
		},
		ResponseHeaderTimeout: timeout,
		MaxIdleConnsPerHost:   2,
		IdleConnTimeout:       90 * time.Second,
	}
	return &http.Client{Transport: tr, Timeout: timeout}
}

func (c *Client) get(ctx context.Context, path string, out any) error {
	err := c.api.GetJSON(ctx, path, out)
	if err == nil {
		return nil
	}
	if c.socket != "" {
		switch {
		case errors.Is(err, syscall.EACCES) || errors.Is(err, syscall.EPERM):
			return fmt.Errorf("no permission to read %s: Orbitale runs as user 65532, so add the socket's group to its container (group_add) or use a socket proxy", c.socket)
		case errors.Is(err, syscall.ENOENT):
			return fmt.Errorf("%s not found: mount it into Orbitale's container, e.g. -v /var/run/docker.sock:/var/run/docker.sock:ro", c.socket)
		case errors.Is(err, syscall.ECONNREFUSED):
			return fmt.Errorf("nothing answers on %s: is Docker running?", c.socket)
		}
	}
	var he *integrations.HTTPError
	if errors.As(err, &he) {
		switch he.Status {
		case http.StatusForbidden:
			return fmt.Errorf("access to %s is denied: if this is a socket proxy, allow CONTAINERS and INFO", he.Path)
		case http.StatusNotFound:
			return fmt.Errorf("%s not found: is this a Docker Engine address?", he.Path)
		}
		return fmt.Errorf("Docker returned %w", he)
	}
	return err
}

type info struct {
	Name              string `json:"Name"`
	ServerVersion     string `json:"ServerVersion"`
	Containers        int    `json:"Containers"`
	ContainersRunning int    `json:"ContainersRunning"`
}

// Test reads the engine's name, version and container counts.
func (c *Client) Test(ctx context.Context) (integrations.TestResult, error) {
	var in info
	if err := c.get(ctx, "/info", &in); err != nil {
		return integrations.TestResult{}, err
	}
	return integrations.TestResult{
		Summary: strings.TrimSpace(fmt.Sprintf("Docker %s on %s", in.ServerVersion, in.Name)),
		Counts:  map[string]int{"containers": in.Containers},
	}, nil
}

// Poll lists every container, with CPU and memory of the running ones.
func (c *Client) Poll(ctx context.Context) (integrations.Result, error) {
	var in info
	if err := c.get(ctx, "/info", &in); err != nil {
		return integrations.Result{}, err
	}
	var list []dockerapi.Container
	if err := c.get(ctx, "/containers/json?all=1", &list); err != nil {
		return integrations.Result{}, err
	}
	env := in.Name
	if env == "" {
		env = "docker"
	}
	out := make([]integrations.Container, 0, len(list))
	for _, d := range list {
		out = append(out, dockerapi.Convert(d, c.instance+"/"+dockerapi.ShortID(d.ID), env, Type, c.instance))
	}
	if c.stats {
		c.stat.Add(ctx, c.api.GetJSON, "local", out, list)
		c.stat.EndPoll()
	}
	dockerapi.Sort(out)
	return integrations.Result{Containers: out}, nil
}
