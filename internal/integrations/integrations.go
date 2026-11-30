// Package integrations defines how Orbitale talks to other services
// (Proxmox, Portainer, ...): each integration type describes its settings as
// a schema, can test a connection, and is polled on an interval by the
// Manager. Adding a type means writing one package that calls Register.
package integrations

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/XAER/orbitale/internal/metrics"
)

// FieldType tells the UI which input to render and the server how to treat
// the value.
type FieldType string

const (
	FieldString FieldType = "string"
	FieldURL    FieldType = "url"
	// FieldSecret values are encrypted at rest and never sent back to clients.
	FieldSecret FieldType = "secret"
	FieldBool   FieldType = "bool"
	// FieldHidden values are set by flows such as "trust this certificate",
	// not typed by the user.
	FieldHidden FieldType = "hidden"
)

// Field is one setting of an integration. Labels and help texts live in the
// UI translations under integrations.<type>.fields.<key>.
type Field struct {
	Key         string    `json:"key"`
	Type        FieldType `json:"type"`
	Required    bool      `json:"required,omitempty"`
	Default     any       `json:"default,omitempty"`
	Placeholder string    `json:"placeholder,omitempty"`
}

// Definition describes an integration type.
type Definition struct {
	Type string `json:"type"`
	// Name is the product name, not translated (e.g. "Proxmox VE").
	Name   string  `json:"name"`
	Fields []Field `json:"fields"`
	// DefaultInterval between polls.
	DefaultInterval time.Duration `json:"-"`
	// New builds an instance with the given id from validated settings.
	New func(id string, settings Settings) (Instance, error) `json:"-"`
}

// Settings are the values of an instance's fields after secrets are
// decrypted and ${env:} references expanded.
type Settings map[string]any

// String returns a string setting or "".
func (s Settings) String(key string) string {
	v, _ := s[key].(string)
	return v
}

// Bool returns a bool setting, or def when unset.
func (s Settings) Bool(key string, def bool) bool {
	if v, ok := s[key].(bool); ok {
		return v
	}
	return def
}

// Instance is a configured, running integration.
type Instance interface {
	// Test checks the connection and credentials and describes what it found.
	Test(ctx context.Context) (TestResult, error)
	// Poll fetches the current state.
	Poll(ctx context.Context) (Result, error)
}

// TestResult is shown in the setup wizard after a successful test.
type TestResult struct {
	// Summary is a short, untranslated description, e.g. "Proxmox VE 8.2.4".
	Summary string `json:"summary"`
	// Counts of what the integration will import, keyed by kind.
	Counts map[string]int `json:"counts,omitempty"`
}

// Result is what one poll produced.
type Result struct {
	// Hosts are machines that behave like agent hosts (e.g. Proxmox nodes).
	Hosts []HostBatch
	// Guests replaces the full list of guests reported by this instance.
	Guests []Guest
	// Samples are extra series, stored under their Host.
	Samples []HostSamples
	// Warnings are partial failures (e.g. one node unreadable) shown on the
	// instance's status without failing the whole poll.
	Warnings []string
}

// HostBatch is a host and its current samples.
type HostBatch struct {
	Name  string
	Batch metrics.Batch
}

// HostSamples are samples to store under a host without touching its info.
type HostSamples struct {
	Host    string
	Samples []metrics.Sample
}

// Guest is a VM or container that runs on a host.
type Guest struct {
	// ID is unique across Orbitale: "<instance>/<kind>/<native id>".
	ID       string `json:"id"`
	NativeID string `json:"nativeId"`
	Kind     string `json:"kind"` // "vm" or "lxc"
	Name     string `json:"name"`
	Node     string `json:"node"`
	Status   string `json:"status"` // "running", "stopped", "paused", ...
	Source   string `json:"source"` // integration type
	Instance string `json:"instance"`

	CPUs           float64  `json:"cpus"`
	CPUPercent     float64  `json:"cpuPercent"`
	MemUsedBytes   float64  `json:"memUsedBytes"`
	MemTotalBytes  float64  `json:"memTotalBytes"`
	DiskUsedBytes  float64  `json:"diskUsedBytes"`
	DiskTotalBytes float64  `json:"diskTotalBytes"`
	NetRxBitsSec   float64  `json:"netRxBitsPerSec"`
	NetTxBitsSec   float64  `json:"netTxBitsPerSec"`
	UptimeSeconds  float64  `json:"uptimeSeconds"`
	Tags           []string `json:"tags,omitempty"`
}

// ErrUntrustedCert is returned by Test when the server's certificate is not
// trusted; the UI offers to pin its fingerprint.
type ErrUntrustedCert struct {
	Fingerprint string // SHA-256 of the leaf certificate, hex with colons
	Subject     string
	Err         error
}

func (e *ErrUntrustedCert) Error() string {
	return fmt.Sprintf("certificate not trusted (%s): %v", e.Fingerprint, e.Err)
}

func (e *ErrUntrustedCert) Unwrap() error { return e.Err }

var (
	regMu    sync.RWMutex
	registry = map[string]Definition{}
)

// Register adds an integration type. It panics on duplicates, which is a
// programming error caught at startup.
func Register(d Definition) {
	regMu.Lock()
	defer regMu.Unlock()
	if _, ok := registry[d.Type]; ok {
		panic("integrations: duplicate type " + d.Type)
	}
	if d.DefaultInterval <= 0 {
		d.DefaultInterval = 10 * time.Second
	}
	registry[d.Type] = d
}

// Lookup returns the definition of a type.
func Lookup(typ string) (Definition, bool) {
	regMu.RLock()
	defer regMu.RUnlock()
	d, ok := registry[typ]
	return d, ok
}

// Definitions lists registered types sorted by name.
func Definitions() []Definition {
	regMu.RLock()
	defer regMu.RUnlock()
	out := make([]Definition, 0, len(registry))
	for _, d := range registry {
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Validate checks settings against a definition: required fields are
// present, types match, and unknown keys are rejected.
func (d Definition) Validate(s Settings) error {
	known := map[string]Field{}
	for _, f := range d.Fields {
		known[f.Key] = f
	}
	for k := range s {
		if _, ok := known[k]; !ok {
			return fmt.Errorf("unknown setting %q", k)
		}
	}
	for _, f := range d.Fields {
		v, ok := s[f.Key]
		if !ok || v == nil || v == "" {
			if f.Required {
				return &FieldError{Field: f.Key, Reason: "required"}
			}
			continue
		}
		switch f.Type {
		case FieldBool:
			if _, ok := v.(bool); !ok {
				return &FieldError{Field: f.Key, Reason: "must be true or false"}
			}
		default:
			if _, ok := v.(string); !ok {
				return &FieldError{Field: f.Key, Reason: "must be text"}
			}
		}
	}
	return nil
}

// FieldError points the UI at the field to fix.
type FieldError struct {
	Field  string `json:"field"`
	Reason string `json:"reason"`
}

func (e *FieldError) Error() string { return e.Field + ": " + e.Reason }

// AsFieldError unwraps a FieldError.
func AsFieldError(err error) (*FieldError, bool) {
	var fe *FieldError
	ok := errors.As(err, &fe)
	return fe, ok
}
