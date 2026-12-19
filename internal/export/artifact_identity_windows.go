package export

import (
	"os"
	"runtime"

	"golang.org/x/sys/windows"
)

// FileInfo.Sys on Windows omits the volume and file index. Verify the opened
// handle still describes the inspected object before recording either.
func manifestFileIdentity(info os.FileInfo, path string) (device, inode uint64, ok bool) {
	file, err := os.Open(path)
	if err != nil {
		return 0, 0, false
	}
	defer func() { _ = file.Close() }()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(opened, info) {
		return 0, 0, false
	}
	var data windows.ByHandleFileInformation
	err = windows.GetFileInformationByHandle(windows.Handle(file.Fd()), &data)
	runtime.KeepAlive(file)
	index := uint64(data.FileIndexHigh)<<32 | uint64(data.FileIndexLow)
	return uint64(data.VolumeSerialNumber), index, err == nil && data.VolumeSerialNumber != 0 && index != 0
}
