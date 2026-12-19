package store

import (
	"bytes"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRejectPreGooseDatabase(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "legacy.db")
	legacy, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = legacy.ExecContext(ctx, `CREATE TABLE projects (id TEXT PRIMARY KEY, revision INTEGER, document_json TEXT);
		INSERT INTO projects VALUES ('p_legacy', 2, '{"name":"Keep me"}');
		PRAGMA user_version = 10;`)
	if closeErr := legacy.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	if err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	db, err := OpenDatabase(ctx, path)
	if err == nil {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
		t.Fatal("opened a pre-Goose database")
	}
	if !strings.Contains(err.Error(), "back up the original files") || strings.Contains(err.Error(), "remove") {
		t.Fatalf("expected safe backup instructions, got %v", err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("opening an unsupported database changed its contents")
	}
}
