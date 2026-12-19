//go:build !windows

package assets

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"testing"
)

func TestRunCanceledDuringAssetGeneration(t *testing.T) {
	ready, signal, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := errors.Join(ready.Close(), signal.Close()); err != nil {
			t.Error(err)
		}
	}()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go func() {
		if _, err := ready.Read(make([]byte, 1)); err == nil {
			cancel()
		}
	}()
	// Signal on the inherited media descriptor only after writing partial output.
	out, err := run(ctx, "sh", signal, []string{"-c", "printf partial; printf x >&3; exec sleep 5"}, 64)
	if !errors.Is(err, context.Canceled) || out != nil {
		t.Fatalf("interrupted asset: output=%q err=%v", out, err)
	}
}

func TestRunPreservesAssetFailure(t *testing.T) {
	_, err := run(t.Context(), "sh", os.Stdin, []string{"-c", "exit 7"}, 64)
	if exit, ok := errors.AsType[*exec.ExitError](err); !ok || exit.ExitCode() != 7 {
		t.Fatalf("expected process failure: %v", err)
	}
}
