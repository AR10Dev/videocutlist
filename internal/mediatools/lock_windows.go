package mediatools

import (
	"errors"

	"golang.org/x/sys/windows"
)

// Deny writes and renames from before hashing until workspace shutdown.
func lockBundle(dir string, paths Pair) (func(), error) {
	var handles []windows.Handle
	release := func() {
		for _, h := range handles {
			_ = windows.CloseHandle(h)
		}
	}
	for _, path := range []string{dir, paths.FFmpeg, paths.FFprobe} {
		name, err := windows.UTF16PtrFromString(path)
		if err != nil {
			release()
			return nil, err
		}
		h, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil,
			windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
		if err != nil {
			release()
			return nil, err
		}
		handles = append(handles, h)
		var info windows.ByHandleFileInformation
		if windows.GetFileInformationByHandle(h, &info) != nil || info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
			release()
			return nil, errors.New("expected original files in the installed tools folder")
		}
	}
	return release, nil
}
