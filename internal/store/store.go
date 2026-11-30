// Package store keeps time series in SQLite at three resolutions:
// raw samples, 1-minute aggregates and 1-hour aggregates.
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/XAER/orbitale/internal/metrics"

	_ "modernc.org/sqlite" // pure-Go driver: no CGO, static binaries
)

// Resolution of a stored series.
type Resolution string

const (
	ResRaw    Resolution = "raw"
	ResMinute Resolution = "1m"
	ResHour   Resolution = "1h"
)

// Point is one value of a series. Min and Max equal Value for raw samples.
type Point struct {
	T   int64   `json:"t"`
	V   float64 `json:"v"`
	Min float64 `json:"min"`
	Max float64 `json:"max"`
}

// Series is one labelled series with its points.
type Series struct {
	Host   string            `json:"host"`
	Metric string            `json:"metric"`
	Labels map[string]string `json:"labels,omitempty"`
	Points []Point           `json:"points"`
}

// Host is a known host with its last pushed info.
type Host struct {
	Name     string           `json:"name"`
	Info     metrics.HostInfo `json:"info"`
	LastSeen int64            `json:"lastSeen"`
}

// Store wraps the SQLite database.
type Store struct {
	db *sql.DB

	mu       sync.Mutex
	seriesID map[string]int64 // host|metric|labels -> id
}

const schema = `
PRAGMA journal_mode = WAL;
PRAGMA synchronous = NORMAL;
PRAGMA busy_timeout = 5000;
CREATE TABLE IF NOT EXISTS series (
  id     INTEGER PRIMARY KEY,
  host   TEXT NOT NULL,
  metric TEXT NOT NULL,
  labels TEXT NOT NULL DEFAULT '',
  UNIQUE (host, metric, labels)
);
CREATE TABLE IF NOT EXISTS samples_raw (
  series_id INTEGER NOT NULL, ts INTEGER NOT NULL, v REAL NOT NULL,
  PRIMARY KEY (series_id, ts)
) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS samples_1m (
  series_id INTEGER NOT NULL, ts INTEGER NOT NULL,
  avg REAL NOT NULL, min REAL NOT NULL, max REAL NOT NULL, n INTEGER NOT NULL,
  PRIMARY KEY (series_id, ts)
) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS samples_1h (
  series_id INTEGER NOT NULL, ts INTEGER NOT NULL,
  avg REAL NOT NULL, min REAL NOT NULL, max REAL NOT NULL, n INTEGER NOT NULL,
  PRIMARY KEY (series_id, ts)
) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS hosts (
  name TEXT PRIMARY KEY, info TEXT NOT NULL, last_seen INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS rollup_state (
  name TEXT PRIMARY KEY, ts INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS kv (
  key TEXT PRIMARY KEY, value TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS sessions (
  token_hash TEXT PRIMARY KEY, expires INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS links (
  id         TEXT PRIMARY KEY,
  position   INTEGER NOT NULL,
  title      TEXT NOT NULL,
  url        TEXT NOT NULL,
  icon_mime  TEXT NOT NULL DEFAULT '',
  icon       BLOB,
  updated    INTEGER NOT NULL,
  size       TEXT NOT NULL DEFAULT 'm',
  new_tab    INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS integrations (
  id         TEXT PRIMARY KEY,
  type       TEXT NOT NULL,
  name       TEXT NOT NULL,
  settings   TEXT NOT NULL,
  interval_s INTEGER NOT NULL,
  enabled    INTEGER NOT NULL DEFAULT 1,
  created    INTEGER NOT NULL,
  updated    INTEGER NOT NULL
);
`

// Open opens (or creates) the database at path. Use ":memory:" in tests.
func Open(path string) (*Store, error) {
	dsn := path
	if path == ":memory:" {
		// A shared cache keeps one in-memory DB across pooled connections.
		dsn = "file::memory:?cache=shared"
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	// SQLite allows one writer at a time; a single connection avoids
	// SQLITE_BUSY under concurrent ingest and keeps WAL reads consistent.
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("init schema: %w", err)
	}
	if err := migrate(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate schema: %w", err)
	}
	return &Store{db: db, seriesID: map[string]int64{}}, nil
}

// columns added after a table first shipped; CREATE TABLE IF NOT EXISTS
// does not touch existing tables, so older databases get them here.
var columns = []struct{ table, column, def string }{
	{"links", "size", "TEXT NOT NULL DEFAULT 'm'"},
	{"links", "new_tab", "INTEGER NOT NULL DEFAULT 0"},
}

