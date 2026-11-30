// Package auth protects the admin side of Orbitale (integrations, settings)
// with a single admin password and cookie sessions. Dashboards stay
// readable without logging in.
package auth

import (
	"context"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/XAER/orbitale/internal/store"
)

const (
	// CookieName is the session cookie.
	CookieName = "orbitale_session"
	// SessionTTL is how long a login lasts.
	SessionTTL = 30 * 24 * time.Hour
	// MinPasswordLen is enforced on setup and change.
	MinPasswordLen = 10

	kvPassword   = "admin_password"
	pbkdf2Iter   = 600_000
	pbkdf2KeyLen = 32
)

// HashPassword returns "pbkdf2-sha256$<iter>$<salt>$<key>".
func HashPassword(password string) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key, err := pbkdf2.Key(sha256.New, password, salt, pbkdf2Iter, pbkdf2KeyLen)
	if err != nil {
		return "", err
	}
	enc := base64.RawStdEncoding
	return fmt.Sprintf("pbkdf2-sha256$%d$%s$%s", pbkdf2Iter, enc.EncodeToString(salt), enc.EncodeToString(key)), nil
}

// CheckPassword verifies password against a HashPassword result.
func CheckPassword(hash, password string) bool {
	parts := strings.Split(hash, "$")
	if len(parts) != 4 || parts[0] != "pbkdf2-sha256" {
		return false
	}
	iter, err := strconv.Atoi(parts[1])
	if err != nil || iter < 1 {
		return false
	}
	enc := base64.RawStdEncoding
	salt, err1 := enc.DecodeString(parts[2])
	want, err2 := enc.DecodeString(parts[3])
	if err1 != nil || err2 != nil {
		return false
	}
	got, err := pbkdf2.Key(sha256.New, password, salt, iter, len(want))
	return err == nil && subtle.ConstantTimeCompare(got, want) == 1
}

func randomToken(n int) string {
	b := make([]byte, n)
	rand.Read(b) //nolint:errcheck // crypto/rand.Read never fails on supported platforms
	return base64.RawURLEncoding.EncodeToString(b)
}

// setupCode is 8 characters from an alphabet without look-alikes (0/O, 1/I).
func setupCode() string {
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	b := make([]byte, 8)
	rand.Read(b) //nolint:errcheck
	for i := range b {
		b[i] = alphabet[int(b[i])%len(alphabet)]
	}
	return string(b)
}

func hashToken(tok string) string {
	sum := sha256.Sum256([]byte(tok))
	return hex.EncodeToString(sum[:])
}

// Errors shown to the client.
var (
	ErrBadCredentials = errors.New("wrong password")
	ErrBadSetupCode   = errors.New("wrong setup code")
	ErrAlreadySetUp   = errors.New("an admin password is already set")
	ErrWeakPassword   = fmt.Errorf("password must be at least %d characters", MinPasswordLen)
	ErrTooManyTries   = errors.New("too many attempts, wait a minute")
)

// Auth manages the admin password and sessions.
type Auth struct {
	st  *store.Store
	now func() time.Time

	mu        sync.Mutex
	setupCode string // set while no password exists
	failures  []time.Time
}

// New returns an Auth. If no password is set yet, it creates a one-time
// setup code that the caller should log, so only someone with access to the
// server logs can claim the instance.
func New(ctx context.Context, st *store.Store) (*Auth, error) {
	a := &Auth{st: st, now: time.Now}
	_, err := st.GetKV(ctx, kvPassword)
	switch {
	case errors.Is(err, store.ErrNotFound):
		a.setupCode = setupCode()
	case err != nil:
		return nil, err
	}
	return a, nil
}

// SetupCode returns the first-run code, or "" once a password is set.
func (a *Auth) SetupCode() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.setupCode
}

// NeedsSetup reports whether no admin password exists yet.
func (a *Auth) NeedsSetup() bool { return a.SetupCode() != "" }

