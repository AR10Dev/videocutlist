package export

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

func platformAtomicNoReplacePublicationSupported() bool { return true }

func platformPublishOpenedNoReplace(sourceDirectory, destinationDirectory *os.File, tempName, outputName string) error {
	if !validManifestName(tempName) || !validManifestName(outputName) || !filepath.IsLocal(tempName) || !filepath.IsLocal(outputName) {
		return os.ErrInvalid
	}
	name, err := windows.NewNTUnicodeString(tempName)
	if err != nil {
		return err
	}
	defer runtime.KeepAlive(sourceDirectory)
	defer runtime.KeepAlive(destinationDirectory)
	attrs := windows.OBJECT_ATTRIBUTES{
		RootDirectory: windows.Handle(sourceDirectory.Fd()),
		ObjectName:    name,
		Attributes:    windows.OBJ_CASE_INSENSITIVE,
	}
	attrs.Length = uint32(unsafe.Sizeof(attrs))
	var handle windows.Handle
	var status windows.IO_STATUS_BLOCK
	if err := windows.NtCreateFile(&handle, windows.DELETE, &attrs, &status, nil, 0,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		windows.FILE_OPEN, windows.FILE_NON_DIRECTORY_FILE|windows.FILE_OPEN_REPARSE_POINT, 0, 0); err != nil {
		return err
	}
	defer func() { _ = windows.CloseHandle(handle) }()

	// FILE_RENAME_INFORMATION with ReplaceIfExists left zero. Both names
	// are relative to opened directories, not mutable absolute paths.
	var rename struct {
		replace uint32
		root    windows.Handle
		length  uint32
		name    [maxAllocatedFilenameBytes + 1]uint16
	}
	encoded, err := windows.UTF16FromString(outputName)
	if err != nil || len(encoded) > len(rename.name) {
		return os.ErrInvalid
	}
	rename.root = windows.Handle(destinationDirectory.Fd())
	rename.length = uint32(2 * (len(encoded) - 1))
	copy(rename.name[:], encoded)
	size := uint32(unsafe.Offsetof(rename.name)) + rename.length
	err = windows.NtSetInformationFile(handle, &status, (*byte)(unsafe.Pointer(&rename)), size, windows.FileRenameInformation)
	if errors.Is(err, windows.STATUS_OBJECT_NAME_COLLISION) {
		return os.ErrExist
	}
	return err
}
