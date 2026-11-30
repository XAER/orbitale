// Package portainer reads Docker environments, stacks and containers from
// the Portainer API with an access token (My account → Access tokens).
package portainer

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/XAER/orbitale/internal/integrations"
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

	mu   sync.Mutex
	prev map[string]cpuCounter // container id -> last CPU counters
}

type cpuCounter struct{ total, system float64 }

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
	return &Client{api: api, instance: instance, stats: s.Bool("container_stats", true), prev: map[string]cpuCounter{}}, nil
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

type dockerContainer struct {
	ID     string            `json:"Id"`
	Names  []string          `json:"Names"`
	Image  string            `json:"Image"`
	State  string            `json:"State"`
	Status string            `json:"Status"`
	Create int64             `json:"Created"`
	Labels map[string]string `json:"Labels"`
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
	seen := map[string]bool{}
	for _, e := range eps {
		if !e.docker() {
			continue
		}
		if e.Status != 1 {
			res.Warnings = append(res.Warnings, fmt.Sprintf("environment %s is down", e.Name))
			continue
		}
		var list []dockerContainer
		if err := c.get(ctx, "/api/endpoints/"+strconv.Itoa(e.ID)+"/docker/containers/json?all=1", &list); err != nil {
			firstErr = cmpErr(firstErr, err)
			res.Warnings = append(res.Warnings, fmt.Sprintf("environment %s: %v", e.Name, err))
			continue
		}
		read++
		batch := make([]integrations.Container, 0, len(list))
		for _, d := range list {
			batch = append(batch, c.container(e, d))
		}
		if c.stats {
			c.addStats(ctx, e.ID, batch, list, seen)
		}
		res.Containers = append(res.Containers, batch...)
	}
	if read == 0 && firstErr != nil {
		return integrations.Result{}, fmt.Errorf("cannot read any environment: %w", firstErr)
	}
	c.mu.Lock()
	for id := range c.prev {
		if !seen[id] {
			delete(c.prev, id)
		}
	}
	c.mu.Unlock()
	sort.SliceStable(res.Containers, func(i, j int) bool {
		a, b := res.Containers[i], res.Containers[j]
		if a.Environment != b.Environment {
			return a.Environment < b.Environment
		}
		if a.Stack != b.Stack {
			return a.Stack < b.Stack
		}
		return a.Name < b.Name
	})
	return res, nil
}

func cmpErr(a, b error) error {
	if a != nil {
		return a
	}
	return b
}

func (c *Client) container(e endpoint, d dockerContainer) integrations.Container {
	name := d.ID
	if len(name) > 12 {
		name = name[:12]
	}
	if len(d.Names) > 0 {
		name = strings.TrimPrefix(d.Names[0], "/")
	}
	short := d.ID
	if len(short) > 12 {
		short = short[:12]
	}
	stack := d.Labels["com.docker.compose.project"]
	if stack == "" {
		stack = d.Labels["com.docker.stack.namespace"]
	}
	return integrations.Container{
		ID:          c.instance + "/" + strconv.Itoa(e.ID) + "/" + short,
		Name:        name,
		Image:       d.Image,
		State:       d.State,
		Status:      d.Status,
		Health:      health(d.Status),
		Stack:       stack,
		Environment: e.Name,
		Created:     d.Create,
		Source:      Type,
		Instance:    c.instance,
	}
}

// health reads "(healthy)", "(unhealthy)" or "(health: starting)" from the
// Docker status text.
func health(status string) string {
	switch {
	case strings.Contains(status, "(unhealthy)"):
		return "unhealthy"
	case strings.Contains(status, "(healthy)"):
		return "healthy"
	case strings.Contains(status, "health: starting"):
		return "starting"
	}
	return ""
}

type statsResp struct {
	CPU struct {
		Usage struct {
			Total float64 `json:"total_usage"`
		} `json:"cpu_usage"`
		System float64 `json:"system_cpu_usage"`
	} `json:"cpu_stats"`
	Memory struct {
		Usage float64            `json:"usage"`
		Limit float64            `json:"limit"`
		Stats map[string]float64 `json:"stats"`
	} `json:"memory_stats"`
}

// addStats reads CPU and memory of running containers, a few at a time.
// CPU is computed against the previous poll, so it appears from the second
// poll on. Failures only leave the numbers empty.
func (c *Client) addStats(ctx context.Context, envID int, batch []integrations.Container, list []dockerContainer, seen map[string]bool) {
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for i := range batch {
		if batch[i].State != "running" {
			continue
		}
		key := strconv.Itoa(envID) + "/" + list[i].ID
		seen[key] = true
		wg.Add(1)
		go func(i int, key string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			sctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			var st statsResp
			path := "/api/endpoints/" + strconv.Itoa(envID) + "/docker/containers/" + list[i].ID + "/stats?stream=false&one-shot=true"
			if err := c.api.GetJSON(sctx, path, &st); err != nil {
				return
			}
			if st.Memory.Limit > 0 {
				used := st.Memory.Usage
				// Page cache is reclaimable: subtract it like `docker stats`.
				if v, ok := st.Memory.Stats["inactive_file"]; ok && v < used {
					used -= v
				} else if v, ok := st.Memory.Stats["total_inactive_file"]; ok && v < used {
					used -= v
				}
				limit := st.Memory.Limit
				batch[i].MemUsedBytes, batch[i].MemLimitBytes = &used, &limit
			}
			c.mu.Lock()
			prev, ok := c.prev[key]
			c.prev[key] = cpuCounter{total: st.CPU.Usage.Total, system: st.CPU.System}
			c.mu.Unlock()
			dTotal, dSys := st.CPU.Usage.Total-prev.total, st.CPU.System-prev.system
			if ok && dSys > 0 && dTotal >= 0 {
				// Share of the whole host, so 100% means every core is busy.
				pct := dTotal / dSys * 100
				batch[i].CPUPercent = &pct
			}
		}(i, key)
	}
	wg.Wait()
}
