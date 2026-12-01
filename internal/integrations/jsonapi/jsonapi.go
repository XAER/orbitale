// Package jsonapi reads values from any HTTP endpoint that answers JSON, by
// path, for the value widgets.
package jsonapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/XAER/orbitale/internal/integrations"
)

// Type is the integration type id.
const Type = "json"

const maxLines = 30

func init() {
	integrations.Register(Definition())
}

// Definition describes the settings shown in the wizard.
func Definition() integrations.Definition {
	fields := integrations.TLSFields("https://api.example.lan/status")
	fields = append(fields[:1], append([]integrations.Field{
		{Key: "values", Type: integrations.FieldText, Required: true, Placeholder: "Temperature = current.temperature °C\nusers.#\nstatus"},
		{Key: "header_name", Type: integrations.FieldString, Placeholder: "Authorization"},
		{Key: "header_value", Type: integrations.FieldSecret},
	}, fields[1:]...)...)
	return integrations.Definition{
		Type:            Type,
		Name:            "JSON API",
		Category:        integrations.CategoryHome,
		Fields:          fields,
		DefaultInterval: 60 * time.Second,
		New:             New,
	}
}

// Line is one value to read: Path into the document, shown as Label, with
// an optional Unit.
type Line struct {
	Label string
	Path  string
	Unit  string
	segs  []string
}

// ParseLines reads one value per line: "path", "Label = path" or
// "Label = path unit". Paths use dots and numbers for array items
// (data.items.0.name, or data.items[0].name), and # for a count (items.#).
func ParseLines(raw string) ([]Line, error) {
	var out []Line
	seen := map[string]bool{}
	for _, line := range strings.Split(strings.ReplaceAll(raw, "\r", ""), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "# ") || strings.HasPrefix(line, "//") {
			continue
		}
		var l Line
		rest := line
		if label, after, ok := strings.Cut(line, "="); ok {
			l.Label, rest = strings.TrimSpace(label), strings.TrimSpace(after)
		}
		p, unit, _ := strings.Cut(rest, " ")
		l.Path, l.Unit = normPath(p), strings.TrimSpace(unit)
		l.segs = strings.Split(l.Path, ".")
		bad := l.Path == "" || len([]rune(l.Label)) > 40 || len([]rune(l.Unit)) > 12
		for _, s := range l.segs {
			bad = bad || s == ""
		}
		if bad {
			return nil, &integrations.FieldError{Field: "values", Reason: fmt.Sprintf("%q: write Label = path unit, e.g. Temperature = current.temperature °C", line)}
		}
		if l.Label == "" {
			l.Label = l.segs[len(l.segs)-1]
			if l.Label == "#" && len(l.segs) > 1 {
				l.Label = l.segs[len(l.segs)-2]
			}
		}
		if seen[l.Path] {
			continue
		}
		seen[l.Path] = true
		out = append(out, l)
	}
	if len(out) == 0 {
		return nil, &integrations.FieldError{Field: "values", Reason: "list at least one path"}
	}
	if len(out) > maxLines {
		return nil, &integrations.FieldError{Field: "values", Reason: fmt.Sprintf("at most %d values", maxLines)}
	}
	return out, nil
}

// normPath turns a[0].b and $.a.b into a.0.b and a.b.
func normPath(p string) string {
	p = strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(p), "$"), ".")
	p = strings.ReplaceAll(p, "[", ".")
	p = strings.ReplaceAll(p, "]", "")
	return p
}

// Client polls one endpoint.
type Client struct {
	api   *integrations.API
	query string
	lines []Line
}

// New validates settings and builds a client.
func New(_ string, s integrations.Settings) (integrations.Instance, error) {
	api, err := integrations.NewAPI(s, "https://api.example.lan/status", 15*time.Second)
	if err != nil {
		return nil, err
	}
	lines, err := ParseLines(s.String("values"))
	if err != nil {
		return nil, err
	}
	name, value := strings.TrimSpace(s.String("header_name")), s.String("header_value")
	if name != "" {
		if strings.ContainsAny(name, " :\r\n") || strings.ContainsAny(value, "\r\n") {
			return nil, &integrations.FieldError{Field: "header_name", Reason: "must be a header name like Authorization or X-Api-Key"}
		}
		api.Header.Set(name, value)
	} else if value != "" {
		return nil, &integrations.FieldError{Field: "header_name", Reason: "name the header the value goes in"}
	}
	api.Header.Set("Accept", "application/json")
	// NewAPI drops the query; this endpoint keeps it.
	u, _ := url.Parse(strings.TrimSpace(s.String("url")))
	q := ""
	if u != nil {
		q = u.RawQuery
	}
	return &Client{api: api, query: q, lines: lines}, nil
}

