package installation

import (
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"testing"

	store "videocutlist/internal/db"
)

func TestIdentityPersistsAndCanBeResetOnDatabaseClone(t *testing.T) {
	directory := t.TempDir()
	sourcePath := filepath.Join(directory, "source.db")
	sourceDB, err := store.OpenDatabase(t.Context(), sourcePath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := sourceDB.Close(); err != nil {
			t.Errorf("close source database: %v", err)
		}
	})
	sourceStore, err := store.NewInstallationStore(sourceDB)
	if err != nil {
		t.Fatal(err)
	}
	source, err := NewService(sourceStore)
	if err != nil {
		t.Fatal(err)
	}
	identity, err := source.ID(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^inst_[A-Za-z0-9_-]{32}$`).MatchString(identity) {
		t.Fatalf("identity is not opaque random data: %q", identity)
	}
	if err := sourceDB.Close(); err != nil {
		t.Fatal(err)
	}

	clonePath := filepath.Join(directory, "clone.db")
	database, err := os.ReadFile(sourcePath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(clonePath, database, 0o600); err != nil {
		t.Fatal(err)
	}
	cloneDB, err := store.OpenDatabase(t.Context(), clonePath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := cloneDB.Close(); err != nil {
			t.Errorf("close clone database: %v", err)
		}
	})
	cloneStore, err := store.NewInstallationStore(cloneDB)
	if err != nil {
		t.Fatal(err)
	}
	clone, err := NewService(cloneStore)
	if err != nil {
		t.Fatal(err)
	}
	clonedIdentity, err := clone.ID(t.Context())
	if err != nil || clonedIdentity != identity {
		t.Fatalf("identity in database clone = %q, %v; want copied identity %q", clonedIdentity, err, identity)
	}

	reidentified, err := clone.Reidentify(t.Context())
	if err != nil || reidentified == identity {
		t.Fatalf("reidentified clone = %q, %v; want a different identity", reidentified, err)
	}
	if err := cloneDB.Close(); err != nil {
		t.Fatal(err)
	}

	cloneDB, err = store.OpenDatabase(t.Context(), clonePath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := cloneDB.Close(); err != nil {
			t.Errorf("close reopened clone database: %v", err)
		}
	})
	cloneStore, err = store.NewInstallationStore(cloneDB)
	if err != nil {
		t.Fatal(err)
	}
	clone, err = NewService(cloneStore)
	if err != nil {
		t.Fatal(err)
	}
	persistedClone, err := clone.ID(t.Context())
	if err != nil || persistedClone != reidentified {
		t.Fatalf("identity after reopening reset clone = %q, %v; want %q", persistedClone, err, reidentified)
	}

	sourceDB, err = store.OpenDatabase(t.Context(), sourcePath)
	if err != nil {
		t.Fatal(err)
	}
	sourceStore, err = store.NewInstallationStore(sourceDB)
	if err != nil {
		t.Fatal(err)
	}
	source, err = NewService(sourceStore)
	if err != nil {
		t.Fatal(err)
	}
	persistedSource, err := source.ID(t.Context())
	if err != nil || persistedSource != identity {
		t.Fatalf("identity in source after clone reset = %q, %v; want %q", persistedSource, err, identity)
	}
}

func TestConcurrentIdentityCreationReturnsOnePersistentIdentity(t *testing.T) {
	db, err := store.OpenDatabase(t.Context(), filepath.Join(t.TempDir(), "installation.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	db.SetMaxOpenConns(8)
	storage, err := store.NewInstallationStore(db)
	if err != nil {
		t.Fatal(err)
	}
	service, err := NewService(storage)
	if err != nil {
		t.Fatal(err)
	}

	const callers = 32
	identities := make(chan string, callers)
	errors := make(chan error, callers)
	var wait sync.WaitGroup
	for range callers {
		wait.Go(func() {
			identity, err := service.ID(t.Context())
			if err != nil {
				errors <- err
				return
			}
			identities <- identity
		})
	}
	wait.Wait()
	close(identities)
	close(errors)
	for err := range errors {
		t.Fatal(err)
	}
	var expected string
	for identity := range identities {
		if expected == "" {
			expected = identity
		}
		if identity != expected {
			t.Fatalf("concurrent identity = %q, want %q", identity, expected)
		}
	}
	if expected == "" {
		t.Fatal("no identity created")
	}
}
