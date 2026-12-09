package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"

	"github.com/XAER/orbitale/internal/integrations"
	"github.com/XAER/orbitale/internal/store"
)

const kvAppearance = "appearance"

// Appearance is the lab-wide look, shared by every browser. Empty fields
// mean the built-in default.
type Appearance struct {
	Title  string `json:"title,omitempty"`
	Accent string `json:"accent,omitempty"` // #rrggbb
	Font   string `json:"font,omitempty"`   // atkinson, system, mono; inter is the old default
	Radius string `json:"radius,omitempty"` // sharp, default, round
	// Density "compact" tightens spacing for wall tablets and small screens.
	Density string `json:"density,omitempty"`
}

var hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

func oneOf(v string, allowed ...string) bool {
	if v == "" {
		return true
	}
	for _, a := range allowed {
		if v == a {
			return true
		}
	}
	return false
}

func (a *Appearance) validate() error {
	a.Title = strings.TrimSpace(a.Title)
	switch {
	case len([]rune(a.Title)) > 40:
		return &integrations.FieldError{Field: "title", Reason: "must be at most 40 characters"}
	case a.Accent != "" && !hexColor.MatchString(a.Accent):
		return &integrations.FieldError{Field: "accent", Reason: "must be a colour like #36c2d4"}
	case !oneOf(a.Font, "atkinson", "inter", "system", "mono"):
		return &integrations.FieldError{Field: "font", Reason: "unknown font"}
	case !oneOf(a.Radius, "sharp", "default", "round"):
		return &integrations.FieldError{Field: "radius", Reason: "unknown corner style"}
	case !oneOf(a.Density, "comfortable", "compact"):
		return &integrations.FieldError{Field: "density", Reason: "unknown density"}
	}
	a.Accent = strings.ToLower(a.Accent)
	return nil
}

func (s *Server) appearance(r *http.Request) (Appearance, error) {
	var a Appearance
	raw, err := s.store.GetKV(r.Context(), kvAppearance)
	if errors.Is(err, store.ErrNotFound) {
		return a, nil
	}
	if err != nil {
		return a, err
	}
	return a, json.Unmarshal([]byte(raw), &a)
}

func (s *Server) handleAppearance(w http.ResponseWriter, r *http.Request) {
	a, err := s.appearance(r)
	if err != nil {
		s.log.Error("read appearance", "err", err)
	}
	writeJSON(w, a)
}

func (s *Server) handleAppearanceSave(w http.ResponseWriter, r *http.Request) {
	var a Appearance
	if err := decodeJSON(r, &a); err != nil {
		httpError(w, http.StatusBadRequest, "bad JSON: "+err.Error())
		return
	}
	if err := a.validate(); err != nil {
		s.inputError(w, err)
		return
	}
	raw, _ := json.Marshal(a)
	if err := s.store.SetKV(r.Context(), kvAppearance, string(raw)); err != nil {
		httpError(w, http.StatusInternalServerError, "could not save")
		return
	}
	s.hub.Publish(Event{Name: "appearance", Data: raw})
	writeJSON(w, a)
}
