package mediatools

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLockBundle(t *testing.T) {
	dir := t.TempDir()
	paths := Pair{filepath.Join(dir, "ffmpeg.exe"), filepath.Join(dir, "ffprobe.exe")}
	for _, path := range []string{paths.FFmpeg, paths.FFprobe} {
		if err := os.WriteFile(path, []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	release, err := lockBundle(dir, paths)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{paths.FFmpeg, paths.FFprobe} {
		if _, err := os.ReadFile(path); err != nil {
			t.Error(err)
		}
		if os.WriteFile(path, nil, 0600) == nil || os.Remove(path) == nil {
			t.Errorf("could replace %s", path)
		}
	}
	if os.Rename(dir, dir+"-moved") == nil {
		t.Error("could move the tools folder")
	}
	release()
	if err := os.Remove(paths.FFmpeg); err != nil {
		t.Fatal(err)
	}
}
