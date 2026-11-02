//go:build windows

package mcp

import (
	"fmt"
	"os"

	"golang.org/x/sys/windows"
)

func nativeMediaGrantFileID(file mediaGrantFile, _ os.FileInfo) (string, bool, error) {
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(windows.Handle(file.Fd()), &info); err != nil {
		return "", false, err
	}
	index := uint64(info.FileIndexHigh)<<32 | uint64(info.FileIndexLow)
	return fmt.Sprintf("windows:%x:%x", info.VolumeSerialNumber, index), true, nil
}