func migrate(db *sql.DB) error {
	for _, c := range columns {
		var n int
		if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info(?) WHERE name = ?`, c.table, c.column).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			if _, err := db.Exec(`ALTER TABLE ` + c.table + ` ADD COLUMN ` + c.column + ` ` + c.def); err != nil {
				return fmt.Errorf("add %s.%s: %w", c.table, c.column, err)
			}
		}
	}
	return nil
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

func (s *Store) resolveSeries(ctx context.Context, tx *sql.Tx, host, metric, labels string) (int64, error) {
	key := host + "|" + metric + "|" + labels
	if id, ok := s.seriesID[key]; ok {
		return id, nil
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT OR IGNORE INTO series (host, metric, labels) VALUES (?, ?, ?)`, host, metric, labels); err != nil {
		return 0, err
	}
	var id int64
	if err := tx.QueryRowContext(ctx,
		`SELECT id FROM series WHERE host = ? AND metric = ? AND labels = ?`, host, metric, labels).Scan(&id); err != nil {
		return 0, err
	}
	s.seriesID[key] = id
	return id, nil
}

// Insert stores one batch of samples for host at ts (unix seconds) and
// records the host info.
func (s *Store) Insert(ctx context.Context, host string, info metrics.HostInfo, ts int64, samples []metrics.Sample) error {
	return s.insert(ctx, host, &info, ts, samples)
}

func (s *Store) insert(ctx context.Context, host string, info *metrics.HostInfo, ts int64, samples []metrics.Sample) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // no-op after Commit

	stmt, err := tx.PrepareContext(ctx, `INSERT OR REPLACE INTO samples_raw (series_id, ts, v) VALUES (?, ?, ?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for _, smp := range samples {
		id, err := s.resolveSeries(ctx, tx, host, smp.Metric, metrics.LabelKey(smp.Labels))
		if err != nil {
			return err
		}
		if _, err := stmt.ExecContext(ctx, id, ts, smp.Value); err != nil {
			return err
		}
	}
	if info != nil {
		infoJSON, err := json.Marshal(info)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO hosts (name, info, last_seen) VALUES (?, ?, ?)
			 ON CONFLICT(name) DO UPDATE SET info = excluded.info, last_seen = excluded.last_seen`,
			host, string(infoJSON), ts); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		// The cached ids may refer to rows that were rolled back.
		s.seriesID = map[string]int64{}
		return err
	}
	return nil
}

