package export

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
)

const scratchPrefix = ".videocutlist-scratch-"

// Bind scratch to both the installation and the directory so shared roots and copied markers are safe.
func (s *ArtifactStore) scratchMarker(info os.FileInfo, path string) (string, bool) {
	if s == nil || !validManifestToken(s.installationID) {
		return "", false
	}
	device, inode, ok := manifestFileIdentity(info, path)
	return fmt.Sprintf(".owner-%s-%x-%x", s.installationID, device, inode), ok
}

func (p preparedDestination) createScratch(artifacts *ArtifactStore) (*os.Root, *os.File, string, error) {
	root, directory, name, err := p.createTempDir(scratchPrefix)
	if err != nil || artifacts == nil {
		return root, directory, name, err
	}
	info, err := directory.Stat()
	if err == nil {
		marker, ok := artifacts.scratchMarker(info, directory.Name())
		if !ok {
			err = ErrOutputUnavailable
		} else {
			err = writeScratchMarker(root, marker)
		}
	}
	if err != nil {
		_ = directory.Close()
		_ = root.Close()
		p.removeAll(name)
		return nil, nil, "", err
	}
	return root, directory, name, nil
}

func writeScratchMarker(root *os.Root, marker string) error {
	file, err := root.OpenFile(marker, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	return file.Close()
}

func (s *ArtifactStore) removeRecoveredScratch(root *os.Root, name string) (bool, error) {
	info, err := root.Lstat(name)
	// Windows reports writable directories/files as 0777/0666 regardless of ACLs.
	dirMode, markerMode := os.FileMode(0o700), os.FileMode(0o600)
	if runtime.GOOS == "windows" {
		dirMode, markerMode = 0o777, 0o666
	}
	if err != nil || !info.IsDir() || info.Mode().Perm() != dirMode {
		return false, nil
	}
	marker, ok := s.scratchMarker(info, filepath.Join(root.Name(), name))
	if !ok {
		return false, nil
	}
	work, err := root.OpenRoot(name)
	if err != nil {
		return false, nil
	}
	defer func() { _ = work.Close() }()
	opened, err := work.Stat(".")
	if err != nil || !os.SameFile(opened, info) {
		return false, nil
	}
	markerInfo, err := work.Lstat(marker)
	if err != nil || !markerInfo.Mode().IsRegular() || markerInfo.Size() != 0 || markerInfo.Mode().Perm() != markerMode {
		return false, nil
	}
	entries, err := fs.ReadDir(work.FS(), ".")
	if err != nil {
		return false, err
	}
	for _, entry := range entries {
		if entry.Name() != marker {
			if err := work.RemoveAll(entry.Name()); err != nil {
				return false, err
			}
		}
	}
	current, err := root.Lstat(name)
	if err != nil || !os.SameFile(info, current) {
		return false, nil
	}
	if err := work.Remove(marker); err != nil {
		return false, err
	}
	if err := root.Remove(name); err != nil {
		// If the parent is not writable, keep ownership evidence for the next restart.
		_ = writeScratchMarker(work, marker)
		return false, err
	}
	return true, nil
}
