package fdinput

import (
	"fmt"
	"os"
	"runtime"
)

func Path(fd uintptr) string {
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
