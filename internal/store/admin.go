package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/XAER/orbitale/internal/metrics"
)

// ErrNotFound is returned when a row does not exist.
var ErrNotFound = errors.New("not found")

// GetKV returns a stored setting, or ErrNotFound.
func (s *Store) GetKV(ctx context.Context, key string) (string, error) {
	var v string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM kv WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return v, err
}

// SetKV stores a setting.
func (s *Store) SetKV(ctx context.Context, key, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO kv (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

// CreateSession stores a session by the hash of its token.
func (s *Store) CreateSession(ctx context.Context, tokenHash string, expires int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.db.ExecContext(ctx, `INSERT INTO sessions (token_hash, expires) VALUES (?, ?)`, tokenHash, expires)
	return err
}

// SessionExpires returns a session's expiry, or ErrNotFound.
func (s *Store) SessionExpires(ctx context.Context, tokenHash string) (int64, error) {
	var exp int64
	err := s.db.QueryRowContext(ctx, `SELECT expires FROM sessions WHERE token_hash = ?`, tokenHash).Scan(&exp)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	return exp, err
}

// DeleteSession removes one session; DeleteSessions(ctx, "") removes all.
func (s *Store) DeleteSession(ctx context.Context, tokenHash string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if tokenHash == "" {
		_, err := s.db.ExecContext(ctx, `DELETE FROM sessions`)
		return err
	}
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = ?`, tokenHash)
	return err
}

// PruneSessions removes sessions that expired before now.
func (s *Store) PruneSessions(ctx context.Context, now int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE expires < ?`, now)
	return err
}

// Integration is a configured integration instance as stored. Secret
// settings are already sealed.
type Integration struct {
	ID        string         `json:"id"`
	Type      string         `json:"type"`
	Name      string         `json:"name"`
	Settings  map[string]any `json:"settings"`
	IntervalS int            `json:"intervalSeconds"`
	Enabled   bool           `json:"enabled"`
	Created   int64          `json:"created"`
	Updated   int64          `json:"updated"`
}

// Integrations lists stored integrations ordered by name.
func (s *Store) Integrations(ctx context.Context) ([]Integration, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, type, name, settings, interval_s, enabled, created, updated FROM integrations ORDER BY name, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Integration
	for rows.Next() {
		var in Integration
		var settings string
		var enabled int
		if err := rows.Scan(&in.ID, &in.Type, &in.Name, &settings, &in.IntervalS, &enabled, &in.Created, &in.Updated); err != nil {
			return nil, err
		}
		in.Enabled = enabled != 0
		if err := json.Unmarshal([]byte(settings), &in.Settings); err != nil {
			return nil, err
		}
		out = append(out, in)
	}
	return out, rows.Err()
}

// Integration returns one integration, or ErrNotFound.
func (s *Store) Integration(ctx context.Context, id string) (Integration, error) {
	all, err := s.Integrations(ctx)
	if err != nil {
		return Integration{}, err
	}
	for _, in := range all {
		if in.ID == id {
			return in, nil
		}
	}
	return Integration{}, ErrNotFound
}

// SaveIntegration inserts or replaces an integration.
func (s *Store) SaveIntegration(ctx context.Context, in Integration) error {
	settings, err := json.Marshal(in.Settings)
	if err != nil {
		return err
	}
	enabled := 0
	if in.Enabled {
		enabled = 1
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO integrations (id, type, name, settings, interval_s, enabled, created, updated)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET type = excluded.type, name = excluded.name, settings = excluded.settings,
		  interval_s = excluded.interval_s, enabled = excluded.enabled, updated = excluded.updated`,
		in.ID, in.Type, in.Name, string(settings), in.IntervalS, enabled, in.Created, in.Updated)
	return err
}

// DeleteIntegration removes an integration. Its metrics stay until
// retention removes them.
func (s *Store) DeleteIntegration(ctx context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	res, err := s.db.ExecContext(ctx, `DELETE FROM integrations WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// InsertSamples stores samples for host at ts without touching the hosts
// table (used for guest series stored under their node).
func (s *Store) InsertSamples(ctx context.Context, host string, ts int64, samples []metrics.Sample) error {
	return s.insert(ctx, host, nil, ts, samples)
}
