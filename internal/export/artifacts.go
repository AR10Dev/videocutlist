package export

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"videocutlist/internal/exportpolicy"
	jobs "videocutlist/internal/jobs"
	jobqueue "videocutlist/internal/jobs/model"
	"videocutlist/internal/library/media/probe"
)

var ErrOutputUnavailable = errors.New("export output unavailable")

type Artifact struct {
	Path, Name, Kind string
	Expires          time.Time
}
type ArtifactStore struct {
	installationID string
	mu             sync.Mutex
	values         map[string][]Artifact
	active         map[string]int
	manifests      map[string]string
	outputs        map[string]manifestOutput
	registered     map[string][]manifestOutput
}

func NewArtifactStore(installationID string) *ArtifactStore {
	return &ArtifactStore{
		installationID: installationID,
		values:         make(map[string][]Artifact), active: make(map[string]int),
		manifests: make(map[string]string), registered: make(map[string][]manifestOutput),
		outputs: make(map[string]manifestOutput),
	}
}

const (
	manifestPrefix           = ".videocutlist-export-"
	manifestArchiveContainer = "zip"
)

type manifestOutput struct {
	Name   string `json:"name"`
	Device uint64 `json:"device,omitzero"`
	Inode  uint64 `json:"inode,omitzero"`
	SHA256 string `json:"sha256,omitempty"`
}

func (o manifestOutput) hasIdentity() bool {
	return o.Device != 0 && o.Inode != 0
}

type artifactManifest struct {
	InstallationID string           `json:"installationId,omitempty"`
	JobID          string           `json:"jobId"`
	OutputNames    []string         `json:"outputNames"`
	OutputOwners   []manifestOutput `json:"outputOwners,omitempty"`
	Kind           string           `json:"kind"`
	DestinationID  string           `json:"destinationId,omitempty"`
	Container      string           `json:"container,omitempty"`
	Expires        string           `json:"expires"`
	Result         *Result          `json:"result,omitempty"`
}

func manifestContainer(outputNames []string, containers ...string) (string, error) {
	if len(containers) > 1 {
		return "", errors.New("multiple artifact containers")
	}
	requested := ""
	if len(containers) == 1 {
		requested = strings.ToLower(containers[0])
	}
	container := requested
	var policy exportpolicy.Policy
	var ok bool
	if container == "" && len(outputNames) > 0 {
		if inferred, inferredOK := exportpolicy.ForFilename(outputNames[0]); inferredOK {
			policy = inferred
			container = policy.Name
			ok = true
		} else if strings.EqualFold(filepath.Ext(outputNames[0]), "."+manifestArchiveContainer) {
			container = manifestArchiveContainer
			ok = true
		}
	} else if container == manifestArchiveContainer {
		ok = true
	} else {
		policy, ok = exportpolicy.For(container)
		if ok {
			container = policy.Name
		}
	}
	if !ok {
		return "", errors.New("unsupported artifact container")
	}
	for _, name := range outputNames {
		if !validManifestName(name) {
			return "", errors.New("invalid artifact name")
		}
		if container == manifestArchiveContainer {
			if !strings.EqualFold(filepath.Ext(name), ".zip") {
				return "", errors.New("artifact container does not match output name")
			}
			continue
		}
		inferred, inferredOK := exportpolicy.ForFilename(name)
		if !inferredOK || inferred.Name != container {
			return "", errors.New("artifact container does not match output name")
		}
	}
	return container, nil
}
func validManifestToken(value string) bool {
	if value == "" || filepath.Base(value) != value || strings.Contains(value, "..") {
		return false
	}
	for _, r := range value {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '-' && r != '_' {
			return false
		}
	}
	return true
}

func validManifestOwner(value string) bool {
	return validManifestToken(value)
}

