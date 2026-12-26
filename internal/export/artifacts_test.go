package export

import (
	"io"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func TestCleanupRetainsLibraryExports(t *testing.T) {
	store := NewArtifactStore("test")
	now := time.Now()
	for _, kind := range []string{KindSourceAdjacent, KindArchive} {
		store.Put(kind, []Artifact{{Kind: kind, Expires: now}})
	}
	store.Cleanup(now.Add(time.Hour))
	if len(store.values) != 2 {
		t.Fatal("durable destinations expired with downloads")
	}
}

func TestArtifactStoreTracksOnlyOpenDownloads(t *testing.T) {
	store := NewArtifactStore("test")
	path := filepath.Join(t.TempDir(), "clip.mkv")
	if err := os.WriteFile(path, []byte("video"), 0o600); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	expires := now.Add(time.Hour)
	open := func(id string) io.Closer {
		t.Helper()
		store.Put(id, []Artifact{{Path: path, Kind: KindDownload, Expires: expires}})
		file, _, err := store.Open(id, 0, now)
		if err != nil {
			t.Fatal(err)
		}
		return file
	}
	closeFile := func(file io.Closer) {
		t.Helper()
		if err := file.Close(); err != nil {
			t.Fatal(err)
		}
	}
	first, second, other := open("job"), open("job"), open("other")
	closeFile(first)
	_ = first.Close()
	store.Cleanup(expires)
	if store.active["job"] != 1 || len(store.values["job"]) != 1 {
		t.Error("closing the first download twice lost protection for the second")
	}
	closeFile(second)
	store.Cleanup(expires)
	if len(store.active) != 1 || store.active["other"] != 1 || len(store.values["job"]) != 0 {
		t.Errorf("after last close and cleanup, expected only other to remain: %v", store.active)
	}
	closeFile(other)
	for i := range 100 {
		closeFile(open(strconv.Itoa(i)))
	}
	if len(store.active) != 0 {
		t.Errorf("retained %d idle counters", len(store.active))
	}
}
