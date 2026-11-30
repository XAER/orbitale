package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
)

func TestMigrateAddsLinkSize(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	// The links table as it shipped before tile sizes.
	if _, err := db.Exec(`CREATE TABLE links (id TEXT PRIMARY KEY, position INTEGER NOT NULL, title TEXT NOT NULL, url TEXT NOT NULL,
		icon_mime TEXT NOT NULL DEFAULT '', icon BLOB, updated INTEGER NOT NULL);
		INSERT INTO links (id, position, title, url, updated) VALUES ('a', 0, 'Old', 'http://old.lan', 1);`); err != nil {
		t.Fatal(err)
	}
	db.Close()

	for range 2 { // the second open must not try to add the column again
		s, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		links, err := s.Links(context.Background())
		s.Close()
		if err != nil || len(links) != 1 || links[0].Size != "m" {
			t.Fatalf("links after migration: %+v %v", links, err)
		}
	}
}
