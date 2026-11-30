package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/XAER/orbitale/internal/auth"
)

const maxAdminBody = 64 << 10

// decodeJSON reads a small JSON body into v.
func decodeJSON(r *http.Request, v any) error { return decodeJSONLimit(r, v, maxAdminBody) }

func decodeJSONLimit(r *http.Request, v any, limit int64) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, limit))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

// sameOrigin rejects cross-site mutations. Browsers send Origin on every
// POST/PUT/DELETE; requiring JSON also rules out plain HTML form posts.
func sameOrigin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			if o := r.Header.Get("Origin"); o != "" {
				u, err := url.Parse(o)
				if err != nil || !strings.EqualFold(u.Host, r.Host) {
					httpError(w, http.StatusForbidden, "cross-origin request refused")
					return
				}
			}
			if r.ContentLength != 0 && !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
				httpError(w, http.StatusUnsupportedMediaType, "body must be JSON")
				return
			}
		}
		next(w, r)
	}
}

// admin wraps a handler that needs a logged-in admin.
func (s *Server) admin(next http.HandlerFunc) http.HandlerFunc {
	return sameOrigin(func(w http.ResponseWriter, r *http.Request) {
		if s.auth == nil {
			httpError(w, http.StatusServiceUnavailable, "admin features are not enabled")
			return
		}
		if !s.auth.Valid(r) {
			httpError(w, http.StatusUnauthorized, "login required")
			return
		}
		next(w, r)
	})
}

func isHTTPS(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

func (s *Server) handleAuthStatus(w http.ResponseWriter, r *http.Request) {
	if s.auth == nil {
		writeJSON(w, map[string]any{"enabled": false})
		return
	}
	writeJSON(w, map[string]any{"enabled": true, "setupRequired": s.auth.NeedsSetup(), "authenticated": s.auth.Valid(r)})
}

func (s *Server) authError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, auth.ErrBadCredentials), errors.Is(err, auth.ErrBadSetupCode):
		httpError(w, http.StatusUnauthorized, err.Error())
	case errors.Is(err, auth.ErrWeakPassword):
		httpError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, auth.ErrAlreadySetUp):
		httpError(w, http.StatusConflict, err.Error())
	case errors.Is(err, auth.ErrTooManyTries):
		httpError(w, http.StatusTooManyRequests, err.Error())
	default:
		s.log.Error("auth failed", "err", err)
		httpError(w, http.StatusInternalServerError, "internal error")
	}
}

func (s *Server) handleSetup(w http.ResponseWriter, r *http.Request) {
	var body struct{ Code, Password string }
	if err := decodeJSON(r, &body); err != nil {
		httpError(w, http.StatusBadRequest, "bad JSON")
		return
	}
	tok, err := s.auth.Setup(r.Context(), body.Code, body.Password)
	if err != nil {
		s.authError(w, err)
		return
	}
	s.log.Info("admin password set")
	http.SetCookie(w, auth.Cookie(tok, isHTTPS(r)))
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var body struct{ Password string }
	if err := decodeJSON(r, &body); err != nil {
		httpError(w, http.StatusBadRequest, "bad JSON")
		return
	}
	tok, err := s.auth.Login(r.Context(), body.Password)
	if err != nil {
		s.authError(w, err)
		return
	}
	http.SetCookie(w, auth.Cookie(tok, isHTTPS(r)))
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if err := s.auth.Logout(r); err != nil {
		s.log.Error("logout failed", "err", err)
	}
	http.SetCookie(w, auth.ClearCookie())
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handlePassword(w http.ResponseWriter, r *http.Request) {
	var body struct{ Current, Next string }
	if err := decodeJSON(r, &body); err != nil {
		httpError(w, http.StatusBadRequest, "bad JSON")
		return
	}
	if err := s.auth.ChangePassword(r.Context(), body.Current, body.Next); err != nil {
		s.authError(w, err)
		return
	}
	tok, err := s.auth.Login(r.Context(), body.Next)
	if err != nil {
		s.authError(w, err)
		return
	}
	http.SetCookie(w, auth.Cookie(tok, isHTTPS(r)))
	w.WriteHeader(http.StatusNoContent)
}

// publicAuth guards the login endpoints, which need auth enabled but no session.
func (s *Server) publicAuth(next http.HandlerFunc) http.HandlerFunc {
	return sameOrigin(func(w http.ResponseWriter, r *http.Request) {
		if s.auth == nil {
			httpError(w, http.StatusServiceUnavailable, "admin features are not enabled")
			return
		}
		next(w, r)
	})
}
