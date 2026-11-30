package server

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/XAER/orbitale/internal/icons"
	"github.com/XAER/orbitale/internal/integrations"
	"github.com/XAER/orbitale/internal/store"
)

const iconTimeout = 10 * time.Second

type linkView struct {
	store.Link
	IconURL string `json:"iconUrl,omitempty"`
}

func (s *Server) linkViews(ctx context.Context) ([]linkView, error) {
	links, err := s.store.Links(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]linkView, 0, len(links))
	for _, l := range links {
		v := linkView{Link: l}
		if l.HasIcon {
			// The version in the URL lets browsers cache icons forever.
			v.IconURL = "/api/v1/links/" + url.PathEscape(l.ID) + "/icon?v=" + strconv.FormatInt(l.Updated, 10)
		}
		out = append(out, v)
	}
	return out, nil
}

func (s *Server) publishLinks(ctx context.Context) {
	views, err := s.linkViews(ctx)
	if err != nil {
		return
	}
	if data, err := json.Marshal(map[string]any{"links": views}); err == nil {
		s.hub.Publish(Event{Name: "links", Data: data})
	}
}

func (s *Server) handleLinks(w http.ResponseWriter, r *http.Request) {
	views, err := s.linkViews(r.Context())
	if err != nil {
		s.log.Error("list links", "err", err)
		httpError(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, map[string]any{"links": views})
}

func (s *Server) handleLinkIcon(w http.ResponseWriter, r *http.Request) {
	mime, data, err := s.store.LinkIcon(r.Context(), r.PathValue("id"))
	if err != nil {
		httpError(w, http.StatusNotFound, "no icon")
		return
	}
	h := w.Header()
	h.Set("Content-Type", mime)
	h.Set("Cache-Control", "public, max-age=31536000, immutable")
	// SVG icons are shown in <img>, where scripts never run; this also
	// neutralises them if someone opens the URL directly.
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
	w.Write(data)
}

// linkInput is the body of create and update.
type linkInput struct {
	Title string `json:"title"`
	URL   string `json:"url"`
	// Size is "s", "m" (default) or "l".
	Size string `json:"size"`
	// NewTab opens the link in a new tab. Left out on update, it keeps the
	// stored choice; new links open in the same tab.
	NewTab *bool `json:"newTab"`
	Icon   struct {
		// Source is auto (the site's favicon), dashboard (by Name), upload
		// (Data as a data: URL), none, or keep (update only).
		Source string `json:"source"`
		Name   string `json:"name"`
		Data   string `json:"data"`
	} `json:"icon"`
}

var dataURL = regexp.MustCompile(`^data:([a-z0-9.+/-]+)?(;base64)?,(.*)$`)

func (s *Server) resolveIcon(ctx context.Context, in linkInput, target string) (store.IconUpdate, error) {
	ctx, cancel := context.WithTimeout(ctx, iconTimeout)
	defer cancel()
	switch in.Icon.Source {
	case "keep":
		return store.IconUpdate{Keep: true}, nil
	case "none":
		return store.IconUpdate{}, nil
	case "upload":
		m := dataURL.FindStringSubmatch(in.Icon.Data)
		if m == nil || m[2] == "" {
			return store.IconUpdate{}, errors.New("upload must be a base64 data URL")
		}
		raw, err := base64.StdEncoding.DecodeString(m[3])
		if err != nil {
			return store.IconUpdate{}, errors.New("upload is not valid base64")
		}
		mime, err := icons.Validate(raw, m[1])
		if err != nil {
			return store.IconUpdate{}, err
		}
		return store.IconUpdate{Mime: mime, Data: raw}, nil
	case "dashboard":
		ic, err := s.icons.FromDashboardIcons(ctx, in.Icon.Name)
		return store.IconUpdate{Mime: ic.Mime, Data: ic.Data}, err
	default: // auto
		ic, err := s.icons.FromSite(ctx, target)
		return store.IconUpdate{Mime: ic.Mime, Data: ic.Data}, err
	}
}

func cleanLink(in linkInput) (title, target string, err error) {
	switch in.Size {
	case "", "s", "m", "l":
	default:
		return "", "", &integrations.FieldError{Field: "size", Reason: "must be s, m or l"}
	}
	target = strings.TrimSpace(in.URL)
	if target != "" && !strings.Contains(target, "://") {
		target = "http://" + target
	}
	u, perr := url.Parse(target)
	if perr != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", "", &integrations.FieldError{Field: "url", Reason: "must be an http or https address"}
	}
	title = strings.TrimSpace(in.Title)
	if title == "" {
		title = u.Hostname()
	}
	if len([]rune(title)) > 60 {
		return "", "", &integrations.FieldError{Field: "title", Reason: "must be at most 60 characters"}
	}
	return title, u.String(), nil
}

func (s *Server) handleLinkSave(w http.ResponseWriter, r *http.Request) {
	var in linkInput
	if err := decodeJSONLimit(r, &in, 1<<20); err != nil {
		httpError(w, http.StatusBadRequest, "bad JSON: "+err.Error())
		return
	}
	title, target, err := cleanLink(in)
	if err != nil {
		s.inputError(w, err)
		return
	}
	id := r.PathValue("id")
	creating := id == ""
	if creating {
		id = newID("link")
		if in.Icon.Source == "keep" {
			in.Icon.Source = "auto"
		}
	}
	newTab := in.NewTab != nil && *in.NewTab
	if !creating {
		links, _ := s.store.Links(r.Context())
		old, ok := findLink(links, id)
		if !ok {
			httpError(w, http.StatusNotFound, "link not found")
			return
		}
		if in.NewTab == nil {
			newTab = old.NewTab
		}
	}
	icon, iconErr := s.resolveIcon(r.Context(), in, target)
	if iconErr != nil {
		// A missing icon never blocks saving: the UI shows a letter instead.
		icon = store.IconUpdate{Keep: !creating && in.Icon.Source == "auto"}
	}
	l := store.Link{ID: id, Title: title, URL: target, Size: in.Size, NewTab: newTab, Updated: s.now().UnixMilli()}
	if err := s.store.SaveLink(r.Context(), l, icon); err != nil {
		s.log.Error("save link", "err", err)
		httpError(w, http.StatusInternalServerError, "could not save")
		return
	}
	s.publishLinks(r.Context())
	out := map[string]any{"id": id}
	if iconErr != nil {
		out["iconError"] = iconErr.Error()
	}
	code := http.StatusOK
	if creating {
		code = http.StatusCreated
	}
	writeJSONStatus(w, code, out)
}

func findLink(links []store.Link, id string) (store.Link, bool) {
	for _, l := range links {
		if l.ID == id {
			return l, true
		}
	}
	return store.Link{}, false
}

func (s *Server) handleLinkDelete(w http.ResponseWriter, r *http.Request) {
	if err := s.store.DeleteLink(r.Context(), r.PathValue("id")); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httpError(w, http.StatusNotFound, "link not found")
			return
		}
		httpError(w, http.StatusInternalServerError, "could not delete")
		return
	}
	s.publishLinks(r.Context())
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleLinkOrder(w http.ResponseWriter, r *http.Request) {
	var body struct {
		IDs []string `json:"ids"`
	}
	if err := decodeJSON(r, &body); err != nil || len(body.IDs) > 500 {
		httpError(w, http.StatusBadRequest, "body must be {\"ids\": [...]}")
		return
	}
	if err := s.store.ReorderLinks(r.Context(), body.IDs); err != nil {
		httpError(w, http.StatusInternalServerError, "could not reorder")
		return
	}
	s.publishLinks(r.Context())
	w.WriteHeader(http.StatusNoContent)
}
