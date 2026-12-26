package processio

import (
	"context"
	"os/exec"
	"syscall"
)

// CommandContext keeps background media workers from opening console windows.
func CommandContext(ctx context.Context, path string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd
}