// throttle allows 10 failed attempts per minute across all clients; this is
// a single-admin app, so a global limit is simple and enough.
func (a *Auth) throttle() error {
	cut := a.now().Add(-time.Minute)
	keep := a.failures[:0]
	for _, t := range a.failures {
		if t.After(cut) {
			keep = append(keep, t)
		}
	}
	a.failures = keep
	if len(a.failures) >= 10 {
		return ErrTooManyTries
	}
	return nil
}

func (a *Auth) fail() { a.failures = append(a.failures, a.now()) }

// Setup sets the first password using the setup code and returns a session.
func (a *Auth) Setup(ctx context.Context, code, password string) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.setupCode == "" {
		return "", ErrAlreadySetUp
	}
	if err := a.throttle(); err != nil {
		return "", err
	}
	norm := strings.ToUpper(strings.TrimSpace(code))
	if subtle.ConstantTimeCompare([]byte(norm), []byte(a.setupCode)) != 1 {
		a.fail()
		return "", ErrBadSetupCode
	}
	if len(password) < MinPasswordLen {
		return "", ErrWeakPassword
	}
	hash, err := HashPassword(password)
	if err != nil {
		return "", err
	}
	if err := a.st.SetKV(ctx, kvPassword, hash); err != nil {
		return "", err
	}
	a.setupCode = ""
	return a.newSession(ctx)
}

// Login checks the password and returns a new session token.
func (a *Auth) Login(ctx context.Context, password string) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.throttle(); err != nil {
		return "", err
	}
	hash, err := a.st.GetKV(ctx, kvPassword)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return "", ErrBadCredentials
		}
		return "", err
	}
	if !CheckPassword(hash, password) {
		a.fail()
		return "", ErrBadCredentials
	}
	return a.newSession(ctx)
}

// ChangePassword replaces the password and ends every session.
func (a *Auth) ChangePassword(ctx context.Context, current, next string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.throttle(); err != nil {
		return err
	}
	hash, err := a.st.GetKV(ctx, kvPassword)
	if err != nil {
		return err
	}
	if !CheckPassword(hash, current) {
		a.fail()
		return ErrBadCredentials
	}
	if len(next) < MinPasswordLen {
		return ErrWeakPassword
	}
	nh, err := HashPassword(next)
	if err != nil {
		return err
	}
	if err := a.st.SetKV(ctx, kvPassword, nh); err != nil {
		return err
	}
	return a.st.DeleteSession(ctx, "")
}

func (a *Auth) newSession(ctx context.Context) (string, error) {
	tok := randomToken(32)
	if err := a.st.CreateSession(ctx, hashToken(tok), a.now().Add(SessionTTL).Unix()); err != nil {
		return "", err
	}
	_ = a.st.PruneSessions(ctx, a.now().Unix())
	return tok, nil
}

// Valid reports whether the request carries a live session.
func (a *Auth) Valid(r *http.Request) bool {
	c, err := r.Cookie(CookieName)
	if err != nil || c.Value == "" {
		return false
	}
	exp, err := a.st.SessionExpires(r.Context(), hashToken(c.Value))
	return err == nil && exp > a.now().Unix()
}

// Logout ends the request's session.
func (a *Auth) Logout(r *http.Request) error {
	c, err := r.Cookie(CookieName)
	if err != nil {
		return nil
	}
	return a.st.DeleteSession(r.Context(), hashToken(c.Value))
}

// Cookie builds the session cookie. secure follows the request scheme, so
// plain-HTTP LAN setups still work.
func Cookie(tok string, secure bool) *http.Cookie {
	return &http.Cookie{
		Name: CookieName, Value: tok, Path: "/", HttpOnly: true, Secure: secure,
		SameSite: http.SameSiteLaxMode, MaxAge: int(SessionTTL.Seconds()),
	}
}

// ClearCookie expires the session cookie.
func ClearCookie() *http.Cookie {
	return &http.Cookie{Name: CookieName, Value: "", Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: -1}
}
