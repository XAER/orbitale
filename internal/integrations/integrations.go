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
	// FieldText is multi-line text, such as one entity or path per line.
	FieldText FieldType = "text"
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
	// Category groups the catalog in the wizard.
	Category Category `json:"category"`
	// Icon names the product's icon in Dashboard Icons
	// (https://github.com/homarr-labs/dashboard-icons), e.g. "proxmox".
	// Empty for generic integrations.
	Icon string `json:"icon,omitempty"`
	// DefaultInterval between polls.
	DefaultInterval time.Duration `json:"-"`
	// New builds an instance with the given id from validated settings.
	New func(id string, settings Settings) (Instance, error) `json:"-"`
}

// Category is a group of the catalog.
type Category string

// Categories, in the order the wizard shows them.
const (
	CategoryVirtualization Category = "virtualization"
	CategoryStorage        Category = "storage"
	CategoryNetwork        Category = "network"
	CategoryMonitoring     Category = "monitoring"
	CategoryMedia          Category = "media"
	CategoryHome           Category = "home"
)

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
	// Monitors replaces the availability checks reported by this instance
	// (nil means the type does not report monitors).
	Monitors []Monitor
	// Containers replaces the Docker containers reported by this instance.
	Containers []Container
	// DNS is the latest DNS filter summary, if the type reports one.
	DNS *DNSStats
	// Storage replaces the volumes and disks reported by this instance,
	// one entry per host (e.g. a NAS).
	Storage []Storage
	// Media is the latest state of a media server, *arr app or download
	// client, if the type reports one.
	Media *Media
	// Values replaces the single values reported by this instance (Home
	// Assistant entities, numbers read from a JSON API), which widgets show.
	// nil means the type does not report values.
	Values []Value
	// Proxy is the latest state of a reverse proxy (routes and their
	// certificates), if the type reports one.
	Proxy *Proxy
	// Tailnet is the latest state of a mesh VPN (Tailscale), if the type
	// reports one.
	Tailnet *Tailnet
	// Photos is the latest state of a photo library server (Immich), if the
	// type reports one.
	Photos *PhotoLibrary
	// Warnings are partial failures (e.g. one node unreadable) shown on the
	// instance's status without failing the whole poll.
	Warnings []string
	// Interval is set by the manager, not by integrations: how often the
	// instance polls, so its hosts count as offline only after missed polls.
	Interval time.Duration
}

// MonitorHost is the pseudo-host that monitor series are stored under, so
// they never show up as machines.
const MonitorHost = "@monitors"

// Monitor is an availability check of an app or service.
type Monitor struct {
	// ID is unique across Orbitale: "<instance>/<native id>".
	ID     string `json:"id"`
	Name   string `json:"name"`
	Type   string `json:"type"`   // "http", "ping", "port", "dns", ...
	Target string `json:"target"` // URL or host[:port], may be empty
	// Status is "up", "down", "pending" or "maintenance".
	Status     string   `json:"status"`
	ResponseMs *float64 `json:"responseMs,omitempty"`
	// CertDays is the days left on the TLS certificate, for HTTPS checks.
	CertDays  *float64 `json:"certDays,omitempty"`
	CertValid *bool    `json:"certValid,omitempty"`
	Source    string   `json:"source"`
	Instance  string   `json:"instance"`
}

// Container is a Docker container on some environment.
type Container struct {
	// ID is unique across Orbitale: "<instance>/<environment id>/<short id>".
	ID          string `json:"id"`
	Name        string `json:"name"`
	Image       string `json:"image"`
	State       string `json:"state"`  // "running", "exited", "paused", "restarting", ...
	Status      string `json:"status"` // Docker's text, e.g. "Up 3 hours (healthy)"
	Health      string `json:"health,omitempty"`
	Stack       string `json:"stack,omitempty"`
	Environment string `json:"environment"`
	Created     int64  `json:"created"`

	CPUPercent    *float64 `json:"cpuPercent,omitempty"`
	MemUsedBytes  *float64 `json:"memUsedBytes,omitempty"`
	MemLimitBytes *float64 `json:"memLimitBytes,omitempty"`

	Source   string `json:"source"`
	Instance string `json:"instance"`
}

