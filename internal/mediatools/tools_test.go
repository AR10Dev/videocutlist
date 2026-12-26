package mediatools

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestInputProtocol(t *testing.T) {
	if !supportsFD("Input:\r\n  fd\r\nOutput:") || supportsFD("Input:\n  fdpipe\nOutput:\n fd") {
		t.Fatal("expected fd as an input protocol, not a substring or output")
	}
}

func TestSelection(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("script fixtures require /bin/sh")
	}
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	for _, name := range []string{"ffmpeg", "ffprobe"} {
		script := "#!/bin/sh\ncase $2 in\n-version) echo " + name + " version 9.1;;\n-encoders) echo ' A aac AAC';;\n-filters) echo ' .. scale V->V';;\nesac\n"
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0755); err != nil {
			t.Fatal(err)
		}
	}
	status, err := Local(t.Context(), "")
	if err != nil || status.Source != "system" || !slices.Contains(status.Missing, "libx264") || slices.Contains(status.Missing, "aac") {
		t.Fatalf("system: %+v, %v", status, err)
	}
	if _, err := Local(t.Context(), t.TempDir()); err == nil {
		t.Fatal("invalid explicit directory fell back to PATH")
	}
	if _, err := Configured(t.Context(), Pair{"ffprobe", "ffmpeg"}); err == nil {
		t.Fatal("swapped programs accepted")
	}
	t.Setenv("PATH", t.TempDir())
	if _, err := Local(t.Context(), "system"); err == nil {
		t.Fatal("missing PATH accepted")
	}
	custom, err := Local(t.Context(), dir)
	if err != nil || custom.Source != "custom" || custom.Versions.FFprobe != "9.1" {
		t.Fatalf("custom: %+v, %v", custom, err)
	}
	// The OS resolves .. after following the link, not before it.
	if err := os.Mkdir(filepath.Join(dir, "bin"), 0700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(filepath.Join(dir, "bin"), link); err != nil {
		t.Fatal(err)
	}
	if _, err := Configured(t.Context(), Pair{link + "/../ffmpeg", custom.Paths.FFprobe}); err != nil {
		t.Fatalf("configured path redirected: %v", err)
	}
	var hashes Pair
	for path, target := range map[string]*string{custom.Paths.FFmpeg: &hashes.FFmpeg, custom.Paths.FFprobe: &hashes.FFprobe} {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		*target = fmt.Sprintf("%x", sha256.Sum256(raw))
	}
	if _, err = inspect(t.Context(), custom.Paths, hashes); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(custom.Paths.FFprobe, []byte("changed"), 0755); err != nil {
		t.Fatal(err)
	}
	if _, err = inspect(t.Context(), custom.Paths, hashes); err == nil || !strings.Contains(err.Error(), "integrity") {
		t.Fatalf("changed executable: %v", err)
	}
}
