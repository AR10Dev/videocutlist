package model

import (
	"errors"
	"fmt"
	"maps"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"
)

type RuntimeDestination struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
	Kind        string `json:"kind"`
	Root        string `json:"root,omitempty"`
	PinnedRoot  bool   `json:"pinnedRoot,omitempty"`
	Retention   string `json:"retention,omitempty"`
	MediaRoot   string `json:"mediaRoot,omitempty"`
	SameFolder  bool   `json:"sameFolder,omitempty"`
	Subfolder   string `json:"subfolder,omitempty"`
}

type RuntimeSettings struct {
	MediaRoots         map[string]string    `json:"mediaRoots"`
	Destinations       []RuntimeDestination `json:"destinations"`
	ExportLimit        int                  `json:"exportLimit"`
	CacheMaxBytes      int64                `json:"cacheMaxBytes"`
	PreviewGlobalLimit int                  `json:"previewGlobalLimit"`
	PreviewBeforeMS    int                  `json:"previewBeforeMs"`
	PreviewAfterMS     int                  `json:"previewAfterMs"`
	PreviewMaxMS       int                  `json:"previewMaxMs"`
	PreviewGridMS      int                  `json:"previewGridMs"`
	MediaMaxFiles      int                  `json:"mediaMaxFiles"`
	MediaMaxDepth      int                  `json:"mediaMaxDepth"`
	MCPEnabled         bool                 `json:"mcpEnabled"`
}

type RuntimeSettingsRecord struct {
	Settings      RuntimeSettings
	SchemaVersion int
	Revision      int64
	UpdatedAt     time.Time
}

const (
	MaxExportWorkers  = 64
	MaxMediaProcesses = 64
)

var ErrRuntimeSettingsRevisionConflict = errors.New("runtime settings revision conflict")

type RuntimeSettingsState struct {
	mu               sync.RWMutex
	settings         RuntimeSettings
	desktopLocations func() []RuntimeDestination
}

func NewRuntimeSettingsState(settings RuntimeSettings, desktopLocations func() []RuntimeDestination) *RuntimeSettingsState {
	return &RuntimeSettingsState{settings: cloneRuntimeSettings(settings), desktopLocations: desktopLocations}
}

func (s *RuntimeSettingsState) Snapshot() RuntimeSettings {
	s.mu.RLock()
	settings := cloneRuntimeSettings(s.settings)
	s.mu.RUnlock()
	if s.desktopLocations != nil {
		settings.Destinations = append(settings.Destinations, s.desktopLocations()...)
	}
	return settings
}

func (s *RuntimeSettingsState) Replace(settings RuntimeSettings) {
	s.mu.Lock()
	s.settings = cloneRuntimeSettings(settings)
	s.mu.Unlock()
}

func cloneRuntimeSettings(settings RuntimeSettings) RuntimeSettings {
	settings.MediaRoots = maps.Clone(settings.MediaRoots)
	settings.Destinations = append([]RuntimeDestination(nil), settings.Destinations...)
	return settings
}

var reservedFolder = regexp.MustCompile(`(?i)^(con|prn|aux|nul|com[0-9¹²³]|lpt[0-9¹²³]) *(\.|$)`)

func ValidSubfolder(name string) bool {
	if name == "" || len(name) > 128 || name != strings.TrimSpace(name) || strings.HasPrefix(name, ".") || strings.HasSuffix(name, ".") || reservedFolder.MatchString(name) {
		return false
	}
	for _, r := range name {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && !unicode.IsMark(r) && !strings.ContainsRune(" ._-", r) {
			return false
		}
	}
	return true
}

func ValidPlacement(kind string, same bool, folder string) bool {
	if same || folder != "" {
		return kind == "source_adjacent" && (same && folder == "" || !same && ValidSubfolder(folder))
	}
	return true
}

func ValidDestinationID(value string) bool {
	if strings.TrimSpace(value) == "" || len(value) > 64 || strings.ContainsAny(value, "/\\") {
		return false
	}
	for _, character := range value {
		if character < 32 || character == 127 {
			return false
		}
	}
	return true
}

func ValidateRuntimeSettings(settings RuntimeSettings) error {
	if settings.MediaRoots == nil {
		return errors.New("media roots are required")
	}
	for alias, path := range settings.MediaRoots {
		if strings.TrimSpace(alias) == "" || strings.TrimSpace(path) == "" {
			return errors.New("media roots contain an empty alias or path")
		}
	}
	if settings.ExportLimit < 1 || settings.ExportLimit > MaxExportWorkers {
		return fmt.Errorf("export limit must be 1..%d", MaxExportWorkers)
	}
	if settings.CacheMaxBytes < 2 {
		return errors.New("cache limit must be at least 2 bytes")
	}
	if settings.PreviewGlobalLimit < 1 || settings.PreviewBeforeMS < 1 || settings.PreviewAfterMS < 1 || settings.PreviewMaxMS < 1 || settings.PreviewGridMS < 1 || settings.MediaMaxFiles < 1 || settings.MediaMaxDepth < 1 {
		return errors.New("runtime limits must be positive")
	}
	if settings.PreviewGlobalLimit > MaxMediaProcesses {
		return fmt.Errorf("preview global limit must be 1..%d", MaxMediaProcesses)
	}
	if settings.PreviewBeforeMS > settings.PreviewMaxMS-settings.PreviewAfterMS {
		return errors.New("preview max must cover the default preview window")
	}
	if len(settings.Destinations) == 0 {
		return errors.New("at least one destination is required")
	}
	seen := make(map[string]bool, len(settings.Destinations))
	for _, destination := range settings.Destinations {
		if !ValidDestinationID(destination.ID) || seen[destination.ID] {
			return errors.New("destinations must have unique safe IDs")
		}
		if destination.Kind != "download" && destination.Kind != "archive" && destination.Kind != "source_adjacent" {
			return errors.New("destination has an invalid kind")
		}
		if !ValidPlacement(destination.Kind, destination.SameFolder, destination.Subfolder) {
			return errors.New("invalid source-relative destination")
		}
		if destination.Kind == "source_adjacent" {
			if strings.TrimSpace(destination.MediaRoot) == "" {
				return errors.New("source-adjacent destinations require a media root")
			}
		} else if strings.TrimSpace(destination.Root) == "" {
			return errors.New("file destinations require a root")
		}
		if destination.Retention != "" {
			retention, err := time.ParseDuration(destination.Retention)
			if err != nil || retention < 0 {
				return errors.New("destination retention must be a non-negative duration")
			}
		}
		seen[destination.ID] = true
	}
	return nil
}
