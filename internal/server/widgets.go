package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/XAER/orbitale/internal/integrations"
	"github.com/XAER/orbitale/internal/store"
)

const (
	kvWidgets  = "widgets"
	maxWidgets = 24
)

// Widget is one tile of the customisable zone above the quick links. Config
// depends on Type and is validated by its own struct.
type Widget struct {
	ID     string          `json:"id"`
	Type   string          `json:"type"`
	Size   string          `json:"size"` // s, m (default) or l
	Config json.RawMessage `json:"config"`
}

type weatherConfig struct {
	Place string  `json:"place"`
	Lat   float64 `json:"lat"`
	Lon   float64 `json:"lon"`
	Units string  `json:"units,omitempty"` // metric (default) or imperial
}

type clockConfig struct {
	Timezone string `json:"timezone,omitempty"` // IANA name; empty follows the browser
	Seconds  bool   `json:"seconds,omitempty"`
	Greeting bool   `json:"greeting,omitempty"`
	Name     string `json:"name,omitempty"` // "Good morning, <name>"
}

type noteConfig struct {
	Title string `json:"title,omitempty"`
	Text  string `json:"text"`
}

type searchConfig struct {
	Engine string `json:"engine"`        // duckduckgo, google, bing, startpage, brave, kagi, custom
	URL    string `json:"url,omitempty"` // custom only, with %s for the query
}

type metricConfig struct {
	Metric string `json:"metric"`         // cpu, mem, net, temp, disk
	Host   string `json:"host,omitempty"` // empty means the whole lab
	Label  string `json:"label,omitempty"`
}

type embedConfig struct {
	Title  string `json:"title,omitempty"`
	URL    string `json:"url"`
	Height int    `json:"height,omitempty"`
}

// valuesConfig lists readings of integrations (Home Assistant entities,
// JSON fields) shown together.
type valuesConfig struct {
	Title string      `json:"title,omitempty"`
	Items []valueItem `json:"items"`
}

type valueItem struct {
	Instance string `json:"instance"`
	Key      string `json:"key"`
	Label    string `json:"label,omitempty"`
	// Format: "" (automatic), relative ("3 hours ago"), datetime or text.
	Format string `json:"format,omitempty"`
}

const maxValueItems = 12

var widgetID = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)

func fieldErr(field, reason string) error {
	return &integrations.FieldError{Field: field, Reason: reason}
}

func tooLong(s string, n int) bool { return len([]rune(s)) > n }

// webURL accepts absolute http and https addresses.
func webURL(raw string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", false
	}
	return u.String(), true
}

// strictDecode reads a config, refusing unknown fields so typos surface.
func strictDecode(raw json.RawMessage, v any) error {
	if len(raw) == 0 {
		raw = []byte("{}")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return fieldErr("config", "invalid: "+err.Error())
	}
	return nil
}

