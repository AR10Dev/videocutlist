//go:build linux || darwin

package cache

import (
	"os"

	"golang.org/x/sys/unix"
)

func TouchFile(f *os.File) error {
	return unix.Futimes(int(f.Fd()), nil)
}
