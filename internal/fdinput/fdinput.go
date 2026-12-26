package fdinput

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
)

// Attach passes an already verified file, never its potentially replaced name.
func Attach(cmd *exec.Cmd, source *os.File) error {
	if runtime.GOOS == "windows" {
		return attachStdin(cmd, source)
	}
	cmd.ExtraFiles = append(cmd.ExtraFiles, source)
	return nil
}

// Windows has no ExtraFiles. FFmpeg's fd: protocol keeps regular stdin seekable,
// unlike pipe:0. A repeated probe inherits the previous child's file position.
func attachStdin(cmd *exec.Cmd, source *os.File) error {
	if _, err := source.Seek(0, io.SeekStart); err != nil {
		return fmt.Errorf("rewind media input: %w", err)
	}
	cmd.Stdin = source
	return nil
}

func Path(fd uintptr) string {
	if runtime.GOOS == "windows" {
		return "fd:"
	}
	switch runtime.GOOS {
	case "linux":
		return fmt.Sprintf("/proc/self/fd/%d", fd)
	case "darwin":
		return fmt.Sprintf("/dev/fd/%d", fd)
	default:
		return fmt.Sprintf("pipe:%d", fd)
	}
}

func Directory(file *os.File) string {
	if file == nil {
		return ""
	}
	switch runtime.GOOS {
	case "linux":
		return fmt.Sprintf("/proc/self/fd/%d", file.Fd())
	case "darwin":
		return fmt.Sprintf("/dev/fd/%d", file.Fd())
	default:
		return ""
	}
}