func validManifestName(name string) bool {
	if name == "" || name == "." || name == ".." || len(name) > 255 || filepath.Base(name) != name || strings.Contains(name, "..") {
		return false
	}
	for _, r := range name {
		if r == '/' || r == '\\' || r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

func isBatchManifest(manifest artifactManifest) bool {
	return manifest.Container == manifestArchiveContainer
}

func manifestEntries(manifest artifactManifest) []manifestOutput {
	if len(manifest.OutputOwners) > 0 {
		return slices.Clone(manifest.OutputOwners)
	}
	entries := make([]manifestOutput, len(manifest.OutputNames))
	for i, name := range manifest.OutputNames {
		entries[i] = manifestOutput{Name: name}
	}
	return entries
}

func manifestNames(manifest artifactManifest) []string {
	entries := manifestEntries(manifest)
	names := make([]string, len(entries))
	for i, entry := range entries {
		names[i] = entry.Name
	}
	return names
}

func validManifestEntries(manifest artifactManifest) bool {
	if len(manifest.OutputNames) == 0 {
		return false
	}
	if len(manifest.OutputOwners) == 0 {
		return true
	}
	if len(manifest.OutputOwners) != len(manifest.OutputNames) {
		return false
	}
	for i, entry := range manifest.OutputOwners {
		if entry.Name != manifest.OutputNames[i] || !entry.hasIdentity() {
			return false
		}
	}
	return true
}

func (s *ArtifactStore) ownsManifest(manifest artifactManifest) bool {
	return manifest.InstallationID == "" || manifest.InstallationID == s.installationID
}

func (s *ArtifactStore) newManifest(jobID, kind, destinationID string, outputNames []string, owners []manifestOutput, expires time.Time, container string) artifactManifest {
	manifest := artifactManifest{
		InstallationID: s.installationID,
		JobID:          jobID, OutputNames: slices.Clone(outputNames), Kind: kind,
		DestinationID: destinationID, Container: container, Expires: expires.UTC().Format(time.RFC3339Nano),
	}
	if len(owners) > 0 {
		manifest.OutputOwners = slices.Clone(owners)
	}
	return manifest
}

func cleanupManifest(path string, manifest artifactManifest) error {
	if err := removeManifestOutputs(path, manifestEntries(manifest)); err != nil {
		return err
	}
	return removeArtifactPath(path)
}

func (p preparedDestination) writeManifest(scratch string, manifest artifactManifest) (string, error) {
	container, err := manifestContainer(manifest.OutputNames, manifest.Container)
	if err != nil || !validManifestOwner(manifest.JobID) || manifest.Kind == "" || len(manifest.OutputOwners) == 0 || !validManifestEntries(manifest) {
		return "", errors.New("invalid artifact manifest")
	}
	manifest.Container = container
	root := p.root
	data, err := json.Marshal(manifest)
	if err != nil {
		return "", err
	}
	tmp, tmpName, err := createRootTemp(root, filepath.Join(scratch, ".manifest-"), ".tmp")
	if err != nil {
		return "", err
	}
	published := false
	defer func() {
		if !published {
			_ = root.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return "", err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	name := manifestPrefix + manifest.JobID + ".json"
	if err := root.Rename(tmpName, name); err != nil {
		return "", err
	}
	published = true
	return filepath.Join(p.path, name), nil
}

func manifestOutputOwned(path string, entry manifestOutput) bool {
	if !entry.hasIdentity() {
		return false
	}
	info, err := os.Lstat(path)
	return err == nil && entry.matches(info, path)
}

func (o manifestOutput) matches(info os.FileInfo, path string) bool {
	device, inode, ok := manifestFileIdentity(info, path)
	return ok && info.Mode().IsRegular() && device == o.Device && inode == o.Inode
}

func removeManifestOutputs(manifestPath string, outputs []manifestOutput) (err error) {
	for _, output := range outputs {
		name := output.Name
		if !validManifestName(name) || !output.hasIdentity() {
			continue
		}
		path := filepath.Join(filepath.Dir(manifestPath), name)
		info, statErr := os.Lstat(path)
		if errors.Is(statErr, os.ErrNotExist) {
			continue
		}
		if statErr != nil {
			err = errors.Join(err, fmt.Errorf("inspect cancelled artifact %q: %w", name, statErr))
			continue
		}
		if !output.matches(info, path) {
			continue
		}

		if removeErr := os.Remove(path); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
			err = errors.Join(err, fmt.Errorf("remove cancelled artifact %q: %w", name, removeErr))
		}
	}
	return err
}

func (s *ArtifactStore) Reconcile(ctx context.Context, jobs *jobs.JobsStore, ffprobePath string, destinations []Destination, logger *log.Logger) error {
	if jobs == nil {
		return errors.New("job store is required")
	}
	return walkArtifactDirectories(ctx, destinations, logger, func(root *os.Root, directory, path string, entry os.DirEntry) (visitErr error) {
		defer func() {
			if fsErr, ok := errors.AsType[*fs.PathError](visitErr); ok && (unavailableDestination(fsErr) || errors.Is(fsErr, syscall.EROFS)) {
				logger.Print("skipped unavailable export artifact during recovery")
				visitErr = nil
			}
		}()
		if path != directory && entry.IsDir() && strings.HasPrefix(entry.Name(), scratchPrefix) {
			rel, err := filepath.Rel(directory, path)
			if err != nil {
				return err
			}
			removed, err := s.removeRecoveredScratch(root, rel)
			if errors.Is(err, fs.ErrPermission) || errors.Is(err, syscall.EROFS) {
				logger.Print("deferred interrupted export scratch cleanup: export directory is not writable")
				return filepath.SkipDir
			}
			if err != nil {
				return fmt.Errorf("remove interrupted export scratch: %w", err)
			}
			if removed {
				return filepath.SkipDir
			}
		}
		manifest, ok, err := readArtifactManifest(path, entry)
		if err != nil {
			return err
		}
		if !ok || !s.ownsManifest(manifest) || len(manifest.OutputOwners) == 0 {
			return nil
		}
		job, local, err := localManifestJob(ctx, jobs, manifest)
		if err != nil {
			return err
		}
		if !local {
			if manifest.InstallationID == "" {
				return nil
			}
			// A restored database can predate permanent files. Missing jobs do not authorize deletion.
			if manifest.Kind == KindDownload {
				return cleanupManifest(path, manifest)
			}
			if manifest.Kind == KindArchive || manifest.Kind == KindSourceAdjacent {
				return s.adoptManifestOutputs(ctx, path, manifest, ffprobePath)
			}
			return nil
		}
		if isBatchManifest(manifest) {
			return s.adoptManifestOutputs(ctx, path, manifest, ffprobePath)
		}
		names := manifestNames(manifest)
		if job.State == jobqueue.JobCancelled {
			if cleanupErr := cleanupManifest(path, manifest); cleanupErr != nil {
				return fmt.Errorf("remove cancelled export artifacts: %w", cleanupErr)
			}
			return nil
		}
		if job.State == jobqueue.JobSucceeded {
			if err := s.adoptManifestOutputs(ctx, path, manifest, ffprobePath); err != nil {
				return err
			}
			return nil
		}
		if job.State != jobqueue.JobRunning {
			return nil
		}
		expires, err := time.Parse(time.RFC3339Nano, manifest.Expires)
		if err != nil || expires.IsZero() && manifest.Kind == KindDownload {
			if cleanupErr := cleanupManifest(path, manifest); cleanupErr != nil {
				return fmt.Errorf("remove invalid export artifacts: %w", cleanupErr)
			}
			return nil
		}
		container, err := manifestContainer(names, manifest.Container)
		if err != nil {
			if cleanupErr := cleanupManifest(path, manifest); cleanupErr != nil {
				return fmt.Errorf("remove invalid export artifacts: %w", cleanupErr)
			}
			return nil
		}
		entries := manifestEntries(manifest)
		values := make([]Artifact, len(entries))
		var sizeBytes int64
		for i, entry := range entries {
			output := filepath.Join(filepath.Dir(path), entry.Name)
			info, err := os.Lstat(output)
			if errors.Is(err, fs.ErrNotExist) {
				return cleanupManifest(path, manifest)
			}
			if err != nil {
				return err
			}
			if !entry.matches(info, output) {
				return nil
			}
			if VerifyArtifact(ctx, ffprobePath, output, container) != nil {
				if err := ctx.Err(); err != nil {
					return err
				}
				if cleanupErr := cleanupManifest(path, manifest); cleanupErr != nil {
					return fmt.Errorf("remove invalid export artifacts: %w", cleanupErr)
				}
				return nil
			}
			sizeBytes += info.Size()
			values[i] = Artifact{Path: output, Name: entry.Name, Kind: manifest.Kind, Expires: expires}
		}
		s.Put(manifest.JobID, values)
		s.RegisterManifest(manifest.JobID, path, manifest.OutputOwners...)
		result := Result{
			Container:       container,
			RetainUntil:     expires,
			DestinationID:   manifestDestinationID(path, manifest, destinations),
			DestinationKind: manifest.Kind,
			SizeBytes:       sizeBytes,
		}
		if saved := manifest.Result; saved != nil && matchingRecoveredResult(*saved, result, names) {
			result = *saved
		} else {
			result.Warnings = []Warning{{Code: "recovered_without_export_verification", Message: "Output is readable, but the original export verification is unavailable."}}
			if len(names) == 1 {
				result.OutputName = names[0]
			} else {
				result.OutputNames = names
			}
		}
		resultJSON, err := json.Marshal(result)
		if err != nil {
			return fmt.Errorf("marshal recovered export result: %w", err)
		}
		if _, err := jobs.Succeed(ctx, manifest.JobID, string(resultJSON)); err != nil {
			return fmt.Errorf("persist recovered export result: %w", err)
		}

		return nil
	})
}

func localManifestJob(ctx context.Context, jobs *jobs.JobsStore, manifest artifactManifest) (jobqueue.Job, bool, error) {
	if isBatchManifest(manifest) {
		members, err := jobs.ListByBatch(ctx, manifest.JobID)
		if errors.Is(err, jobqueue.ErrJobNotFound) {
			return jobqueue.Job{}, false, nil
		}
		if err != nil {
			return jobqueue.Job{}, false, fmt.Errorf("load export batch during recovery: %w", err)
		}
		return jobqueue.Job{}, len(members) > 0 && !slices.ContainsFunc(members, func(job jobqueue.Job) bool {
			return job.Kind != jobqueue.JobExport || job.State != jobqueue.JobSucceeded
		}), nil
	}
	job, err := jobs.Get(ctx, manifest.JobID)
	if errors.Is(err, jobqueue.ErrJobNotFound) {
		return jobqueue.Job{}, false, nil
	}
	if err != nil {
		return jobqueue.Job{}, false, fmt.Errorf("load export job during recovery: %w", err)
	}
	return job, job.Kind == jobqueue.JobExport, nil
}

func readArtifactManifest(path string, entry os.DirEntry) (artifactManifest, bool, error) {
	var manifest artifactManifest
	if !entry.Type().IsRegular() || !strings.HasPrefix(entry.Name(), manifestPrefix) || !strings.HasSuffix(entry.Name(), ".json") {
		return manifest, false, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return manifest, false, err
	}
	ok := json.Unmarshal(data, &manifest) == nil && validManifestOwner(manifest.JobID) &&
		validManifestEntries(manifest) && entry.Name() == manifestPrefix+manifest.JobID+".json"
	return manifest, ok, nil
}

func unavailableDestination(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, fs.ErrPermission) ||
		errors.Is(err, syscall.ENOTDIR) || errors.Is(err, syscall.ELOOP)
}

func walkArtifactDirectories(ctx context.Context, destinations []Destination, recoveryLogger *log.Logger, visit func(*os.Root, string, string, os.DirEntry) error) error {
	seen := map[string]bool{}
	handleUnavailable := func(err error) error {
		if recoveryLogger != nil {
			recoveryLogger.Print("skipped unavailable export destination during recovery")
			return nil
		}
		return err
	}
	for _, configured := range manifestDirectories(destinations) {
		if err := ctx.Err(); err != nil {
			return err
		}
		directory, err := canonicalDirectory(configured)
		if err != nil {
			if err := handleUnavailable(err); err != nil {
				return err
			}
			continue
		}
		if seen[directory] {
			continue
		}
		root, err := os.OpenRoot(directory)
		if err != nil {
			if err := handleUnavailable(err); err != nil {
				return err
			}
			continue
		}
		seen[directory] = true
		err = filepath.WalkDir(directory, func(path string, entry os.DirEntry, walkErr error) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			if walkErr != nil {
				if unavailableDestination(walkErr) {
					return handleUnavailable(walkErr)
				}
				return walkErr
			}
			return visit(root, directory, path, entry)
		})
		if err := errors.Join(err, root.Close()); err != nil {
			return err
		}
	}
	return ctx.Err()
}

func manifestDirectories(destinations []Destination) []string {
	seen := map[string]bool{}
	var result []string
	for _, d := range destinations {
		root := d.Root
		if d.Kind == KindSourceAdjacent {
			root = d.MediaRoot
		} else if d.PinnedRoot {
			if _, err := d.prepareRoot(root); err != nil {
				continue
			}
		}
		if root == "" {
			continue
		}
		root = filepath.Clean(root)
		if !seen[root] {
			seen[root] = true
			result = append(result, root)
		}
	}
	return result
}

func matchingRecoveredResult(saved, observed Result, names []string) bool {
	outputs, ok := resultOutputNames(saved)
	return ok && slices.Equal(outputs, names) && saved.Container == observed.Container &&
		saved.DestinationID == observed.DestinationID && saved.DestinationKind == observed.DestinationKind &&
		saved.RetainUntil.Equal(observed.RetainUntil) && saved.SizeBytes == observed.SizeBytes
}

func validateManifestMediaShape(path string) error {
	info, err := os.Lstat(path)
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() || info.Size() == 0 {
		return ErrOutputUnavailable
	}
	return nil
}

func (s *ArtifactStore) adoptManifestOutputs(ctx context.Context, path string, manifest artifactManifest, ffprobePath string) error {
	entries := manifestEntries(manifest)
	if manifest.Kind == KindArchive || manifest.Kind == KindSourceAdjacent {
		// Completed local clips belong to the user. Recover scan exclusions, not download cleanup.
		dir := filepath.Dir(path)
		owned := slices.DeleteFunc(entries, func(entry manifestOutput) bool {
			return !validManifestName(entry.Name) || !manifestOutputOwned(filepath.Join(dir, entry.Name), entry)
		})
		if len(owned) > 0 {
			s.RegisterManifest(manifest.JobID, path, owned...)
		}
		return nil
	}
	expires, err := time.Parse(time.RFC3339Nano, manifest.Expires)
	if err != nil || !expires.After(time.Now().UTC()) {
		return cleanupManifest(path, manifest)
	}
	names := manifestNames(manifest)
	container, err := manifestContainer(names, manifest.Container)
	if err != nil {
		return cleanupManifest(path, manifest)
	}
	values := make([]Artifact, 0, len(entries))
	for _, entry := range entries {
		output := filepath.Join(filepath.Dir(path), entry.Name)
		info, err := os.Lstat(output)
		if errors.Is(err, fs.ErrNotExist) || err == nil && !entry.matches(info, output) {
			return nil
		}
		if err != nil {
			return err
		}
		if container == manifestArchiveContainer {
			if err := validateBatchArchive(ctx, output, -1, -1); err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				return cleanupManifest(path, manifest)
			}
		} else {
			if err := validateManifestMediaShape(output); err != nil {
				return cleanupManifest(path, manifest)
			}
			if err := VerifyArtifact(ctx, ffprobePath, output, container); err != nil {
				return ctx.Err()
			}
		}
		values = append(values, Artifact{Path: output, Name: entry.Name, Kind: manifest.Kind, Expires: expires})
	}
	s.Put(manifest.JobID, values)
	s.RegisterManifest(manifest.JobID, path, entries...)
	return nil
}