func (c *Client) fetch(ctx context.Context) (any, error) {
	p := ""
	if c.query != "" {
		p = "?" + c.query
	}
	body, err := c.api.Get(ctx, p, 4<<20)
	var he *integrations.HTTPError
	if errors.As(err, &he) {
		if he.Status == http.StatusUnauthorized || he.Status == http.StatusForbidden {
			return nil, &integrations.FieldError{Field: "header_value", Reason: fmt.Sprintf("the server answered %d: check the header", he.Status)}
		}
		return nil, fmt.Errorf("the server answered %w", he)
	}
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var doc any
	if err := dec.Decode(&doc); err != nil {
		return nil, errors.New("the answer is not JSON")
	}
	return doc, nil
}

// Test reads the document and checks that at least one path resolves.
func (c *Client) Test(ctx context.Context) (integrations.TestResult, error) {
	doc, err := c.fetch(ctx)
	if err != nil {
		return integrations.TestResult{}, err
	}
	vals, missing := c.read(doc)
	if len(missing) == len(c.lines) {
		return integrations.TestResult{}, &integrations.FieldError{Field: "values", Reason: "no path found in the answer, e.g. " + missing[0] + "; top-level keys: " + topKeys(doc)}
	}
	sum := c.api.Base.Host
	if len(missing) > 0 {
		sum += " (not found: " + strings.Join(missing, ", ") + ")"
	}
	return integrations.TestResult{Summary: sum, Counts: map[string]int{"values": len(vals) - len(missing)}}, nil
}

// Poll reads every value.
func (c *Client) Poll(ctx context.Context) (integrations.Result, error) {
	doc, err := c.fetch(ctx)
	if err != nil {
		return integrations.Result{}, err
	}
	vals, missing := c.read(doc)
	res := integrations.Result{Values: vals}
	if len(missing) > 0 {
		res.Warnings = []string{"not found: " + strings.Join(missing, ", ")}
	}
	return res, nil
}

func (c *Client) read(doc any) ([]integrations.Value, []string) {
	out := make([]integrations.Value, 0, len(c.lines))
	var missing []string
	for _, l := range c.lines {
		v := integrations.Value{Key: l.Path, Label: l.Label, Unit: l.Unit, Kind: "json"}
		x, ok := Lookup(doc, l.segs)
		if !ok {
			v.State = "unavailable"
			missing = append(missing, l.Path)
			out = append(out, v)
			continue
		}
		switch t := x.(type) {
		case json.Number:
			v.Value = t.String()
			if f, err := t.Float64(); err == nil {
				v.Number = &f
			}
		case string:
			v.Value = t
			if f, err := strconv.ParseFloat(strings.TrimSpace(t), 64); err == nil && l.Unit != "" {
				v.Number = &f
			}
		case bool:
			v.Value = strconv.FormatBool(t)
			v.State = map[bool]string{true: "on", false: "off"}[t]
		case nil:
			v.Value, v.State = "", "unavailable"
		default:
			raw, _ := json.Marshal(t)
			v.Value = string(raw)
			if len(v.Value) > 120 {
				v.Value = v.Value[:117] + "..."
			}
		}
		out = append(out, v)
	}
	return out, missing
}

// Lookup walks a decoded JSON document. A number indexes an array (negative
// from the end) and # counts the items of an array or object.
func Lookup(doc any, segs []string) (any, bool) {
	cur := doc
	for _, s := range segs {
		switch t := cur.(type) {
		case map[string]any:
			if s == "#" {
				if _, has := t["#"]; !has {
					cur = json.Number(strconv.Itoa(len(t)))
					continue
				}
			}
			v, ok := t[s]
			if !ok {
				return nil, false
			}
			cur = v
		case []any:
			if s == "#" {
				cur = json.Number(strconv.Itoa(len(t)))
				continue
			}
			i, err := strconv.Atoi(s)
			if err != nil {
				return nil, false
			}
			if i < 0 {
				i += len(t)
			}
			if i < 0 || i >= len(t) {
				return nil, false
			}
			cur = t[i]
		default:
			return nil, false
		}
	}
	return cur, true
}

func topKeys(doc any) string {
	switch t := doc.(type) {
	case map[string]any:
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		if len(keys) > 8 {
			keys = append(keys[:8], "…")
		}
		return strings.Join(keys, ", ")
	case []any:
		return fmt.Sprintf("an array of %d items (start the path with 0.)", len(t))
	}
	return "none"
}
