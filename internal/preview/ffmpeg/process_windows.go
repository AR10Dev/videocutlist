package ffmpeg

import (
	"os"
	"os/exec"
	"syscall"
	"time"
)

func configureProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
}

func stopProcess(process *os.Process, _ time.Duration, _ <-chan struct{}) {
	_ = process.Kill()
}
