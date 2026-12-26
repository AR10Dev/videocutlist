//go:build !windows

package processio

import (
	"context"
	"os/exec"
)

func CommandContext(ctx context.Context, path string, args ...string) *exec.Cmd {
	return exec.CommandContext(ctx, path, args...)
}
