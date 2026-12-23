package export

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
	"videocutlist/internal/exportpolicy"
	"videocutlist/internal/fdinput"
	"videocutlist/internal/processio"
	"videocutlist/internal/projects/model"
)

func (s Service) concatToFile(ctx context.Context, workRoot *os.Root, workDirectory *os.File, segments []string, output *os.File, policy exportpolicy.Policy, preciseCuts []model.Segment) error {
	var manifest strings.Builder
	manifest.WriteString("ffconcat version 1.0\n")
	for i, segment := range segments {
		manifest.WriteString("file '" + filepath.Base(segment) + "'\n")
		if preciseCuts != nil {
			manifest.WriteString("duration " + seconds(preciseCuts[i].EndMS-preciseCuts[i].StartMS) + "\n")
		}
	}
	if err := workRoot.WriteFile("segments.ffconcat", []byte(manifest.String()), 0o600); err != nil {
		return err
	}
	args := []string{"-nostdin", "-hide_banner", "-loglevel", "error", "-y", "-f", "concat", "-safe", "1", "-i", "segments.ffconcat", "-map", "0"}
	if preciseCuts != nil {
		args = append(args, "-xerror", "-c", "copy", "-c:a", "aac")
	} else {
		args = append(args, "-c", "copy")
	}
	args = append(args, "output."+policy.Extension)
	return s.runWithOutput(ctx, nil, output, workDirectory, args, policy)
}

func (s Service) runWithOutput(ctx context.Context, source, output, directory *os.File, args []string, policy exportpolicy.Policy) error {
	if output != nil {
		if len(args) == 0 {
			return errors.New("ffmpeg output arguments are required")
		}
		outputArgs := slices.Clone(args[:len(args)-1])
		outputLabel := filepath.Base(args[len(args)-1])
		if outputLabel != "" && outputLabel != "." {
			outputArgs = append(outputArgs, "-metadata", "videocutlist-output="+outputLabel)
		}
		// faststart reopens its output for reading. With fd: this would
		// read stdin (the source) and corrupt the video.
		if policy.FastStart && runtime.GOOS != "windows" {
			outputArgs = append(outputArgs, "-movflags", "+faststart")
		}
		outputArgs = append(outputArgs, "-f", policy.Muxer)
		outputDescriptor := 3
		if source != nil {
			outputDescriptor++
		}
		args = append(outputArgs, fdinput.Path(uintptr(outputDescriptor)))
	}
	if source != nil && s.reportTime != nil {
		args = append([]string{"-progress", "pipe:2"}, args...)
	}
	cmd := s.ffmpegCommand(ctx, args...)
	if source != nil {
		if err := fdinput.Attach(cmd, source); err != nil {
			return err
		}
	}
	if runtime.GOOS == "windows" {
		if output != nil {
			cmd.Stdout = output
		}
		if directory != nil {
			cmd.Dir = directory.Name()
			opened, err := directory.Stat()
			current, statErr := os.Stat(cmd.Dir)
			if err != nil || statErr != nil || !os.SameFile(opened, current) {
				return ErrOutputUnavailable
			}
		}
	} else {
		if output != nil {
			cmd.ExtraFiles = append(cmd.ExtraFiles, output)
		}
		if directory != nil {
			cmd.Dir = fdinput.Directory(directory)
			cmd.ExtraFiles = append(cmd.ExtraFiles, directory)
		}
	}
	stderr := processio.NewLimitedBuffer(maxStderrBytes, errors.New("stderr exceeds limit"))
	cmd.Stderr = stderr
	if source != nil && s.reportTime != nil {
		cmd.Stderr = &progressWriter{stderr: stderr, report: s.reportTime}
	}
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("%w: %w", ErrCancelled, ctx.Err())
		}
		if stderr.Err() != nil {
			return fmt.Errorf("ffmpeg output exceeded limit: %w", stderr.Err())
		}
		return fmt.Errorf("ffmpeg export failed: %w", err)
	}
	if stderr.Err() != nil {
		return fmt.Errorf("ffmpeg output exceeded limit: %w", stderr.Err())
	}
	return nil
}

func (s Service) ffmpegCommand(ctx context.Context, args ...string) *exec.Cmd {
	cmd := processio.CommandContext(ctx, cmp.Or(s.FFmpegPath, "ffmpeg"), args...)
	cmd.Cancel = func() error { return terminate(cmd.Process) }
	cmd.WaitDelay = 2 * time.Second
	return cmd
}

func sourceArgument() string {
	return fdinput.Path(3)
}
