//go:build !linux && !darwin && !windows

package mcp

import "os"

func nativeMediaGrantFileID(mediaGrantFile, os.FileInfo) (string, bool, error) {
	return "", false, nil
}
