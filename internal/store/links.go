package store

import (
	"context"
	"database/sql"
	"errors"
)

// Link is a quick link shown on the dashboard.
type Link struct {
	ID       string `json:"id"`
	Position int    `json:"position"`
	Title    string `json:"title"`
	URL      string `json:"url"`
	// Size of the tile: "s", "m" or "l".
	Size string `json:"size"`
	// NewTab opens the link in a new tab; by default it opens in the same one.
	NewTab bool `json:"newTab"`
	// HasIcon is true when an icon image is stored for the link.
	HasIcon bool  `json:"hasIcon"`
	Updated int64 `json:"updated"`
}

// Links lists quick links in display order, without icon bytes.
func (s *Store) Links(ctx context.Context) ([]Link, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, position, title, url, size, new_tab, icon_mime <> '' AND icon IS NOT NULL, updated FROM links ORDER BY position, title`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Link{}
	for rows.Next() {
		var l Link
		if err := rows.Scan(&l.ID, &l.Position, &l.Title, &l.URL, &l.Size, &l.NewTab, &l.HasIcon, &l.Updated); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// LinkIcon returns a link's icon and its MIME type, or ErrNotFound.
func (s *Store) LinkIcon(ctx context.Context, id string) (mime string, data []byte, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT icon_mime, icon FROM links WHERE id = ? AND icon IS NOT NULL AND icon_mime <> ''`, id).Scan(&mime, &data)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil, ErrNotFound
	}
	return mime, data, err
}

// IconUpdate says what to do with a link's icon on save.
type IconUpdate struct {
	Keep bool // leave the stored icon as it is
	Mime string
	Data []byte // nil with Keep false clears the icon
}

// SaveLink inserts or updates a link. New links go to the end.
func (s *Store) SaveLink(ctx context.Context, l Link, icon IconUpdate) error {
	if l.Size == "" {
		l.Size = "m"
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck
	var exists bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM links WHERE id = ?)`, l.ID).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(position), -1) + 1 FROM links`).Scan(&l.Position); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO links (id, position, title, url, size, new_tab, updated) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			l.ID, l.Position, l.Title, l.URL, l.Size, l.NewTab, l.Updated); err != nil {
			return err
		}
	} else if _, err := tx.ExecContext(ctx, `UPDATE links SET title = ?, url = ?, size = ?, new_tab = ?, updated = ? WHERE id = ?`, l.Title, l.URL, l.Size, l.NewTab, l.Updated, l.ID); err != nil {
		return err
	}
	if !icon.Keep {
		if _, err := tx.ExecContext(ctx, `UPDATE links SET icon_mime = ?, icon = ? WHERE id = ?`, icon.Mime, icon.Data, l.ID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// DeleteLink removes a link.
func (s *Store) DeleteLink(ctx context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	res, err := s.db.ExecContext(ctx, `DELETE FROM links WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// ReorderLinks sets positions from the order of ids. Ids not listed keep
// their relative order after the listed ones.
func (s *Store) ReorderLinks(ctx context.Context, ids []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck
	if _, err := tx.ExecContext(ctx, `UPDATE links SET position = position + 1000000`); err != nil {
		return err
	}
	for i, id := range ids {
		if _, err := tx.ExecContext(ctx, `UPDATE links SET position = ? WHERE id = ?`, i, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}
