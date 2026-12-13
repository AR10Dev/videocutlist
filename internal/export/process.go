package export

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"time"
	"videocutlist/internal/exportpolicy"
	"videocutlist/internal/fdinput"
	"videocutlist/internal/processio"
)

func (s Service) concatToFile(ctx context.Context, workRoot *os.Root, workDirectory *os.File, segments []string, output *os.File, policy exportpolicy.Policy) error {
	manifest := "ffconcat version 1.0\n"
	for _, segment := range segments {
		manifest += "file '" + filepath.Base(segment) + "'\n"
	}
	if err := workRoot.WriteFile("segments.ffconcat", []byte(manifest), 0o600); err != nil {
		return err
	}
	args := []string{"-nostdin", "-hide_banner", "-loglevel", "error", "-y", "-f", "concat", "-safe", "1", "-i", "segments.ffconcat", "-c", "copy", "output." + policy.Extension}
	return s.runWithOutput(ctx, nil, output, workDirectory, args, policy)
}

func (s Service) runWithOutput(ctx context.Context, source, output, directory *os.File, args []string, policy exportpolicy.Policy) error {
	args = slices.Clone(args)
	extraFiles := make([]*os.File, 0, 3)
	if source != nil {
		extraFiles = append(extraFiles, source)
	}
	if output != nil {
		extraFiles = append(extraFiles, output)
		if len(args) == 0 {
			return errors.New("ffmpeg output arguments are required")
		}
		outputArgs := slices.Clone(args[:len(args)-1])
		outputLabel := filepath.Base(args[len(args)-1])
		if outputLabel != "" && outputLabel != "." {
			outputArgs = append(outputArgs, "-metadata", "videocutlist-output="+outputLabel)
		}
		if policy.FastStart {
			outputArgs = append(outputArgs, "-movflags", "+faststart")
		}
		outputArgs = append(outputArgs, "-f", policy.Muxer)
		outputDescriptor := 3 + len(extraFiles) - 1
		args = append(outputArgs, fdinput.Path(uintptr(outputDescriptor)))
	}
	if directory != nil {
		extraFiles = append(extraFiles, directory)
	}
	cmd := s.ffmpegCommand(ctx, args...)
	if directory != nil {
		cmd.Dir = fdinput.Directory(directory)
	}
	cmd.ExtraFiles = extraFiles
	stderr := processio.NewLimitedBuffer(maxStderrBytes, errors.New("stderr exceeds limit"))
	cmd.Stderr = stderr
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
	cmd := exec.CommandContext(ctx, cmp.Or(s.FFmpegPath, "ffmpeg"), args...)
	cmd.Cancel = func() error { return terminate(cmd.Process) }
	cmd.WaitDelay = 2 * time.Second
	return cmd
}

func sourceArgument() string {
	return fdinput.Path(3)
}
