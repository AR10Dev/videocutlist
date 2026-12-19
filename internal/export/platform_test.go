//go:build linux || darwin || windows

package export

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"videocutlist/internal/projects/model"
)

func TestPlatformExportStorage(t *testing.T) {
	store := NewArtifactStore("test-install")
	dest, err := prepareDestination(Destination{Kind: KindDownload, Root: t.TempDir()}, nil, "", SourceLocation{})
	if err != nil {
		t.Fatal(err)
	}
	defer dest.close()
	root, dir, scratch, err := dest.createScratch(store)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close(); _ = dir.Close() }()
	const name = "film-音.mp4"
	if err := root.WriteFile(name, []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	info, err := root.Stat(name)
	if err != nil {
		t.Fatal(err)
	}
	device, inode, ok := manifestFileIdentity(info, filepath.Join(root.Name(), name))
	if !ok {
		t.Fatal("missing file identity")
	}
	if err := dest.publishFrom(dir, name, name); err != nil {
		t.Fatal(err)
	}
	if err := root.WriteFile(name, []byte("replacement"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := dest.publishFrom(dir, name, name); !errors.Is(err, os.ErrExist) {
		t.Fatalf("collision: %v", err)
	}
	path := filepath.Join(dest.path, name)
	if !manifestOutputOwned(path, manifestOutput{Name: name, Device: device, Inode: inode}) {
		t.Fatal("lost ownership after rename")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "original" {
		t.Fatalf("overwritten: %s, %v", data, err)
	}
	_ = dir.Close()
	_ = root.Close()
	if removed, err := store.removeRecoveredScratch(dest.root, scratch); !removed || err != nil {
		t.Fatalf("scratch cleanup: %v %v", removed, err)
	}
}

func TestPlatformArchiveLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "archive.lock")
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	unlock, err := acquireBatchArchiveLock(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	busy, stop := context.WithTimeout(ctx, 50*time.Millisecond)
	defer stop()
	_, err = acquireBatchArchiveLock(busy, path)
	unlock()
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("second acquisition: %v", err)
	}
	unlock, err = acquireBatchArchiveLock(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	unlock()
}

func TestPlatformFFmpegExport(t *testing.T) {
	if os.Getenv("VCL_TEST_FFMPEG") != "1" {
		t.Skip("set VCL_TEST_FFMPEG=1 with FFmpeg and FFprobe installed")
	}
	input := filepath.Join(t.TempDir(), "sample file.mp4")
	if out, err := exec.CommandContext(t.Context(), "ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=128x96:duration=4", "-c:v", "libx264", input).CombinedOutput(); err != nil {
		t.Fatalf("fixture: %v: %s", err, out)
	}
	source, err := os.Open(input)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = source.Close() }()
	service := Service{OutputDir: t.TempDir(), Artifacts: NewArtifactStore("desktop")}
	document := model.Document{Items: []model.ProjectItem{{Segments: []model.Segment{{StartMS: 2000, EndMS: 3000}, {StartMS: 0, EndMS: 1000}}}}}
	for _, mode := range []string{"merge", "separate"} {
		result, err := service.Run(t.Context(), source, document, Request{Mode: mode, JobID: "job_" + mode, CutStrategy: "precise_reencode", Container: "mp4"})
		if err != nil {
			t.Fatalf("%s: %v", mode, err)
		}
		names := result.OutputNames
		if mode == "merge" {
			names = []string{result.OutputName}
		} else if len(names) != 2 {
			t.Fatalf("missing outputs: %+v", result)
		}
		for _, name := range names {
			out, err := exec.CommandContext(t.Context(), "ffmpeg", "-v", "error", "-xerror", "-i", filepath.Join(service.OutputDir, name), "-f", "null", "-").CombinedOutput()
			if err != nil {
				t.Fatalf("%s: %v: %s", name, err, out)
			}
		}
	}
	files, err := os.ReadDir(service.OutputDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if strings.HasPrefix(f.Name(), scratchPrefix) {
			t.Fatal("scratch leaked")
		}
	}
}
