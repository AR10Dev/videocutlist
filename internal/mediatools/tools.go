// Package mediatools validates the executables used by the local processing pipeline.
package mediatools

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"videocutlist/internal/processio"
)

type Pair struct {
	FFmpeg  string `json:"ffmpeg"`
	FFprobe string `json:"ffprobe"`
}

type Status struct {
	Source   string   `json:"source"`
	Paths    Pair     `json:"paths"`
	Versions Pair     `json:"versions"`
	Missing  []string `json:"missing"`
	release  func()
}

// The installer build pins both digests in the app, not beside the executables.
var bundledFFmpeg, bundledFFprobe string

func Bundled() bool { return bundledFFmpeg != "" && bundledFFprobe != "" }

// Release unlocks bundled files after the last job using this installation exits.
func (s *Status) Release() {
	if s != nil && s.release != nil {
		s.release()
		s.release = nil
	}
}

func Local(ctx context.Context, choice string) (Status, error) {
	switch choice {
	case "", "automatic":
		if Bundled() {
			choice = "bundled"
		} else {
			choice = "system"
		}
	case "system", "bundled":
	default:
		if !filepath.IsAbs(choice) {
			return Status{}, errors.New("choose a trusted media tools folder")
		}
	}
	source, dir := choice, ""
	var hashes Pair
	switch choice {
	case "bundled":
		app, err := os.Executable()
		if err != nil || !Bundled() {
			return Status{}, errors.New("this build has no bundled media tools")
		}
		dir = filepath.Join(filepath.Dir(app), "tools")
		hashes = Pair{bundledFFmpeg, bundledFFprobe}
	case "system":
	default:
		source, dir = "custom", choice
	}
	paths := Pair{filepath.Join(dir, "ffmpeg"), filepath.Join(dir, "ffprobe")}
	if dir != "" && runtime.GOOS == "windows" {
		paths.FFmpeg += ".exe"
		paths.FFprobe += ".exe"
	}
	var release func()
	if source == "bundled" {
		var err error
		release, err = lockBundle(dir, paths)
		if err != nil {
			return Status{}, fmt.Errorf("cannot secure bundled tools: %w", err)
		}
	}
	status, err := inspect(ctx, paths, hashes)
	status.release = release
	if err != nil {
		status.Release()
	}
	status.Source = source
	return status, err
}

// Configured respects each server path independently, including wrapper scripts.
func Configured(ctx context.Context, paths Pair) (Status, error) {
	return inspect(ctx, paths, Pair{})
}

func inspect(ctx context.Context, paths, hashes Pair) (Status, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	s := Status{Missing: []string{}}
	for _, tool := range []struct {
		name, path, hash  string
		resolved, version *string
	}{
		{"ffmpeg", paths.FFmpeg, hashes.FFmpeg, &s.Paths.FFmpeg, &s.Versions.FFmpeg},
		{"ffprobe", paths.FFprobe, hashes.FFprobe, &s.Paths.FFprobe, &s.Versions.FFprobe},
	} {
		path, err := exec.LookPath(tool.path)
		if err != nil {
			return Status{}, fmt.Errorf("%s not found or not executable", tool.name)
		}
		if !filepath.IsAbs(path) {
			// Resolve links before cleaning .. in relative wrapper paths.
			path, err = filepath.EvalSymlinks(path)
			if err != nil {
				return Status{}, err
			}
			path, err = filepath.Abs(path)
			if err != nil {
				return Status{}, err
			}
		}
		if tool.hash != "" && !matches(path, tool.hash) {
			return Status{}, fmt.Errorf("bundled %s failed integrity verification", tool.name)
		}
		*tool.resolved = path
		output, err := query(ctx, path, "-version")
		line, _, _ := strings.Cut(output, "\n")
		fields := strings.Fields(line)
		if err != nil || len(fields) < 3 || fields[0] != tool.name || fields[1] != "version" || len(fields[2]) > 80 {
			return Status{}, fmt.Errorf("%s did not report a valid version", tool.name)
		}
		*tool.version = fields[2]
		if runtime.GOOS == "windows" {
			protocols, err := query(ctx, path, "-protocols")
			if err != nil || !supportsFD(protocols) {
				return Status{}, fmt.Errorf("%s requires a recent Windows build with fd input support", tool.name)
			}
		}
	}
	for _, group := range []struct {
		flag     string
		features []string
	}{
		{"-encoders", []string{"libx264", "aac", "alac"}},
		{"-filters", []string{"scale", "pad", "fps", "select", "showinfo", "blackdetect", "silencedetect"}},
	} {
		output, err := query(ctx, s.Paths.FFmpeg, group.flag)
		if err != nil {
			return Status{}, fmt.Errorf("ffmpeg cannot list %s", group.flag[1:])
		}
		var names []string
		for line := range strings.SplitSeq(output, "\n") {
			if fields := strings.Fields(line); len(fields) > 1 {
				names = append(names, fields[1])
			}
		}
		for _, feature := range group.features {
			if !slices.Contains(names, feature) {
				s.Missing = append(s.Missing, feature)
			}
		}
	}
	return s, nil
}

func supportsFD(output string) bool {
	input, _, _ := strings.Cut(output, "Output:")
	return slices.Contains(strings.Fields(input), "fd")
}

func query(ctx context.Context, path, flag string) (string, error) {
	cmd := processio.CommandContext(ctx, path, "-hide_banner", flag)
	cmd.WaitDelay = time.Second
	out := processio.NewLimitedBuffer(256<<10, errors.New("media tools output too large"))
	cmd.Stdout = out
	err := cmd.Run()
	return out.String(), errors.Join(err, out.Err())
}

func matches(path, expected string) bool {
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	hash := sha256.New()
	_, err = io.Copy(hash, file)
	return file.Close() == nil && err == nil && fmt.Sprintf("%x", hash.Sum(nil)) == expected
}