// Hosts lists known hosts.
func (s *Store) Hosts(ctx context.Context) ([]Host, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT name, info, last_seen FROM hosts ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Host
	for rows.Next() {
		var h Host
		var info string
		if err := rows.Scan(&h.Name, &info, &h.LastSeen); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(info), &h.Info); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// PickResolution chooses the coarsest resolution that still gives enough
// detail for a window of the given span.
func PickResolution(span time.Duration) Resolution {
	switch {
	case span <= 6*time.Hour:
		return ResRaw
	case span <= 7*24*time.Hour:
		return ResMinute
	default:
		return ResHour
	}
}

// Query returns every series of metric on host within [from, to] (unix
// seconds), optionally filtered by exact label values. Resolution is picked
// from the span unless res is non-empty.
func (s *Store) Query(ctx context.Context, host, metric string, match map[string]string, from, to int64, res Resolution) ([]Series, error) {
	if res == "" {
		res = PickResolution(time.Duration(to-from) * time.Second)
	}
	var q string
	switch res {
	case ResRaw:
		q = `SELECT s.labels, r.ts, r.v, r.v, r.v FROM samples_raw r JOIN series s ON s.id = r.series_id
		     WHERE s.host = ? AND s.metric = ? AND r.ts BETWEEN ? AND ? ORDER BY s.labels, r.ts`
	case ResMinute:
		q = `SELECT s.labels, r.ts, r.avg, r.min, r.max FROM samples_1m r JOIN series s ON s.id = r.series_id
		     WHERE s.host = ? AND s.metric = ? AND r.ts BETWEEN ? AND ? ORDER BY s.labels, r.ts`
	case ResHour:
		q = `SELECT s.labels, r.ts, r.avg, r.min, r.max FROM samples_1h r JOIN series s ON s.id = r.series_id
		     WHERE s.host = ? AND s.metric = ? AND r.ts BETWEEN ? AND ? ORDER BY s.labels, r.ts`
	default:
		return nil, fmt.Errorf("unknown resolution %q", res)
	}
	rows, err := s.db.QueryContext(ctx, q, host, metric, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Series
	idx := map[string]int{}
	for rows.Next() {
		var labels string
		var p Point
		if err := rows.Scan(&labels, &p.T, &p.V, &p.Min, &p.Max); err != nil {
			return nil, err
		}
		i, ok := idx[labels]
		if !ok {
			lm := metrics.ParseLabelKey(labels)
			if !labelsMatch(lm, match) {
				idx[labels] = -1
				continue
			}
			out = append(out, Series{Host: host, Metric: metric, Labels: lm})
			i = len(out) - 1
			idx[labels] = i
		}
		if i < 0 {
			continue
		}
		out[i].Points = append(out[i].Points, p)
	}
	return out, rows.Err()
}

func labelsMatch(have, want map[string]string) bool {
	for k, v := range want {
		if have[k] != v {
			return false
		}
	}
	return true
}

// Rollup aggregates complete minutes and hours up to now and applies
// retention. It is idempotent and safe to call on any schedule.
func (s *Store) Rollup(ctx context.Context, now time.Time, ret Retention) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	nowS := now.Unix()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck

	// raw -> 1m, only for minutes that are over.
	minuteEnd := nowS - nowS%60
	from, err := watermark(ctx, tx, "1m", minuteEnd-int64(ret.Raw.Seconds()))
	if err != nil {
		return err
	}
	if minuteEnd > from {
		if _, err := tx.ExecContext(ctx, `
			INSERT OR REPLACE INTO samples_1m (series_id, ts, avg, min, max, n)
			SELECT series_id, ts - ts % 60, AVG(v), MIN(v), MAX(v), COUNT(*)
			FROM samples_raw WHERE ts >= ? AND ts < ? GROUP BY series_id, ts - ts % 60`, from, minuteEnd); err != nil {
			return fmt.Errorf("rollup 1m: %w", err)
		}
		if err := setWatermark(ctx, tx, "1m", minuteEnd); err != nil {
			return err
		}
	}

	// 1m -> 1h, weighted by sample count so partial minutes don't skew it.
	hourEnd := nowS - nowS%3600
	from, err = watermark(ctx, tx, "1h", hourEnd-int64(ret.Minute.Seconds()))
	if err != nil {
		return err
	}
	if hourEnd > from {
		if _, err := tx.ExecContext(ctx, `
			INSERT OR REPLACE INTO samples_1h (series_id, ts, avg, min, max, n)
			SELECT series_id, ts - ts % 3600, SUM(avg * n) / SUM(n), MIN(min), MAX(max), SUM(n)
			FROM samples_1m WHERE ts >= ? AND ts < ? GROUP BY series_id, ts - ts % 3600`, from, hourEnd); err != nil {
			return fmt.Errorf("rollup 1h: %w", err)
		}
		if err := setWatermark(ctx, tx, "1h", hourEnd); err != nil {
			return err
		}
	}

	for _, r := range []struct {
		table string
		keep  time.Duration
	}{{"samples_raw", ret.Raw}, {"samples_1m", ret.Minute}, {"samples_1h", ret.Hour}} {
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+r.table+` WHERE ts < ?`, nowS-int64(r.keep.Seconds())); err != nil {
			return fmt.Errorf("retention %s: %w", r.table, err)
		}
	}
	return tx.Commit()
}

// Retention mirrors config.Retention without importing it.
type Retention struct {
	Raw, Minute, Hour time.Duration
}

func watermark(ctx context.Context, tx *sql.Tx, name string, fallback int64) (int64, error) {
	var ts int64
	err := tx.QueryRowContext(ctx, `SELECT ts FROM rollup_state WHERE name = ?`, name).Scan(&ts)
	if err == sql.ErrNoRows {
		return fallback, nil
	}
	return ts, err
}

func setWatermark(ctx context.Context, tx *sql.Tx, name string, ts int64) error {
	_, err := tx.ExecContext(ctx,
		`INSERT INTO rollup_state (name, ts) VALUES (?, ?) ON CONFLICT(name) DO UPDATE SET ts = excluded.ts`, name, ts)
	return err
}

// DeleteHost removes a host and all its history. It returns ErrNotFound when
// the host is unknown.
func (s *Store) DeleteHost(ctx context.Context, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck
	res, err := tx.ExecContext(ctx, `DELETE FROM hosts WHERE name = ?`, name)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	for _, table := range []string{"samples_raw", "samples_1m", "samples_1h"} {
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+table+` WHERE series_id IN (SELECT id FROM series WHERE host = ?)`, name); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM series WHERE host = ?`, name); err != nil {
		return err
	}
	return tx.Commit()
}