func manifestDestinationID(manifestPath string, manifest artifactManifest, destinations []Destination) string {
	if manifest.DestinationID != "" {
		return manifest.DestinationID
	}
	directory := filepath.Clean(filepath.Dir(manifestPath))
	for _, destination := range destinations {
		if destination.ID == "" || destination.Kind != manifest.Kind || destination.Root == "" {
			continue
		}
		if filepath.Clean(destination.Root) == directory {
			return destination.ID
		}
	}
	if manifest.Kind == KindDownload {
		return "download"
	}
	return ""
}

func VerifyArtifact(ctx context.Context, ffprobePath, path string, containers ...string) error {
	if len(containers) > 1 {
		return ErrOutputUnavailable
	}
	policy, ok := exportpolicy.ForFilename(path)
	if len(containers) == 1 && containers[0] != "" {
		policy, ok = exportpolicy.For(containers[0])
	}
	if !ok {
		return ErrOutputUnavailable
	}
	pathInfo, err := os.Lstat(path)
	if err != nil || pathInfo.Mode()&os.ModeSymlink != 0 || !pathInfo.Mode().IsRegular() || pathInfo.Size() == 0 {
		return ErrOutputUnavailable
	}
	file, err := os.Open(path)
	if err != nil {
		return ErrOutputUnavailable
	}
	defer func() {

		_ = file.Close()
	}()
	fileInfo, err := file.Stat()
	if err != nil || !os.SameFile(pathInfo, fileInfo) || !fileInfo.Mode().IsRegular() || fileInfo.Size() == 0 {
		return ErrOutputUnavailable
	}
	metadata, err := (probe.Client{Path: ffprobePath}).ProbeFile(ctx, file)
	if err != nil || metadata.DurationMS <= 0 || !policy.MatchesFormat(metadata.Container) {
		return ErrOutputUnavailable
	}
	return nil
}

