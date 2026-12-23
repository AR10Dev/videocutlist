package index

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	"videocutlist/internal/library/media/probe"
)

var (
	ErrNotFound      = errors.New("media not found")
	ErrOutsideRoot   = errors.New("media is outside configured root")
	ErrSourceChanged = errors.New("media changed since indexing")
	ErrScanLimit     = errors.New("media scan limit exceeded")
	validAlias       = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)
)

type ScanLimits struct {
	MaxFiles int
	MaxDepth int
}

const (
	defaultMaxFiles = 10000
	defaultMaxDepth = 32
)

type Root struct {
	Alias string
	Path  string

	handle *os.Root
}

type Folder struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

type Media struct {
	ID        string         `json:"id"`
	Name      string         `json:"name"`
	SizeBytes int64          `json:"sizeBytes"`
	MtimeNS   int64          `json:"mtimeNs"`
	Metadata  probe.Metadata `json:"metadata"`
}

type Record struct {
	Media
	RootAlias    string
	RelativePath string
}

type Page struct {
	Items      []Media `json:"items"`
	NextCursor string  `json:"nextCursor,omitempty"`
}

type Catalog interface {
	Sync(context.Context, string, []Record) error
	Get(context.Context, string) (Record, error)
	List(context.Context, string, int) (Page, error)
}

type RootStatus struct {
	State     string `json:"state"`
	ErrorCode string `json:"errorCode,omitempty"`
}

type Scanner struct {
	Exclude  func(string, fs.DirEntry) bool
	roots    map[string]Root
	prober   probe.Runner
	limits   ScanLimits
	mu       sync.Mutex
	statusMu sync.RWMutex
	status   map[string]RootStatus
}

func NewScanner(roots []Root, prober probe.Runner, limits ScanLimits) (*Scanner, error) {
	if prober == nil {
		return nil, errors.New("media prober is required")
	}
	if limits.MaxFiles <= 0 {
		limits.MaxFiles = defaultMaxFiles
	}
	if limits.MaxDepth <= 0 {
		limits.MaxDepth = defaultMaxDepth
	}
	s := &Scanner{roots: make(map[string]Root, len(roots)), prober: prober, limits: limits, status: make(map[string]RootStatus, len(roots))}
	for _, root := range roots {
		if !validAlias.MatchString(root.Alias) {
			return nil, errors.New("media root alias must be a safe label")
		}
		if root.Path == "" {
			return nil, errors.New("media root path is required")
		}
		if _, ok := s.roots[root.Alias]; ok {
			return nil, fmt.Errorf("duplicate media root alias %q", root.Alias)
		}
		s.roots[root.Alias] = root
		s.status[root.Alias] = RootStatus{State: "ready_empty"}
	}
	return s, nil
}

func FolderID(rootAlias, relativePath string) string {
	relativePath = filepath.ToSlash(filepath.Clean(relativePath))
	sum := sha256.Sum256([]byte(rootAlias + "\x00" + relativePath))
	return "f_" + base64.RawURLEncoding.EncodeToString(sum[:])
}

func MediaID(rootAlias, relativePath string) string {
	relativePath = filepath.ToSlash(filepath.Clean(relativePath))
	sum := sha256.Sum256([]byte(rootAlias + "\x00" + relativePath))
	return "m_" + base64.RawURLEncoding.EncodeToString(sum[:])
}

// Scan returns usable records alongside the first invalid-media error only
// after a complete walk. Hard failures never return records for synchronization.
func (s *Scanner) Scan(ctx context.Context, alias string) ([]Record, error) {
	s.mu.Lock()
	limits := s.limits
	s.mu.Unlock()
	root, err := s.root(alias)
	if err != nil {
		return nil, err
	}
	base, err := filepath.Abs(root.Path)
	if err != nil {
		return nil, err
	}
	base, err = filepath.EvalSymlinks(base)
	if err != nil {
		return nil, err
	}
	var records []Record
	var firstInvalid error
	var attempted int
	err = fs.WalkDir(root.handle.FS(), ".", func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if entry.IsDir() {
			if strings.Count(filepath.ToSlash(path), "/") > limits.MaxDepth {
				return fs.SkipDir
			}
			if filepath.Base(path) == ".videocutlist-exports" || s.Exclude != nil && s.Exclude(filepath.Join(base, path), entry) {
				return fs.SkipDir
			}
			return nil
		}
		if !isMediaPath(path) || entry.Type() != 0 || s.Exclude != nil && s.Exclude(filepath.Join(base, path), entry) {
			return nil
		}
		if attempted >= limits.MaxFiles {
			return ErrScanLimit
		}
		attempted++
		file, info, err := openMedia(root, path)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			_ = file.Close()
			return nil
		}
		metadata, err := s.prober.ProbeFile(ctx, file)
		closeErr := file.Close()
		if err := ctx.Err(); err != nil {
			return err
		}
		if closeErr != nil {
			return closeErr
		}
		if errors.Is(err, probe.ErrInvalidMedia) {
			firstInvalid = cmp.Or(firstInvalid, err)
			return nil
		}
		if err != nil {
			return err
		}
		records = append(records, Record{
			Media:     Media{ID: MediaID(root.Alias, path), Name: filepath.Base(path), SizeBytes: info.Size(), MtimeNS: info.ModTime().UnixNano(), Metadata: metadata},
			RootAlias: root.Alias, RelativePath: filepath.ToSlash(path),
		})
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("scan media root %q: %w", alias, err)
	}
	slices.SortFunc(records, func(a, b Record) int { return cmp.Compare(a.ID, b.ID) })
	if firstInvalid != nil {
		return records, fmt.Errorf("scan media root %q: %w", alias, firstInvalid)
	}
	return records, nil
}