// DNSStats summarises a DNS filter such as AdGuard Home.
type DNSStats struct {
	Instance   string `json:"instance"`
	Name       string `json:"name"`
	Source     string `json:"source"`
	Version    string `json:"version,omitempty"`
	Protection bool   `json:"protection"`
	// Queries and Blocked over the last 24 hours.
	Queries float64 `json:"queries"`
	Blocked float64 `json:"blocked"`
	AvgMs   float64 `json:"avgMs"`
	// Hourly counts for the last 24 hours, oldest first.
	HourlyQueries []float64 `json:"hourlyQueries"`
	HourlyBlocked []float64 `json:"hourlyBlocked"`
	// Top lists cover the filter's whole statistics period (PeriodHours).
	PeriodHours int        `json:"periodHours"`
	TopBlocked  []TopEntry `json:"topBlocked"`
	TopQueried  []TopEntry `json:"topQueried"`
	TopClients  []TopEntry `json:"topClients"`
	Updated     int64      `json:"updated"`
}

// Media kinds.
const (
	MediaServer    = "server"    // Jellyfin, Plex: streams and libraries
	MediaArr       = "arr"       // Sonarr, Radarr, Lidarr: queue, calendar, health
	MediaDownloads = "downloads" // qBittorrent, Transmission: speeds and torrents
)

// Media is what a media server, an *arr app or a download client reports.
// Only the fields of its Kind are filled.
type Media struct {
	Instance string `json:"instance"`
	Name     string `json:"name"` // the instance's display name, set by the server
	Source   string `json:"source"`
	Kind     string `json:"kind"`
	App      string `json:"app"` // product, e.g. "Jellyfin" or "Sonarr"
	Version  string `json:"version,omitempty"`

	Streams   []MediaStream  `json:"streams,omitempty"`
	Libraries []MediaLibrary `json:"libraries,omitempty"`

	Queue    []MediaQueueItem `json:"queue,omitempty"`
	Upcoming []MediaUpcoming  `json:"upcoming,omitempty"`
	Missing  *int             `json:"missing,omitempty"`
	Health   []MediaHealth    `json:"health,omitempty"`

	Transfer *MediaTransfer `json:"transfer,omitempty"`
	Torrents []MediaTorrent `json:"torrents,omitempty"`

	Updated int64 `json:"updated"`
}

// MediaStream is one playback session.
type MediaStream struct {
	ID       string  `json:"id"`
	User     string  `json:"user"`
	Title    string  `json:"title"`
	Subtitle string  `json:"subtitle,omitempty"` // e.g. "Severance · S02E03"
	Type     string  `json:"type"`               // movie, episode, music, other
	Device   string  `json:"device,omitempty"`
	Client   string  `json:"client,omitempty"`
	Paused   bool    `json:"paused"`
	Progress float64 `json:"progress"` // percent
	// Transcode is true when the server converts video or audio.
	Transcode bool    `json:"transcode"`
	Kbps      float64 `json:"kbps,omitempty"`
}

// MediaLibrary is a library with its item count. Name may be empty when
// the server counts by type only (the UI then names it by Type).
type MediaLibrary struct {
	Name  string `json:"name,omitempty"`
	Type  string `json:"type"` // movies, shows, episodes, music, songs, books, photos, other
	Count int    `json:"count"`
}

// MediaQueueItem is a download an *arr app is waiting for.
type MediaQueueItem struct {
	Title    string  `json:"title"`
	Status   string  `json:"status"`
	Progress float64 `json:"progress"` // percent
	TimeLeft string  `json:"timeLeft,omitempty"`
	// Problem is set when the app flags the item (warning or error).
	Problem string `json:"problem,omitempty"`
}