// Exclude only known outputs, never the whole folder or a replacement with the same name.
func (s *ArtifactStore) ExcludeFromLibrary(path string, entry fs.DirEntry) bool {
	if entry.IsDir() {
		if !strings.HasPrefix(entry.Name(), scratchPrefix) {
			return false
		}
		info, err := entry.Info()
		if err != nil {
			return false
		}
		marker, ok := s.scratchMarker(info, path)
		if !ok {
			return false
		}
		stat, err := os.Lstat(filepath.Join(path, marker))
		return err == nil && stat.Mode().IsRegular()
	}
	s.mu.Lock()
	owner, ok := s.outputs[path]
	s.mu.Unlock()
	if !ok {
		return false
	}
	info, err := entry.Info()
	return err == nil && owner.matches(info, path)
}

func (s *ArtifactStore) forgetManifest(job string) {
	dir := filepath.Dir(s.manifests[job])
	for _, owner := range s.registered[job] {
		path := filepath.Join(dir, owner.Name)
		if s.outputs[path] == owner {
			delete(s.outputs, path)
		}
	}
	delete(s.registered, job)
	delete(s.manifests, job)
}

func (s *ArtifactStore) RegisterManifest(job, path string, owners ...manifestOutput) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.forgetManifest(job)
	s.manifests[job] = path
	s.registered[job] = owners
	for _, owner := range owners {
		s.outputs[filepath.Join(filepath.Dir(path), owner.Name)] = owner
	}
}

