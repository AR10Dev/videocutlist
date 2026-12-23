package store

import (
	"errors"
	"fmt"
	"path/filepath"
	"testing"

	"videocutlist/internal/library/media/index"
)

func newSearchStore(t testing.TB) *MediaStore {
	ctx := t.Context()
	db, err := OpenDatabase(ctx, filepath.Join(t.TempDir(), "search.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	media, err := NewMediaStore(db)
	if err != nil {
		t.Fatal(err)
	}
	return media
}

func BenchmarkCatalogSearch(b *testing.B) {
	media := newSearchStore(b)
	records := make([]index.Record, 10000)
	for i := range records {
		id := fmt.Sprintf("%05d", i)
		records[i] = index.Record{Media: index.Media{ID: id}, RelativePath: "season/clip-" + id + ".mp4"}
	}
	ctx := b.Context()
	if err := media.Sync(ctx, "lib", records); err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			page, next, err := media.Search(ctx, "clip-0", "mp4", "name", "", 100)
			if err != nil || len(page) != 100 || next == "" || page[99].ID != "00099" {
				b.Errorf("catalog page: %d records, cursor %q, err %v", len(page), next, err)
				return
			}
		}
	})
}

func TestCatalogSearch(t *testing.T) {
	ctx := t.Context()
	media := newSearchStore(t)
	records := []index.Record{
		{Media: index.Media{ID: "a", SizeBytes: 42, MtimeNS: 10}, RelativePath: "nested/Été.mp4"},
		{Media: index.Media{ID: "b", SizeBytes: 42, MtimeNS: 20}, RelativePath: "Été.mp4"},
		{Media: index.Media{ID: "c", SizeBytes: 80, MtimeNS: 30}, RelativePath: "Été.MOV"},
	}
	if err := media.Sync(ctx, "lib", records); err != nil {
		t.Fatal(err)
	}
	first, after, err := media.List(ctx, "", 1)
	if err != nil || len(first) != 1 || after != "a" || first[0].RootAlias != "lib" || first[0].Name != "Été.mp4" {
		t.Fatalf("first page=%v cursor=%s err=%v", first, after, err)
	}
	rest, end, err := media.List(ctx, after, 2)
	if err != nil || len(rest) != 2 || rest[0].ID != "b" || end != "" {
		t.Fatalf("last page=%v cursor=%s err=%v", rest, end, err)
	}
	folders, files, next, err := media.Browse(ctx, "", "", 1)
	if err != nil || len(folders) != 1 || len(files) != 1 || files[0].ID != "b" || next != "b" {
		t.Fatalf("folders=%v files=%v cursor=%s err=%v", folders, files, next, err)
	}
	for _, sort := range []string{"name", "size", "newest", "duration"} {
		page, cursor, err := media.Search(ctx, "ÉTÉ", "MP4", sort, "", 1)
		if err != nil || len(page) != 1 || cursor == "" {
			t.Fatalf("%s: page=%v cursor=%s err=%v", sort, page, cursor, err)
		}
		next, end, err := media.Search(ctx, "été", "mp4", sort, cursor, 1)
		if err != nil || len(next) != 1 || end != "" || page[0].ID == next[0].ID || next[0].ID == "c" || page[0].ID == "c" {
			t.Fatalf("%s: next=%v end=%s err=%v", sort, next, end, err)
		}
		if _, _, err := media.Search(ctx, "", "", sort, cursor, 1); !errors.Is(err, ErrInvalidMediaSearch) {
			t.Fatalf("invalid cursor scope: %v", err)
		}
	}
}