// Close releases the directory handles pinned for the lifetime of this scanner.
func (s *Scanner) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var err error
	for _, root := range s.roots {
		if root.handle != nil {
			err = errors.Join(err, root.handle.Close())
		}
	}
	s.roots = nil
	return err
}

func (s *Scanner) ReconfigureLimits(limits ScanLimits) error {
	if limits.MaxFiles < 1 || limits.MaxDepth < 1 {
		return errors.New("scan limits must be positive")
	}
	s.mu.Lock()
	s.limits = limits
	s.mu.Unlock()
	return nil
}

func (s *Scanner) root(alias string) (Root, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	root, ok := s.roots[alias]
	if !ok {
		return Root{}, ErrNotFound
	}
	if root.handle == nil {
		handle, err := os.OpenRoot(root.Path)
		if err != nil {
			return Root{}, fmt.Errorf("open media root %q: %w", alias, err)
		}
		root.handle = handle
		s.roots[alias] = root
	}
	return root, nil
}

func (s *Scanner) RootStatuses() map[string]RootStatus {
	s.statusMu.RLock()
	defer s.statusMu.RUnlock()
	result := make(map[string]RootStatus, len(s.status))
	for alias, status := range s.status {
		result[alias] = status
	}
	return result
}

func (s *Scanner) setRootStatus(alias string, status RootStatus) {
	s.statusMu.Lock()
	s.status[alias] = status
	s.statusMu.Unlock()
}

func rootErrorCode(err error) string {
	switch {
	case errors.Is(err, ErrScanLimit):
		return "scan_limit"
	case errors.Is(err, context.Canceled):
		return "cancelled"
	default:
		return "scan_failed"
	}
}

func (s *Scanner) Refresh(ctx context.Context, catalog Catalog) error {
	if catalog == nil {
		return errors.New("media catalog is required")
	}
	s.mu.Lock()
	aliases := slices.Sorted(maps.Keys(s.roots))
	s.mu.Unlock()
	var firstErr error
	for _, alias := range aliases {
		s.setRootStatus(alias, RootStatus{State: "scanning"})
		records, err := s.Scan(ctx, alias)
		status := RootStatus{State: "ready_with_media"}
		if len(records) == 0 {
			status.State = "ready_empty"
		} else if errors.Is(err, probe.ErrInvalidMedia) {
			status.ErrorCode = "scan_partial"
			err = nil
		}
		if err == nil {
			err = catalog.Sync(ctx, alias, records)
		}
		if err != nil {
			s.setRootStatus(alias, RootStatus{State: "failed", ErrorCode: rootErrorCode(err)})
			if firstErr == nil {
				firstErr = err
			}
			if ctx.Err() != nil {
				break
			}
			continue
		}
		s.setRootStatus(alias, status)
	}
	return firstErr
}

type SourceLocation struct {
	RootAlias    string `json:"-"`
	RootPath     string `json:"-"`
	RelativePath string `json:"-"`
}

func (s *Scanner) Open(ctx context.Context, catalog Catalog, id string) (io.ReadCloser, Media, error) {
	file, media, _, err := s.OpenResolved(ctx, catalog, id)
	return file, media, err
}

func (s *Scanner) OpenResolved(ctx context.Context, catalog Catalog, id string) (*os.File, Media, SourceLocation, error) {
	record, err := catalog.Get(ctx, id)
	if err != nil {
		return nil, Media{}, SourceLocation{}, err
	}
	root, err := s.root(record.RootAlias)
	if err != nil {
		return nil, Media{}, SourceLocation{}, err
	}
	file, info, err := openMedia(root, record.RelativePath)
	if err != nil {
		return nil, Media{}, SourceLocation{}, err
	}
	if !info.Mode().IsRegular() || info.Size() != record.SizeBytes || info.ModTime().UnixNano() != record.MtimeNS {
		_ = file.Close()
		return nil, Media{}, SourceLocation{}, ErrSourceChanged
	}
	rootPath := root.Path
	if root.handle != nil && root.handle.Name() != "" {
		rootPath = root.handle.Name()
	}
	return file, record.Media, SourceLocation{RootAlias: record.RootAlias, RootPath: rootPath, RelativePath: filepath.ToSlash(record.RelativePath)}, nil
}

func openMedia(root Root, relative string) (*os.File, fs.FileInfo, error) {
	if root.handle == nil {
		return nil, nil, ErrNotFound
	}
	name := filepath.Clean(filepath.FromSlash(relative))
	if name == "." || filepath.IsAbs(name) || name == ".." || strings.HasPrefix(name, ".."+string(filepath.Separator)) {
		return nil, nil, ErrOutsideRoot
	}
	file, err := openRootedMedia(root.handle, name)
	if err != nil {
		return nil, nil, err
	}
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return nil, nil, err
	}
	pathInfo, err := root.handle.Lstat(name)
	if err != nil {
		_ = file.Close()
		return nil, nil, errors.Join(ErrSourceChanged, fmt.Errorf("recheck media entry: %w", err))
	}
	if !pathInfo.Mode().IsRegular() || !os.SameFile(info, pathInfo) {
		_ = file.Close()
		return nil, nil, ErrSourceChanged
	}
	return file, info, nil
}

func isMediaPath(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".avi", ".m2ts", ".m4v", ".mkv", ".mov", ".mp4", ".mpeg", ".mpg", ".mts", ".ts", ".webm":
		return true
	default:
		return false
	}
}

func SourceFingerprint(media Media) string {
	return fmt.Sprintf("%s:%d:%d", media.ID, media.SizeBytes, media.MtimeNS)
}
