package desktop

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sync"

	exporter "videocutlist/internal/export"
	"videocutlist/internal/settings/model"
)

// Only the native session receives the selected paths. Projects refer to opaque IDs.
type ExportLocation struct {
	ID        string `json:"id"`
	Folder    string `json:"folder"`
	Subfolder string `json:"subfolder"`
}

type exportLocations struct {
	mu            sync.Mutex
	data, library string
	items         []ExportLocation
}

func locationFor(folder, subfolder string) ExportLocation {
	hash := sha256.Sum256([]byte(folder + "\x00" + subfolder))
	return ExportLocation{ID: "local-" + hex.EncodeToString(hash[:16]), Folder: folder, Subfolder: subfolder}
}

func loadLocations(data, library string) (*exportLocations, error) {
	locations := &exportLocations{data: data, library: library}
	raw, err := os.ReadFile(filepath.Join(data, "locations.json"))
	if errors.Is(err, os.ErrNotExist) {
		return locations, nil
	}
	if err != nil || json.Unmarshal(raw, &locations.items) != nil {
		return nil, errors.New("cannot read saved export locations")
	}
	for _, loc := range locations.items {
		custom := filepath.IsAbs(loc.Folder) && loc.Subfolder == ""
		relative := loc.Folder == "" && model.ValidSubfolder(loc.Subfolder)
		if loc != locationFor(loc.Folder, loc.Subfolder) || !custom && !relative {
			return nil, errors.New("invalid saved export location")
		}
	}
	return locations, nil
}

func (l *exportLocations) destinations() []model.RuntimeDestination {
	l.mu.Lock()
	defer l.mu.Unlock()
	result := make([]model.RuntimeDestination, len(l.items))
	for i, loc := range l.items {
		if loc.Subfolder != "" {
			result[i] = model.RuntimeDestination{ID: loc.ID, Label: "Subfolder · " + loc.Subfolder, Kind: exporter.KindSourceAdjacent, MediaRoot: l.library, Subfolder: loc.Subfolder}
		} else {
			result[i] = model.RuntimeDestination{ID: loc.ID, Label: "Custom folder · " + filepath.Base(loc.Folder), Kind: exporter.KindArchive, Root: loc.Folder, PinnedRoot: true}
		}
	}
	return result
}

func (b *Bridge) OpenOutputFolder(workspace, jobID string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.active == nil || b.active.ID != workspace || b.active.outputFolder == nil {
		return errors.New("open the local workspace first")
	}
	dir := b.active.outputFolder(jobID)
	if !filepath.IsAbs(dir) {
		return exporter.ErrOutputUnavailable
	}
	return openFolder(dir)
}

func openFolder(dir string) error {
	opener := "xdg-open"
	if runtime.GOOS == "windows" {
		opener = "explorer.exe"
	}
	cmd := exec.Command(opener, dir)
	if err := cmd.Start(); err != nil {
		return errors.New("cannot open the file manager")
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

func (b *Bridge) SourceFolder(workspace, mediaID string) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.active == nil || b.active.ID != workspace || b.active.sourceFolder == nil {
		return ""
	}
	return b.active.sourceFolder(mediaID)
}

// An empty name invokes the picker. A webview can never supply an absolute path.
func (b *Bridge) AddExportLocation(workspace, name string) (ExportLocation, error) {
	b.mu.Lock()
	s := b.active
	b.mu.Unlock()
	if s == nil || s.ID != workspace || s.locations == nil {
		return ExportLocation{}, errors.New("open a local workspace first")
	}
	var folder string
	if name == "" {
		chosen, err := b.choose("Choose export folder")
		if err != nil || chosen == "" {
			return ExportLocation{}, err
		}
		folder, err = filepath.EvalSymlinks(chosen)
		if err != nil || !filepath.IsAbs(folder) {
			return ExportLocation{}, errors.New("export folder unavailable")
		}
		if err := exporter.CheckFolder(folder); err != nil {
			return ExportLocation{}, errors.New("choose a writable export folder")
		}
	} else if !model.ValidSubfolder(name) {
		return ExportLocation{}, errors.New("use one folder name without paths, reserved names or special characters")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.active != s {
		return ExportLocation{}, errors.New("workspace changed")
	}
	l := s.locations
	l.mu.Lock()
	defer l.mu.Unlock()
	loc := locationFor(folder, name)
	if !slices.Contains(l.items, loc) {
		next := append(l.items, loc)
		if err := saveMetadata(l.data, "locations", next); err != nil {
			return ExportLocation{}, errors.New("could not save export location")
		}
		l.items = next
	}
	return loc, nil
}