// MediaUpcoming is a release in the next days.
type MediaUpcoming struct {
	Title    string `json:"title"`
	Subtitle string `json:"subtitle,omitempty"`
	At       int64  `json:"at"` // unix seconds
	HasFile  bool   `json:"hasFile"`
}

// MediaHealth is a health check message of an *arr app.
type MediaHealth struct {
	Level   string `json:"level"` // warning, error
	Message string `json:"message"`
}

// MediaTransfer is a download client's totals.
type MediaTransfer struct {
	DownBps     float64 `json:"downBps"`
	UpBps       float64 `json:"upBps"`
	Downloading int     `json:"downloading"`
	Seeding     int     `json:"seeding"`
	Paused      int     `json:"paused"`
	Errored     int     `json:"errored"`
	Total       int     `json:"total"`
}

// MediaTorrent is an active torrent.
type MediaTorrent struct {
	Name     string  `json:"name"`
	State    string  `json:"state"`    // downloading, seeding, paused, queued, checking, error, stalled
	Progress float64 `json:"progress"` // percent
	DownBps  float64 `json:"downBps"`
	UpBps    float64 `json:"upBps"`
	ETA      int64   `json:"eta,omitempty"` // seconds, 0 when unknown
	Size     float64 `json:"size"`
}

// Proxy is what a reverse proxy reports: the sites it serves and where it
// sends them.
type Proxy struct {
	Instance string       `json:"instance"`
	Name     string       `json:"name"` // the instance's display name, set by the server
	Source   string       `json:"source"`
	App      string       `json:"app"` // product, e.g. "Traefik"
	Version  string       `json:"version,omitempty"`
	Routes   []ProxyRoute `json:"routes"`
	Updated  int64        `json:"updated"`
}

// ProxyRoute is one site or router of a reverse proxy.
type ProxyRoute struct {
	ID string `json:"id"` // unique within the instance
	// Hosts are the domains the route answers for; empty for catch-all
	// routes (e.g. a Traefik rule on a path only).
	Hosts []string `json:"hosts"`
	Path  string   `json:"path,omitempty"`
	// Kind is "proxy", "redirect", "files" or "other".
	Kind string `json:"kind"`
	// Target is where requests go: upstreams for a proxy, the URL of a
	// redirect.
	Upstreams []ProxyUpstream `json:"upstreams,omitempty"`
	Target    string          `json:"target,omitempty"`
	TLS       bool            `json:"tls"`
	// Status is "enabled", "disabled" or "error".
	Status  string `json:"status"`
	Problem string `json:"problem,omitempty"`
	// Provider is where the route comes from, e.g. "docker" or "file" in
	// Traefik.
	Provider string     `json:"provider,omitempty"`
	Cert     *ProxyCert `json:"cert,omitempty"`
}

// ProxyUpstream is a backend of a route. Status is "up", "down", or empty
// when the proxy does not check it.
type ProxyUpstream struct {
	Address string `json:"address"`
	Status  string `json:"status,omitempty"`
}

// ProxyCert is the certificate a route serves.
type ProxyCert struct {
	Name     string `json:"name,omitempty"`
	Issuer   string `json:"issuer,omitempty"`
	NotAfter int64  `json:"notAfter,omitempty"` // unix seconds, 0 when unknown
	// Valid is false when the certificate does not verify for the host
	// (expired, wrong name, unknown CA); nil when it was not checked.
	Valid *bool `json:"valid,omitempty"`
	// Reason says why it is not valid: "untrusted" (unknown CA, e.g. a
	// local CA not added under Settings), "name", "expired" or "other".
	Reason string `json:"reason,omitempty"`
	Error  string `json:"error,omitempty"`
}

// Storage is the volumes and physical disks of one host.
type Storage struct {
	Host     string          `json:"host"`
	Instance string          `json:"instance"`
	Source   string          `json:"source"`
	Volumes  []StorageVolume `json:"volumes"`
	Disks    []StorageDisk   `json:"disks"`
}