// OutputFolder resolves only a registered output whose original file still exists.
func (s *ArtifactStore) OutputFolder(job string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	dir := filepath.Dir(s.manifests[job])
	if !filepath.IsAbs(dir) {
		return ""
	}
	for _, entry := range s.registered[job] {
		if validManifestName(entry.Name) && manifestOutputOwned(filepath.Join(dir, entry.Name), entry) {
			return dir
		}
	}
	return ""
}

func (s *ArtifactStore) ClearManifest(job string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if path := s.manifests[job]; path != "" {
		_ = os.Remove(path)
	}
	s.forgetManifest(job)
}

func (s *ArtifactStore) Put(job string, values []Artifact) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.values[job] = slices.Clone(values)
}

func (s *ArtifactStore) Remove(job string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if path := s.manifests[job]; path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("read artifact manifest before cleanup: %w", err)
		}
		var manifest artifactManifest
		if err := json.Unmarshal(data, &manifest); err != nil || manifest.JobID != job || !s.ownsManifest(manifest) || !validManifestEntries(manifest) {
			return errors.New("artifact manifest is invalid")
		}
		if err := removeManifestOutputs(path, manifestEntries(manifest)); err != nil {
			return err
		}
		if err := removeArtifactPath(path); err != nil {
			return fmt.Errorf("remove artifact manifest: %w", err)
		}
	}
	delete(s.values, job)
	s.forgetManifest(job)
	return nil
}

