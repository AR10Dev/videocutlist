//go:build linux || darwin

package mcp

import (
	"fmt"
	"os"
	"syscall"
)

func nativeMediaGrantFileID(_ mediaGrantFile, info os.FileInfo) (string, bool, error) {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return "", false, nil
	}
	return fmt.Sprintf("unix:%x:%x", uint64(stat.Dev), uint64(stat.Ino)), true, nil
}
