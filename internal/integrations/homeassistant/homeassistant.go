// Package homeassistant reads chosen entities from Home Assistant through its
// REST API with a long-lived access token, for the value widgets.
package homeassistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/XAER/orbitale/internal/integrations"
)

// Type is the integration type id.
const Type = "homeassistant"

// MaxEntities caps what one instance reports, so a broad pattern such as
// sensor.* cannot flood the dashboard.
const MaxEntities = 60

// MaxAttributes caps the attribute values read on top of the entities.
const MaxAttributes = 120

func init() {
	integrations.Register(Definition())
}

// Definition describes the settings shown in the wizard.
func Definition() integrations.Definition {
	fields := integrations.TLSFields("http://homeassistant.local:8123")
	fields = append(fields[:1], append([]integrations.Field{
		{Key: "token", Type: integrations.FieldSecret, Required: true},
		{Key: "entities", Type: integrations.FieldText, Required: true, Placeholder: "sensor.living_room_temperature\nbinary_sensor.front_door\nsensor.*_power"},
	}, fields[1:]...)...)
	return integrations.Definition{
		Type:            Type,
		Name:            "Home Assistant",
		Category:        integrations.CategoryHome,
		Icon:            "home-assistant",
		Fields:          fields,
		DefaultInterval: 15 * time.Second,
		New:             New,
	}
}

// Client polls one Home Assistant instance.
type Client struct {
	api      *integrations.API
	patterns []Pattern
}

// Pattern is one line of the entity list: an id or glob, and optionally
// the attributes to read as values of their own ("*" for all of them).
type Pattern struct {
	Glob  string
	Attrs []string
}

// New validates settings and builds a client.
func New(_ string, s integrations.Settings) (integrations.Instance, error) {
	api, err := integrations.NewAPI(s, "http://homeassistant.local:8123", 15*time.Second)
	if err != nil {
		return nil, err
	}
	token := strings.TrimSpace(s.String("token"))
	if token == "" {
		return nil, &integrations.FieldError{Field: "token", Reason: "required"}
	}
	patterns, err := ParsePatterns(s.String("entities"))
	if err != nil {
		return nil, err
	}
	api.Header.Set("Authorization", "Bearer "+token)
	api.Header.Set("Accept", "application/json")
	return &Client{api: api, patterns: patterns}, nil
}

// ParsePatterns reads one entity id or pattern per line (commas work too).
// Patterns use * and ? as in shell globs, e.g. sensor.*_temperature. After a
// colon come attributes to read too, separated by commas:
// event.pet_feeder: Feed number, event_type; "*" reads every attribute.
func ParsePatterns(raw string) ([]Pattern, error) {
	var out []Pattern
	seen := map[string]int{}
	for _, line := range strings.Split(strings.ReplaceAll(raw, "\r", ""), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		var globs []string
		var attrs []string
		if g, a, ok := strings.Cut(line, ":"); ok {
			globs = []string{g}
			for _, x := range strings.Split(a, ",") {
				if x = normAttr(x); x != "" {
					attrs = append(attrs, x)
				}
			}
			if len(attrs) == 0 {
				return nil, &integrations.FieldError{Field: "entities", Reason: fmt.Sprintf("%q: name the attributes after the colon, e.g. event.pet_feeder: feed_number", line)}
			}
		} else {
			globs = strings.Split(line, ",")
		}
		for _, g := range globs {
			p := strings.ToLower(strings.TrimSpace(g))
			if p == "" {
				continue
			}
			if _, err := path.Match(p, ""); err != nil || strings.ContainsAny(p, " /") || !strings.Contains(p, ".") && p != "*" {
				return nil, &integrations.FieldError{Field: "entities", Reason: fmt.Sprintf("%q is not an entity id like sensor.kitchen_temperature", strings.TrimSpace(g))}
			}
			if i, ok := seen[p]; ok {
				out[i].Attrs = append(out[i].Attrs, attrs...)
				continue
			}
			seen[p] = len(out)
			out = append(out, Pattern{Glob: p, Attrs: attrs})
		}
	}
	if len(out) == 0 {
		return nil, &integrations.FieldError{Field: "entities", Reason: "list at least one entity"}
	}
	if len(out) > 100 {
		return nil, &integrations.FieldError{Field: "entities", Reason: "at most 100 lines"}
	}
	return out, nil
}

