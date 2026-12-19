package export

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"

	"videocutlist/internal/contextio"
	"videocutlist/internal/jobs"
)

// CaptureBackupProof and RestoreOwnership must run offline, with exclusive access to the configured destinations.
func (s *ArtifactStore) CaptureBackupProof(ctx context.Context, jobs *jobs.JobsStore, destinations []Destination, logger *log.Logger) error {
	return s.updateBackupOwnership(ctx, jobs, destinations, logger, false)
}

func (s *ArtifactStore) RestoreOwnership(ctx context.Context, jobs *jobs.JobsStore, destinations []Destination, logger *log.Logger) error {
	return s.updateBackupOwnership(ctx, jobs, destinations, logger, true)
}

func (s *ArtifactStore) updateBackupOwnership(ctx context.Context, jobs *jobs.JobsStore, destinations []Destination, logger *log.Logger, restore bool) error {
	return walkArtifactDirectories(ctx, destinations, nil, func(root *os.Root, directory, path string, entry os.DirEntry) error {
		if path != directory && entry.IsDir() && strings.HasPrefix(entry.Name(), scratchPrefix) {
			return filepath.SkipDir
		}
		manifest, valid, err := readArtifactManifest(path, entry)
		if err != nil {
			return err
		}
		if !valid || manifest.InstallationID != s.installationID || len(manifest.OutputOwners) == 0 {
			if strings.HasPrefix(entry.Name(), manifestPrefix) && strings.HasSuffix(entry.Name(), ".json") {
				logger.Printf("skipped unowned or unverifiable export manifest %q", entry.Name())
			}
			return nil
		}
		_, local, err := localManifestJob(ctx, jobs, manifest)
		if err != nil {
			return err
		}
		if !local {
			logger.Printf("skipped export %q without a matching local job or batch", manifest.JobID)
			return nil
		}
		rel, err := filepath.Rel(directory, filepath.Dir(path))
		if err != nil {
			return err
		}
		parent, err := root.OpenRoot(rel)
		if err != nil {
			return err
		}
		defer func() { _ = parent.Close() }()
		for i, owner := range manifest.OutputOwners {
			if restore && owner.SHA256 == "" {
				logger.Printf("skipped export %q without backup proof", manifest.JobID)
				return nil
			}
			updated, err := backupOutputIdentity(ctx, parent, owner, restore)
			if err != nil {
				return fmt.Errorf("verify export %q: %w", manifest.JobID, err)
			}
			manifest.OutputOwners[i] = updated
		}
		// Commit only after verifying every output in this manifest.
		_, err = (preparedDestination{root: parent, path: filepath.Dir(path)}).writeManifest(".", manifest)
		if err == nil {
			logger.Printf("updated export manifest %q", manifest.JobID)
		}
		return err
	})
}

func backupOutputIdentity(ctx context.Context, root *os.Root, owner manifestOutput, restore bool) (manifestOutput, error) {
	info, err := root.Lstat(owner.Name)
	if err != nil {
		return manifestOutput{}, err
	}
	if !info.Mode().IsRegular() || !restore && !owner.matches(info, filepath.Join(root.Name(), owner.Name)) {
		return manifestOutput{}, ErrOutputUnavailable
	}
	file, err := root.Open(owner.Name)
	if err != nil {
		return manifestOutput{}, err
	}
	defer func() { _ = file.Close() }()
	opened, err := file.Stat()
	if err != nil {
		return manifestOutput{}, err
	}
	if !os.SameFile(info, opened) {
		return manifestOutput{}, ErrOutputUnavailable
	}
	hash := sha256.New()
	if _, err := io.Copy(hash, contextio.NewReader(ctx, file)); err != nil {
		return manifestOutput{}, err
	}
	sum := hex.EncodeToString(hash.Sum(nil))
	if restore && sum != owner.SHA256 {
		return manifestOutput{}, fmt.Errorf("SHA-256 proof mismatch for %q", owner.Name)
	}
	current, err := root.Lstat(owner.Name)
	if err != nil {
		return manifestOutput{}, err
	}
	if !os.SameFile(opened, current) || opened.Size() != current.Size() || !opened.ModTime().Equal(current.ModTime()) {
		return manifestOutput{}, ErrOutputUnavailable
	}
	device, inode, ok := manifestFileIdentity(current, file.Name())
	if !ok || device == 0 || inode == 0 {
		return manifestOutput{}, ErrOutputUnavailable
	}
	return manifestOutput{Name: owner.Name, Device: device, Inode: inode, SHA256: sum}, nil
}
