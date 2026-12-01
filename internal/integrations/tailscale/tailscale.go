// Package tailscale reads the devices of a tailnet through the Tailscale
// API: who is online, when each device was last seen, keys about to
// expire and pending client updates, as values for the widgets.
package tailscale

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
const Type = "tailscale"

// DefaultURL is the Tailscale API.
const DefaultURL = "https://api.tailscale.com"

// maxDevices caps the per-device values.
const maxDevices = 60

// expiringWithin flags keys that expire sooner than this.
const expiringWithin = 14 * 24 * time.Hour

func init() {
	integrations.Register(Definition())
}

// Definition describes the settings shown in the wizard.
func Definition() integrations.Definition {
	return integrations.Definition{
		Type:     Type,
		Name:     "Tailscale",
		Category: integrations.CategoryNetwork,
		Icon:     "tailscale",
		Fields: []integrations.Field{
			{Key: "api_key", Type: integrations.FieldSecret, Required: true, Placeholder: "tskey-api-…"},
			{Key: "tailnet", Type: integrations.FieldString, Default: "-", Placeholder: "-"},
			// url points at another API address, for tests and mirrors; the
			// wizard does not show it.
			{Key: "url", Type: integrations.FieldHidden},
		},
		DefaultInterval: 60 * time.Second,
		New:             New,
	}
}

// Client polls one tailnet.
type Client struct {
	api     *integrations.API
	tailnet string
	now     func() time.Time
}

// New validates settings and builds a client. The API address is
// api.tailscale.com unless the hidden "url" setting says otherwise.
func New(_ string, s integrations.Settings) (integrations.Instance, error) {
	cfg := integrations.Settings{"url": DefaultURL}
	if u := s.String("url"); u != "" {
		cfg["url"] = u
	}
	api, err := integrations.NewAPI(cfg, DefaultURL, 15*time.Second)
	if err != nil {
		return nil, err
	}
	key := strings.TrimSpace(s.String("api_key"))
	if key == "" {
		return nil, &integrations.FieldError{Field: "api_key", Reason: "required"}
	}
	tailnet := strings.TrimSpace(s.String("tailnet"))
	if tailnet == "" {
		tailnet = "-"
	}
	api.Header.Set("Authorization", "Bearer "+key)
	return &Client{api: api, tailnet: tailnet, now: time.Now}, nil
}

type device struct {
	Name               string    `json:"name"`
	Hostname           string    `json:"hostname"`
	OS                 string    `json:"os"`
	LastSeen           time.Time `json:"lastSeen"`
	Expires            time.Time `json:"expires"`
	KeyExpiryDisabled  bool      `json:"keyExpiryDisabled"`
	UpdateAvailable    bool      `json:"updateAvailable"`
	ConnectedToControl *bool     `json:"connectedToControl"`
	User               string    `json:"user"`
	Addresses          []string  `json:"addresses"`
	Tags               []string  `json:"tags"`
	ClientVersion      string    `json:"clientVersion"`
}

type devices struct {
	Devices []device `json:"devices"`
}

func (c *Client) list(ctx context.Context) ([]device, error) {
	var d devices
	err := c.api.GetJSON(ctx, "/api/v2/tailnet/"+url.PathEscape(c.tailnet)+"/devices", &d)
	var he *integrations.HTTPError
	if errors.As(err, &he) {
		switch he.Status {
		case http.StatusUnauthorized:
			return nil, &integrations.FieldError{Field: "api_key", Reason: "Tailscale refused the API key (expired or revoked?)"}
		case http.StatusForbidden:
			return nil, &integrations.FieldError{Field: "api_key", Reason: "the key cannot read devices: use an API access token, or an OAuth client with the devices:core:read scope"}
		case http.StatusNotFound:
			return nil, &integrations.FieldError{Field: "tailnet", Reason: "tailnet not found: leave - for the key's own tailnet"}
		}
		return nil, fmt.Errorf("Tailscale returned %w", he)
	}
	return d.Devices, err
}