func removeArtifactPath(path string) error {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.IsDir() {
		return errors.New("artifact path is a directory")
	}

	return os.Remove(path)
}
func (s *ArtifactStore) Open(job string, position int, now time.Time) (io.ReadCloser, Artifact, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	values, ok := s.values[job]
	if !ok || position < 0 || position >= len(values) {
		return nil, Artifact{}, ErrOutputUnavailable
	}
	value := values[position]
	if value.Kind != KindDownload || !value.Expires.After(now) {
		return nil, Artifact{}, ErrOutputUnavailable
	}

	file, err := openDownloadArtifact(value)
	if err != nil {
		return nil, Artifact{}, err
	}
	s.active[job]++
	done := sync.OnceFunc(func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.active[job]--
		if s.active[job] == 0 {
			delete(s.active, job)
		}
	})
	return &trackedFile{File: file, done: done}, value, nil
}

func openDownloadArtifact(value Artifact) (*os.File, error) {
	pathInfo, err := os.Lstat(value.Path)
	if err != nil || !pathInfo.Mode().IsRegular() {
		return nil, ErrOutputUnavailable
	}
	file, err := os.Open(value.Path)
	if err != nil {
		return nil, ErrOutputUnavailable
	}
	fdInfo, err := file.Stat()
	if err != nil || !os.SameFile(fdInfo, pathInfo) {
		_ = file.Close()
		return nil, ErrOutputUnavailable
	}
	return file, nil
}

