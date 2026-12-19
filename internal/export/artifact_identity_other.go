//go:build !linux && !darwin && !windows

package export

import "os"

func manifestFileIdentity(os.FileInfo, string) (device, inode uint64, ok bool) {
	return 0, 0, false
}