// Test lists the devices.
func (c *Client) Test(ctx context.Context) (integrations.TestResult, error) {
	list, err := c.list(ctx)
	if err != nil {
		return integrations.TestResult{}, err
	}
	res := c.values(list)
	online := 0
	for _, d := range list {
		if c.online(d) {
			online++
		}
	}
	return integrations.TestResult{Summary: fmt.Sprintf("Tailscale, %d of %d devices online", online, len(list)), Counts: map[string]int{"values": len(res)}}, nil
}

// Poll lists the devices.
func (c *Client) Poll(ctx context.Context) (integrations.Result, error) {
	list, err := c.list(ctx)
	if err != nil {
		return integrations.Result{}, err
	}
	return integrations.Result{Values: c.values(list), Tailnet: c.devices(list)}, nil
}

// devices lists every device for the Network page, online ones first.
func (c *Client) devices(list []device) *integrations.Tailnet {
	out := make([]integrations.TailnetDevice, 0, len(list))
	for _, d := range list {
		td := integrations.TailnetDevice{
			Name:            short(d),
			FQDN:            strings.TrimSuffix(d.Name, "."),
			OS:              d.OS,
			User:            d.User,
			Addresses:       d.Addresses,
			Tags:            d.Tags,
			Online:          c.online(d),
			ClientVersion:   d.ClientVersion,
			UpdateAvailable: d.UpdateAvailable,
		}
		if !d.LastSeen.IsZero() {
			td.LastSeen = d.LastSeen.Unix()
		}
		if !d.KeyExpiryDisabled && !d.Expires.IsZero() {
			td.KeyExpires = d.Expires.Unix()
		}
		out = append(out, td)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Online != out[j].Online {
			return out[i].Online
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return &integrations.Tailnet{Source: Type, Devices: out}
}

// online uses connectedToControl when the API sends it, else a recent
// lastSeen.
func (c *Client) online(d device) bool {
	if d.ConnectedToControl != nil {
		return *d.ConnectedToControl
	}
	return !d.LastSeen.IsZero() && c.now().Sub(d.LastSeen) < 5*time.Minute
}

func short(d device) string {
	if d.Hostname != "" {
		return d.Hostname
	}
	name, _, _ := strings.Cut(d.Name, ".")
	return name
}

func (c *Client) values(list []device) []integrations.Value {
	sort.Slice(list, func(i, j int) bool { return strings.ToLower(short(list[i])) < strings.ToLower(short(list[j])) })
	now := c.now()
	online, expiring, updates := 0, 0, 0
	var names []string
	for _, d := range list {
		if c.online(d) {
			online++
		}
		if !d.KeyExpiryDisabled && !d.Expires.IsZero() && d.Expires.Sub(now) < expiringWithin {
			expiring++
			names = append(names, short(d))
		}
		if d.UpdateAvailable {
			updates++
		}
	}
	out := []integrations.Value{
		integrations.CountValue("devices.online", "Devices online", online),
		integrations.CountValue("devices.total", "Devices", len(list)),
		integrations.CountValue("keys.expiring", "Keys expiring in 14 days", expiring),
		integrations.CountValue("updates.available", "Client updates available", updates),
	}
	if len(names) > 0 {
		out = append(out, integrations.Value{Key: "keys.expiring.names", Label: "Keys expiring on", Value: strings.Join(names, ", ")})
	}
	for i, d := range list {
		if i >= maxDevices {
			break
		}
		h := short(d)
		v := integrations.Value{Key: "device." + strings.ToLower(h), Label: h, DeviceClass: "connectivity", Value: "offline", State: "off"}
		if c.online(d) {
			v.Value, v.State = "online", "on"
		}
		if !d.LastSeen.IsZero() {
			v.Changed = d.LastSeen.Unix()
			out = append(out, v, integrations.Value{Key: "device." + strings.ToLower(h) + ":seen", Label: h + " · last seen", Value: d.LastSeen.UTC().Format(time.RFC3339)})
			continue
		}
		out = append(out, v)
	}
	for i := range out {
		out[i].Kind = "tailscale"
	}
	return out
}