// normAttr compares attribute names the way people write them: "Feed
// number" in the UI is feed_number in the API.
func normAttr(s string) string {
	return strings.ReplaceAll(strings.ToLower(strings.TrimSpace(s)), " ", "_")
}

func (c *Client) get(ctx context.Context, p string, out any) error {
	err := c.api.GetJSON(ctx, p, out)
	var he *integrations.HTTPError
	if errors.As(err, &he) {
		switch he.Status {
		case http.StatusUnauthorized, http.StatusForbidden:
			return &integrations.FieldError{Field: "token", Reason: "Home Assistant rejected the token"}
		case http.StatusNotFound:
			return fmt.Errorf("%s not found: is this the Home Assistant address?", he.Path)
		}
		return fmt.Errorf("Home Assistant returned %w", he)
	}
	return err
}

type config struct {
	LocationName string `json:"location_name"`
	Version      string `json:"version"`
}

type state struct {
	EntityID    string         `json:"entity_id"`
	State       string         `json:"state"`
	Attributes  map[string]any `json:"attributes"`
	LastChanged time.Time      `json:"last_changed"`
}

// Test checks the token and that the entity list matches something.
func (c *Client) Test(ctx context.Context) (integrations.TestResult, error) {
	var cfg config
	if err := c.get(ctx, "/api/config", &cfg); err != nil {
		return integrations.TestResult{}, err
	}
	var states []state
	if err := c.get(ctx, "/api/states", &states); err != nil {
		return integrations.TestResult{}, err
	}
	vals, missing := c.pick(states)
	if len(vals) == 0 {
		return integrations.TestResult{}, &integrations.FieldError{Field: "entities", Reason: fmt.Sprintf("no entity matches (Home Assistant has %d); check the ids under Settings → Entities", len(states))}
	}
	summary := "Home Assistant " + cfg.Version
	if cfg.LocationName != "" {
		summary += " on " + cfg.LocationName
	}
	res := integrations.TestResult{Summary: summary, Counts: map[string]int{"entities": len(vals)}}
	if len(missing) > 0 {
		res.Summary += " (not found: " + strings.Join(missing, ", ") + ")"
	}
	return res, nil
}

// Poll reads every state once and keeps the listed entities.
func (c *Client) Poll(ctx context.Context) (integrations.Result, error) {
	var states []state
	if err := c.get(ctx, "/api/states", &states); err != nil {
		return integrations.Result{}, err
	}
	vals, missing := c.pick(states)
	res := integrations.Result{Values: vals}
	if len(missing) > 0 {
		res.Warnings = []string{"not found in Home Assistant: " + strings.Join(missing, ", ")}
	}
	return res, nil
}

// pick keeps the states matching the patterns, in the order of the list,
// with the attributes asked for, and names the exact ids that matched
// nothing.
func (c *Client) pick(states []state) ([]integrations.Value, []string) {
	sort.Slice(states, func(i, j int) bool { return states[i].EntityID < states[j].EntityID })
	out := []integrations.Value{}
	taken := map[string]bool{}
	entities, attrs := 0, 0
	var missing []string
	for _, p := range c.patterns {
		found := false
		for _, s := range states {
			id := strings.ToLower(s.EntityID)
			if ok, _ := path.Match(p.Glob, id); !ok {
				continue
			}
			found = true
			if !taken[id] && entities < MaxEntities {
				taken[id] = true
				entities++
				out = append(out, toValue(s))
			}
			if !taken[id] {
				continue
			}
			for _, a := range attrValues(s, p.Attrs) {
				if taken[a.Key] || attrs >= MaxAttributes {
					continue
				}
				taken[a.Key] = true
				attrs++
				out = append(out, a)
			}
		}
		if !found && !strings.ContainsAny(p.Glob, "*?[") {
			missing = append(missing, p.Glob)
		}
	}
	return out, missing
}

