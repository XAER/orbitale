// Package dockerapi holds what every integration that talks the Docker Engine
// API shares, directly (docker) or through a proxy (portainer): the container
// list format, health parsing and CPU and memory from the stats endpoint.
package dockerapi

import (
	"context"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/XAER/orbitale/internal/integrations"
)

// Container is one entry of GET /containers/json.
type Container struct {
	ID     string            `json:"Id"`
	Names  []string          `json:"Names"`
	Image  string            `json:"Image"`
	State  string            `json:"State"`
	Status string            `json:"Status"`
	Create int64             `json:"Created"`
	Labels map[string]string `json:"Labels"`
}

// ShortID is the 12-character id that docker ps shows.
func ShortID(id string) string {
	if len(id) > 12 {
		return id[:12]
	}
	return id
}

// Convert maps a Docker container to Orbitale's. id must be unique across
// Orbitale, e.g. "<instance>/<environment>/<short id>".
func Convert(d Container, id, environment, source, instance string) integrations.Container {
	name := ShortID(d.ID)
	if len(d.Names) > 0 {
		name = strings.TrimPrefix(d.Names[0], "/")
	}
	stack := d.Labels["com.docker.compose.project"]
	if stack == "" {
		stack = d.Labels["com.docker.stack.namespace"]
	}
	return integrations.Container{
		ID:          id,
		Name:        name,
		Image:       d.Image,
		State:       d.State,
		Status:      d.Status,
		Health:      Health(d.Status),
		Stack:       stack,
		Environment: environment,
		Created:     d.Create,
		Source:      source,
		Instance:    instance,
	}
}

// Health reads "(healthy)", "(unhealthy)" or "(health: starting)" from the
// Docker status text.
func Health(status string) string {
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

type cpuCounter struct{ total, system float64 }

// Stats adds CPU and memory to running containers. CPU is computed against
// the previous poll, so it appears from the second poll on. The zero value
// is ready to use.
type Stats struct {
	mu   sync.Mutex
	prev map[string]cpuCounter
	seen map[string]bool
}

// GetJSON reads a Docker API path (relative to the engine, e.g.
// "/containers/<id>/stats?...") into out.
type GetJSON func(ctx context.Context, path string, out any) error

// Add reads stats of the running containers in batch (list holds the
// matching raw entries), a few at a time. keyPrefix separates environments
// that may share container ids. Failures only leave the numbers empty.
func (s *Stats) Add(ctx context.Context, get GetJSON, keyPrefix string, batch []integrations.Container, list []Container) {
	s.mu.Lock()
	if s.prev == nil {
		s.prev = map[string]cpuCounter{}
	}
	if s.seen == nil {
		s.seen = map[string]bool{}
	}
	s.mu.Unlock()
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for i := range batch {
		if batch[i].State != "running" {
			continue
		}
		key := keyPrefix + "/" + list[i].ID
		s.mu.Lock()
		s.seen[key] = true
		s.mu.Unlock()
		wg.Add(1)
		go func(i int, key string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			sctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			var st statsResp
			if err := get(sctx, "/containers/"+list[i].ID+"/stats?stream=false&one-shot=true", &st); err != nil {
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
			s.mu.Lock()
			prev, ok := s.prev[key]
			s.prev[key] = cpuCounter{total: st.CPU.Usage.Total, system: st.CPU.System}
			s.mu.Unlock()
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

// EndPoll forgets counters of containers not seen since the last EndPoll.
func (s *Stats) EndPoll() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id := range s.prev {
		if !s.seen[id] {
			delete(s.prev, id)
		}
	}
	s.seen = map[string]bool{}
}

// Sort orders containers by environment, stack and name.
func Sort(list []integrations.Container) {
	sort.SliceStable(list, func(i, j int) bool {
		a, b := list[i], list[j]
		if a.Environment != b.Environment {
			return a.Environment < b.Environment
		}
		if a.Stack != b.Stack {
			return a.Stack < b.Stack
		}
		return a.Name < b.Name
	})
}