// normalize validates a widget and returns its cleaned config.
func (w *Widget) normalize() error {
	switch w.Size {
	case "":
		w.Size = "m"
	case "s", "m", "l":
	default:
		return fieldErr("size", "must be s, m or l")
	}
	var cfg any
	switch w.Type {
	case "weather":
		var c weatherConfig
		if err := strictDecode(w.Config, &c); err != nil {
			return err
		}
		c.Place = strings.TrimSpace(c.Place)
		switch {
		case c.Place == "" || tooLong(c.Place, 80):
			return fieldErr("place", "choose a place")
		case c.Lat < -90 || c.Lat > 90 || c.Lon < -180 || c.Lon > 180:
			return fieldErr("place", "coordinates out of range")
		case !oneOf(c.Units, "metric", "imperial"):
			return fieldErr("units", "must be metric or imperial")
		}
		cfg = c
	case "clock":
		var c clockConfig
		if err := strictDecode(w.Config, &c); err != nil {
			return err
		}
		c.Timezone, c.Name = strings.TrimSpace(c.Timezone), strings.TrimSpace(c.Name)
		if c.Timezone != "" {
			if _, err := time.LoadLocation(c.Timezone); err != nil {
				return fieldErr("timezone", "unknown time zone")
			}
		}
		if tooLong(c.Name, 30) {
			return fieldErr("name", "must be at most 30 characters")
		}
		cfg = c
	case "note":
		var c noteConfig
		if err := strictDecode(w.Config, &c); err != nil {
			return err
		}
		c.Title, c.Text = strings.TrimSpace(c.Title), strings.TrimSpace(c.Text)
		switch {
		case tooLong(c.Title, 60):
			return fieldErr("title", "must be at most 60 characters")
		case c.Text == "":
			return fieldErr("text", "required")
		case tooLong(c.Text, 2000):
			return fieldErr("text", "must be at most 2000 characters")
		}
		cfg = c
	case "search":
		var c searchConfig
		if err := strictDecode(w.Config, &c); err != nil {
			return err
		}
		if c.Engine == "" {
			c.Engine = "duckduckgo"
		}
		if !oneOf(c.Engine, "duckduckgo", "google", "bing", "startpage", "brave", "kagi", "custom") {
			return fieldErr("engine", "unknown search engine")
		}
		if c.Engine == "custom" {
			u, ok := webURL(strings.Replace(c.URL, "%s", "q", 1))
			if !ok || !strings.Contains(c.URL, "%s") || u == "" {
				return fieldErr("url", "must be an http or https address with %s where the query goes")
			}
			c.URL = strings.TrimSpace(c.URL)
		} else {
			c.URL = ""
		}
		cfg = c
	case "metric":
		var c metricConfig
		if err := strictDecode(w.Config, &c); err != nil {
			return err
		}
		c.Host, c.Label = strings.TrimSpace(c.Host), strings.TrimSpace(c.Label)
		switch {
		case !oneOf(c.Metric, "cpu", "mem", "net", "temp", "disk") || c.Metric == "":
			return fieldErr("metric", "unknown metric")
		case tooLong(c.Host, 100):
			return fieldErr("host", "too long")
		case tooLong(c.Label, 40):
			return fieldErr("label", "must be at most 40 characters")
		}
		cfg = c
	case "embed":
		var c embedConfig
		if err := strictDecode(w.Config, &c); err != nil {
			return err
		}
		u, ok := webURL(c.URL)
		if !ok {
			return fieldErr("url", "must be an http or https address")
		}
		c.URL, c.Title = u, strings.TrimSpace(c.Title)
		if c.Height == 0 {
			c.Height = 320
		}
		switch {
		case tooLong(c.Title, 60):
			return fieldErr("title", "must be at most 60 characters")
		case c.Height < 120 || c.Height > 1200:
			return fieldErr("height", "must be between 120 and 1200")
		}
		cfg = c
	case "values":
		var c valuesConfig
		if err := strictDecode(w.Config, &c); err != nil {
			return err
		}
		c.Title = strings.TrimSpace(c.Title)
		if tooLong(c.Title, 60) {
			return fieldErr("title", "must be at most 60 characters")
		}
		if len(c.Items) == 0 {
			return fieldErr("items", "choose at least one value")
		}
		if len(c.Items) > maxValueItems {
			return fieldErr("items", fmt.Sprintf("at most %d values", maxValueItems))
		}
		for i := range c.Items {
			it := &c.Items[i]
			it.Label = strings.TrimSpace(it.Label)
			switch {
			case it.Instance == "" || tooLong(it.Instance, 80) || it.Key == "" || tooLong(it.Key, 300):
				return fieldErr("items", "invalid value")
			case tooLong(it.Label, 40):
				return fieldErr("items", "labels must be at most 40 characters")
			case !oneOf(it.Format, "relative", "datetime", "text"):
				return fieldErr("items", "unknown format")
			}
		}
		cfg = c
	default:
		return fieldErr("type", "unknown widget type")
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	w.Config = raw
	return nil
}

func (s *Server) widgets(r *http.Request) ([]Widget, error) {
	out := []Widget{}
	raw, err := s.store.GetKV(r.Context(), kvWidgets)
	if errors.Is(err, store.ErrNotFound) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	return out, json.Unmarshal([]byte(raw), &out)
}

func (s *Server) handleWidgets(w http.ResponseWriter, r *http.Request) {
	list, err := s.widgets(r)
	if err != nil {
		s.log.Error("read widgets", "err", err)
	}
	writeJSON(w, map[string]any{"widgets": list})
}

// handleWidgetsSave replaces the whole list: order, sizes and settings.
func (s *Server) handleWidgetsSave(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Widgets []Widget `json:"widgets"`
	}
	if err := decodeJSONLimit(r, &in, 256<<10); err != nil {
		httpError(w, http.StatusBadRequest, "bad JSON: "+err.Error())
		return
	}
	if len(in.Widgets) > maxWidgets {
		s.inputError(w, fieldErr("widgets", fmt.Sprintf("at most %d widgets", maxWidgets)))
		return
	}
	seen := map[string]bool{}
	for i := range in.Widgets {
		wd := &in.Widgets[i]
		if wd.ID == "" {
			wd.ID = newID("widget")
		}
		if !widgetID.MatchString(wd.ID) || seen[wd.ID] {
			s.inputError(w, fieldErr("id", "invalid or repeated widget id"))
			return
		}
		seen[wd.ID] = true
		if err := wd.normalize(); err != nil {
			s.inputError(w, err)
			return
		}
	}
	if in.Widgets == nil {
		in.Widgets = []Widget{}
	}
	raw, _ := json.Marshal(in.Widgets)
	if err := s.store.SetKV(r.Context(), kvWidgets, string(raw)); err != nil {
		httpError(w, http.StatusInternalServerError, "could not save")
		return
	}
	data, _ := json.Marshal(map[string]any{"widgets": in.Widgets})
	s.hub.Publish(Event{Name: "widgets", Data: data})
	writeJSON(w, map[string]any{"widgets": in.Widgets})
}