// skipAttrs are attributes that only describe how to draw the entity.
var skipAttrs = map[string]bool{"friendly_name": true, "icon": true, "entity_picture": true, "supported_features": true, "unit_of_measurement": true, "device_class": true,
	"state_class": true, "attribution": true, "event_types": true, "options": true, "supported_color_modes": true, "color_mode": true, "editable": true, "restored": true}

// attrValues turns the chosen attributes of a state into values keyed
// entity_id:attribute, labelled "Entity · Attribute".
func attrValues(s state, want []string) []integrations.Value {
	if len(want) == 0 {
		return nil
	}
	all := false
	wanted := map[string]bool{}
	for _, w := range want {
		all = all || w == "*"
		wanted[w] = true
	}
	keys := make([]string, 0, len(s.Attributes))
	for k := range s.Attributes {
		if all && !skipAttrs[k] || wanted[normAttr(k)] {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	name, _ := s.Attributes["friendly_name"].(string)
	if name == "" {
		name = s.EntityID
	}
	domain, _, _ := strings.Cut(s.EntityID, ".")
	out := make([]integrations.Value, 0, len(keys))
	for _, k := range keys {
		pretty := strings.ReplaceAll(k, "_", " ")
		if pretty != "" {
			pretty = strings.ToUpper(pretty[:1]) + pretty[1:]
		}
		v := integrations.Value{Key: s.EntityID + ":" + k, Label: name + " · " + pretty, Kind: domain}
		switch x := s.Attributes[k].(type) {
		case float64:
			v.Number = &x
			v.Value = strconv.FormatFloat(x, 'f', -1, 64)
		case string:
			v.Value = x
		case bool:
			v.Value = strconv.FormatBool(x)
			v.State = map[bool]string{true: "on", false: "off"}[x]
		case nil:
			v.State = "unavailable"
		default:
			raw, _ := json.Marshal(x)
			v.Value = string(raw)
			if len(v.Value) > 120 {
				v.Value = v.Value[:117] + "..."
			}
		}
		out = append(out, v)
	}
	return out
}

// onOff are domains whose state is a switch-like on/off.
var onOff = map[string]bool{"binary_sensor": true, "switch": true, "light": true, "input_boolean": true, "fan": true, "automation": true, "siren": true, "remote": true}

func toValue(s state) integrations.Value {
	domain, _, _ := strings.Cut(s.EntityID, ".")
	str := func(k string) string {
		if v, ok := s.Attributes[k].(string); ok {
			return v
		}
		return ""
	}
	v := integrations.Value{
		Key:         s.EntityID,
		Label:       str("friendly_name"),
		Value:       s.State,
		Unit:        str("unit_of_measurement"),
		Kind:        domain,
		DeviceClass: str("device_class"),
	}
	if v.Label == "" {
		v.Label = s.EntityID
	}
	if !s.LastChanged.IsZero() {
		v.Changed = s.LastChanged.Unix()
	}
	switch {
	case s.State == "unavailable" || s.State == "unknown":
		v.State = "unavailable"
	case onOff[domain] && (s.State == "on" || s.State == "off"):
		v.State = s.State
	case domain == "lock":
		v.State = map[string]string{"locked": "off", "unlocked": "on"}[s.State]
	case domain == "cover":
		v.State = map[string]string{"closed": "off", "open": "on", "opening": "on", "closing": "on"}[s.State]
	}
	if domain == "climate" || domain == "water_heater" {
		// The state is the mode (heat, off...); the useful number is the
		// current temperature.
		if t, ok := s.Attributes["current_temperature"].(float64); ok {
			v.Number = &t
			v.Value = strconv.FormatFloat(t, 'f', -1, 64)
			v.Unit = "°"
			v.State = map[bool]string{true: "off", false: "on"}[s.State == "off"]
		}
		return v
	}
	if v.State == "" {
		if f, err := strconv.ParseFloat(s.State, 64); err == nil {
			v.Number = &f
		}
	}
	return v
}
