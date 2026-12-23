package config

import (
	"encoding/json/v2"
	"os"
	"path/filepath"

	exporter "videocutlist/internal/export"
)

// Desktop uses the same validated defaults, never the hosting environment.
func Desktop(dataDir, mediaDir, exportDir, token string) (Config, error) {
	roots, err := json.Marshal(map[string]string{"Library": mediaDir})
	if err != nil {
		return Config{}, err
	}
	downloads := filepath.Join(dataDir, "downloads")
	if err := os.MkdirAll(downloads, 0700); err != nil {
		return Config{}, err
	}
	values := map[string]string{
		"VIDEOCUTLIST_DATABASE_PATH":    filepath.Join(dataDir, "library.db"),
		"VIDEOCUTLIST_CACHE_DIR":        filepath.Join(dataDir, "cache"),
		"VIDEOCUTLIST_EXPORT_DIR":       downloads,
		"VIDEOCUTLIST_MEDIA_ROOTS_JSON": string(roots),
		"VIDEOCUTLIST_AUTH_MODE":        "bearer",
		"VIDEOCUTLIST_BEARER_TOKEN":     token,
	}
	cfg, err := load(func(key string) (string, bool) { v, ok := values[key]; return v, ok })
	if err != nil {
		return Config{}, err
	}
	cfg.Destinations = []exporter.Destination{
		{ID: "subfolder", Label: "Subfolder beside source · Exports", Kind: exporter.KindSourceAdjacent, MediaRoot: mediaDir, Subfolder: "Exports"},
		{ID: "beside", Label: "Same folder as source", Kind: exporter.KindSourceAdjacent, MediaRoot: mediaDir, SameFolder: true},
		{ID: "download", Label: "Temporary downloads (24h)", Kind: exporter.KindDownload, Root: downloads, RetentionText: "24h"},
	}
	if exportDir != "" {
		cfg.ExportDir = exportDir
		cfg.Destinations = append(cfg.Destinations, exporter.Destination{ID: "server", Label: "Export folder", Kind: exporter.KindArchive, Root: exportDir, PinnedRoot: true})
	}
	return cfg, nil
}
