//go:build !linux && !darwin && !windows

package cache

import (
	"errors"
	"os"
)

func TouchFile(_ *os.File) error {

	return errors.ErrUnsupported
}
