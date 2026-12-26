//go:build !windows

package mediatools

import "errors"

func lockBundle(string, Pair) (func(), error) {
	return nil, errors.New("bundled tools are only supported on Windows")
}
