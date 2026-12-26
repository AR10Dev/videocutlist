package fdinput

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestSeekableStdin(t *testing.T) {
	// MP4 with its index at the end requires a backwards seek.
	for _, tool := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " not installed")
		}
		output, err := exec.CommandContext(t.Context(), tool, "-protocols").Output()
		if err != nil || !slices.Contains(strings.Fields(string(output)), "fd") {
			t.Skip(tool + " has no fd protocol")
		}
	}
	path := filepath.Join(t.TempDir(), "seekable.mp4")
	if out, err := exec.CommandContext(t.Context(), "ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=64x64:d=3", "-c:v", "mpeg4", path).CombinedOutput(); err != nil {
		t.Fatalf("fixture: %v: %s", err, out)
	}
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	probe := exec.CommandContext(t.Context(), "ffprobe", "-v", "error", "-show_entries", "format=duration", "fd:")
	if err := attachStdin(probe, file); err != nil {
		t.Fatal(err)
	}
	if out, err := probe.Output(); err != nil || !strings.Contains(string(out), "duration=3.") {
		t.Fatalf("probe failed: %v: %s", err, out)
	}
	for range 2 {
		if _, err := file.Seek(0, io.SeekEnd); err != nil {
			t.Fatal(err)
		}
		cmd := exec.CommandContext(t.Context(), "ffmpeg", "-v", "error", "-nostdin", "-ss", "2", "-i", "fd:", "-frames:v", "1", "-pix_fmt", "gray", "-f", "rawvideo", "pipe:1")
		if err := attachStdin(cmd, file); err != nil {
			t.Fatal(err)
		}
		if output, err := cmd.Output(); err != nil || len(output) != 64*64 {
			t.Fatalf("seek: %v, got %d bytes", err, len(output))
		}
	}
}