func (s *ArtifactStore) Cleanup(now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for job, values := range s.values {
		if s.active[job] > 0 {
			continue
		}
		var owners map[string]manifestOutput
		if path := s.manifests[job]; path != "" {
			data, err := os.ReadFile(path)
			if err != nil {
				continue
			}
			var manifest artifactManifest
			if json.Unmarshal(data, &manifest) != nil || manifest.JobID != job || !s.ownsManifest(manifest) || !validManifestEntries(manifest) {
				continue
			}
			owners = make(map[string]manifestOutput, len(manifest.OutputNames))
			for _, owner := range manifestEntries(manifest) {
				owners[owner.Name] = owner
			}
		}
		kept := values[:0]
		for _, v := range values {
			if v.Kind == KindArchive || v.Kind == KindSourceAdjacent || v.Expires.After(now) {
				kept = append(kept, v)
				continue
			}
			var err error
			if owners != nil {
				if owner, ok := owners[v.Name]; ok && v.Path == filepath.Join(filepath.Dir(s.manifests[job]), owner.Name) {
					err = removeManifestOutputs(s.manifests[job], []manifestOutput{owner})
				} else {
					err = ErrOutputUnavailable
				}
			}
			if err != nil {
				kept = append(kept, v)
			}
		}
		if len(kept) == 0 {
			if path := s.manifests[job]; path != "" {
				_ = removeArtifactPath(path)
			}
			delete(s.values, job)
			s.forgetManifest(job)
		} else {
			s.values[job] = kept
		}
	}
}

type trackedFile struct {
	*os.File
	done func()
}

func (f *trackedFile) Close() error {
	err := f.File.Close()
	f.done()
	return err
}