// StorageVolume is a volume or pool with its health.
type StorageVolume struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Status is "normal" when healthy; anything else (degraded, crashed,
	// repairing, ...) is shown as a problem with the vendor's word.
	Status     string  `json:"status"`
	FS         string  `json:"fs,omitempty"`
	RAID       string  `json:"raid,omitempty"`
	UsedBytes  float64 `json:"usedBytes"`
	TotalBytes float64 `json:"totalBytes"`
}

// StorageDisk is a physical drive.
type StorageDisk struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Model     string   `json:"model"`
	Status    string   `json:"status"`
	Smart     string   `json:"smart,omitempty"`
	TempC     *float64 `json:"tempC,omitempty"`
	SizeBytes float64  `json:"sizeBytes"`
}

// TopEntry is one row of a ranking.
type TopEntry struct {
	Name  string  `json:"name"`
	Count float64 `json:"count"`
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
	// Issuer and SelfSigned tell a self-signed certificate (pin it) from one
	// issued by a private CA (trust the CA, since pins break on renewal).
	Issuer     string
	SelfSigned bool
	Err        error
}

func (e *ErrUntrustedCert) Error() string {
	var changed *ErrCertChanged
	if errors.As(e.Err, &changed) {
		return changed.Error()
	}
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

// ActiveTorrents keeps the n torrents worth showing: errors first, then
// the busiest by speed, then those still downloading.
func ActiveTorrents(list []MediaTorrent, n int) []MediaTorrent {
	rank := func(t MediaTorrent) int {
		switch {
		case t.State == "error":
			return 0
		case t.DownBps+t.UpBps > 0:
			return 1
		case t.Progress < 100 && t.State != "paused":
			return 2
		}
		return 3
	}
	out := make([]MediaTorrent, 0, len(list))
	for _, t := range list {
		if rank(t) < 3 {
			out = append(out, t)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		ri, rj := rank(out[i]), rank(out[j])
		if ri != rj {
			return ri < rj
		}
		return out[i].DownBps+out[i].UpBps > out[j].DownBps+out[j].UpBps
	})
	if len(out) > n {
		out = out[:n]
	}
	return out
}

// Value is one reading that a widget can show: a Home Assistant entity or a
// field of a JSON API.
type Value struct {
	// Key is stable within the instance: an entity id or a JSON path.
	Key   string `json:"key"`
	Label string `json:"label"`
	// Value is the reading as text, as the service reports it.
	Value string `json:"value"`
	// Number is set when the reading is numeric.
	Number *float64 `json:"number,omitempty"`
	Unit   string   `json:"unit,omitempty"`
	// Kind is a hint for the icon and formatting: a Home Assistant domain
	// (sensor, binary_sensor, light...) or "json".
	Kind        string `json:"kind,omitempty"`
	DeviceClass string `json:"deviceClass,omitempty"`
	// State is set for readings with an on/off meaning: "on", "off", or
	// "unavailable" when the service has no reading.
	State string `json:"state,omitempty"`
	// Changed is when the reading last changed, if the service says.
	Changed int64 `json:"changed,omitempty"`
}

// ValueSet is what the server keeps per instance.
type ValueSet struct {
	Instance string  `json:"instance"`
	Name     string  `json:"name"`
	Source   string  `json:"source"`
	Values   []Value `json:"values"`
	Updated  int64   `json:"updated"`
}

// SpeedtestPoint is one speed test, read on demand from an integration that
// keeps its own history (Speedtest Tracker) rather than stored by Orbitale.
type SpeedtestPoint struct {
	// T is when the test ran, in unix seconds.
	T int64 `json:"t"`
	// Download and Upload are in Mbit/s, Ping and Jitter in ms; nil when the
	// test failed or did not report them.
	Download *float64 `json:"download,omitempty"`
	Upload   *float64 `json:"upload,omitempty"`
	Ping     *float64 `json:"ping,omitempty"`
	Jitter   *float64 `json:"jitter,omitempty"`
	// Failed tests have no speeds; Unhealthy ones ran but fell below the
	// thresholds set in Speedtest Tracker.
	Failed    bool   `json:"failed,omitempty"`
	Unhealthy bool   `json:"unhealthy,omitempty"`
	Server    string `json:"server,omitempty"`
}

// SpeedtestHistory is implemented by instances that can list past speed tests.
type SpeedtestHistory interface {
	// SpeedtestHistory returns the tests run between from and to, oldest first.
	SpeedtestHistory(ctx context.Context, from, to time.Time) ([]SpeedtestPoint, error)
}

// ErrNoHistory is returned by SpeedtestHistory when the service cannot list
// past results (for example an old version without the v1 API).
var ErrNoHistory = errors.New("this version of the service cannot list past results")

// Tailnet is a mesh VPN and its devices, as Tailscale reports them.
type Tailnet struct {
	Instance string          `json:"instance"`
	Name     string          `json:"name"`
	Source   string          `json:"source"`
	Devices  []TailnetDevice `json:"devices"`
	Updated  int64           `json:"updated"`
}

// PhotoLibrary is a photo server (Immich): library totals, disk, users and
// background jobs. Sizes are bytes.
type PhotoLibrary struct {
	Instance string `json:"instance"`
	Name     string `json:"name"`
	Source   string `json:"source"`
	Version  string `json:"version,omitempty"`
	// LatestVersion is a newer release the server knows about, if any.
	LatestVersion string      `json:"latestVersion,omitempty"`
	Photos        int         `json:"photos"`
	Videos        int         `json:"videos"`
	Usage         float64     `json:"usage"`
	UsagePhotos   float64     `json:"usagePhotos,omitempty"`
	UsageVideos   float64     `json:"usageVideos,omitempty"`
	Disk          *PhotoDisk  `json:"disk,omitempty"`
	Users         []PhotoUser `json:"users"`
	Jobs          []PhotoJob  `json:"jobs"`
	Updated       int64       `json:"updated"`
}

// PhotoDisk is the disk that holds the library.
type PhotoDisk struct {
	Size float64 `json:"size"`
	Used float64 `json:"used"`
	Free float64 `json:"free"`
}

// PhotoUser is one user's share of the library. Quota is 0 when unlimited.
type PhotoUser struct {
	Name   string  `json:"name"`
	Photos int     `json:"photos"`
	Videos int     `json:"videos"`
	Usage  float64 `json:"usage"`
	Quota  float64 `json:"quota,omitempty"`
}

// PhotoJob is one background queue (thumbnails, face detection...).
type PhotoJob struct {
	Name    string `json:"name"`
	Active  int    `json:"active"`
	Waiting int    `json:"waiting"`
	Delayed int    `json:"delayed,omitempty"`
	Failed  int    `json:"failed"`
	Paused  bool   `json:"paused,omitempty"`
}

// TailnetDevice is one machine of a tailnet.
type TailnetDevice struct {
	Name string `json:"name"`
	// FQDN is the MagicDNS name, e.g. nas.tail1234.ts.net.
	FQDN      string   `json:"fqdn,omitempty"`
	OS        string   `json:"os,omitempty"`
	User      string   `json:"user,omitempty"`
	Addresses []string `json:"addresses,omitempty"`
	Tags      []string `json:"tags,omitempty"`
	Online    bool     `json:"online"`
	// LastSeen and KeyExpires are unix seconds; KeyExpires is 0 when key
	// expiry is disabled for the device.
	LastSeen        int64  `json:"lastSeen,omitempty"`
	KeyExpires      int64  `json:"keyExpires,omitempty"`
	ClientVersion   string `json:"clientVersion,omitempty"`
	UpdateAvailable bool   `json:"updateAvailable,omitempty"`
}
