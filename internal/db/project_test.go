package store

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

func TestProjectHistory(t *testing.T) {
	ctx := t.Context()
	db, err := OpenDatabase(ctx, filepath.Join(t.TempDir(), "history.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	store, err := NewProjectStore(db)
	if err != nil {
		t.Fatal(err)
	}
	var saved ProjectRecord
	for i := range 27 {
		record, err := store.Save(ctx, "test", int64(i), `{"name":"test"}`)
		if err != nil {
			t.Fatal(err)
		}
		if i == 1 {
			saved = record
		}
	}
	if _, err := store.Revision(ctx, "test", 1); !errors.Is(err, ErrProjectNotFound) {
		t.Fatal(err)
	}
	if r, err := store.Revision(ctx, "test", 2); err != nil || r != saved {
		t.Fatalf("revision=%+v err=%v", r, err)
	}
	if _, err := store.Save(ctx, "test", 2, saved.DocumentJSON); !errors.Is(err, ErrRevisionConflict) {
		t.Fatal(err)
	}
}

func TestProjectSaveWhenDatabaseFull(t *testing.T) {
	ctx := t.Context()
	db, err := OpenDatabase(ctx, filepath.Join(t.TempDir(), "full.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	projects, err := NewProjectStore(db)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := projects.Save(ctx, "p_test", 0, `{"name":"original"}`)
	if err != nil {
		t.Fatal(err)
	}

	// SQLite clamps this to the current page count, so growing the row fails without filling the host disk.
	if _, err := db.ExecContext(ctx, "PRAGMA max_page_count = 1"); err != nil {
		t.Fatal(err)
	}
	large := `{"name":"` + strings.Repeat("x", 1<<20) + `"}`
	_, err = projects.Save(ctx, saved.ID, saved.Revision, large)
	if failure, ok := errors.AsType[*sqlite.Error](err); !ok || failure.Code() != sqlite3.SQLITE_FULL {
		t.Fatalf("expected SQLITE_FULL, got %v", err)
	}
	if got, err := projects.Get(ctx, saved.ID); err != nil || got != saved {
		t.Fatalf("read after failed update: got %+v, %v; want %+v", got, err, saved)
	}
	if _, err := projects.Save(ctx, saved.ID, saved.Revision, `{"name":"retry"}`); err != nil {
		t.Fatalf("retry: %v", err)
	}
}
