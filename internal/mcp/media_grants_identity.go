package mcp

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
)

type mediaGrantFile interface {
	io.ReadCloser
	io.ReadSeeker
	Stat() (os.FileInfo, error)
	Fd() uintptr
}

type mediaGrantFileSnapshot struct {
	ID    string
	Size  int64
	Mtime int64
	Mode  int64
}

func snapshotMediaGrantFile(file mediaGrantFile) (mediaGrantFileSnapshot, error) {
	info, err := file.Stat()
	if err != nil {
		return mediaGrantFileSnapshot{}, err
	}
	if !info.Mode().IsRegular() || info.Size() <= 0 {
		return mediaGrantFileSnapshot{}, errors.New("media grant artifact is not a non-empty regular file")
	}
	id, ok, err := nativeMediaGrantFileID(file, info)
	if err != nil {
		return mediaGrantFileSnapshot{}, err
	}
	if !ok {
		// shortcut: non-native file IDs require rehashing the artifact, upgrade when the platform exposes stable file IDs.
		position, err := file.Seek(0, io.SeekCurrent)
		if err != nil {
			return mediaGrantFileSnapshot{}, err
		}
		if _, err := file.Seek(0, io.SeekStart); err != nil {
			return mediaGrantFileSnapshot{}, err
		}
		hash := sha256.New()
		if _, err := io.Copy(hash, file); err != nil {
			return mediaGrantFileSnapshot{}, err
		}
		if _, err := file.Seek(position, io.SeekStart); err != nil {
			return mediaGrantFileSnapshot{}, err
		}
		id = "sha256:" + hex.EncodeToString(hash.Sum(nil))
	}
	return mediaGrantFileSnapshot{ID: id, Size: info.Size(), Mtime: info.ModTime().UnixNano(), Mode: int64(info.Mode())}, nil
}

func snapshotPreviewGrantFile(file mediaGrantFile) (mediaGrantFileSnapshot, error) {
	snapshot, err := snapshotMediaGrantFile(file)
	if err != nil {
		return mediaGrantFileSnapshot{}, err
	}
	position, err := file.Seek(0, io.SeekCurrent)
	if err != nil {
		return mediaGrantFileSnapshot{}, err
	}
	start, err := file.Seek(0, io.SeekStart)
	if err != nil {
		return mediaGrantFileSnapshot{}, err
	}
	if start != 0 {
		return mediaGrantFileSnapshot{}, errors.New("media grant preview did not seek to start")
	}
	hash := sha256.New()
	read, readErr := io.Copy(hash, file)
	restored, seekErr := file.Seek(position, io.SeekStart)
	if readErr != nil {
		return mediaGrantFileSnapshot{}, readErr
	}
	if seekErr != nil {
		return mediaGrantFileSnapshot{}, seekErr
	}
	if restored != position || read != snapshot.Size {
		return mediaGrantFileSnapshot{}, errors.New("media grant preview changed while snapshotting")
	}
	snapshot.ID += ":sha256:" + hex.EncodeToString(hash.Sum(nil))
	snapshot.Mtime = 0
	return snapshot, nil
}

func matchesPreviewGrantFile(file mediaGrantFile, expected mediaGrantFileSnapshot) bool {
	actual, err := snapshotPreviewGrantFile(file)
	return err == nil && actual == expected
}

func matchesMediaGrantFile(file mediaGrantFile, expected mediaGrantFileSnapshot) bool {
	actual, err := snapshotMediaGrantFile(file)
	return err == nil && actual == expected
}
