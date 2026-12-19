package config

import (
	"encoding/json/v2"
	"os"
	"path/filepath"
)

// Desktop uses the same validated defaults, never the hosting environment.
func Desktop(dataDir, mediaDir, exportDir, token string) (Config, error) {
	roots, err := json.Marshal(map[string]string{"Library": mediaDir})
	if err != nil {
		return Config{}, err
	}
	values := map[string]string{
		"VIDEOCUTLIST_DATABASE_PATH":    filepath.Join(dataDir, "library.db"),
		"VIDEOCUTLIST_CACHE_DIR":        filepath.Join(dataDir, "cache"),
		"VIDEOCUTLIST_EXPORT_DIR":       exportDir,
		"VIDEOCUTLIST_MEDIA_ROOTS_JSON": string(roots),
		"VIDEOCUTLIST_AUTH_MODE":        "bearer",
		"VIDEOCUTLIST_BEARER_TOKEN":     token,
	}
	cfg, err := load(func(key string) (string, bool) { v, ok := values[key]; return v, ok })
	if err != nil {
		return Config{}, err
	}
	for i := range cfg.Destinations {
		if cfg.Destinations[i].ID == "download" {
			dir := filepath.Join(dataDir, "downloads")
			if err := os.MkdirAll(dir, 0700); err != nil {
				return Config{}, err
			}
			cfg.Destinations[i].Root = dir
			cfg.Destinations[i].Label = "Temporary downloads (24h)"
		}
		if cfg.Destinations[i].ID == "server" {
			cfg.Destinations[i].Label = "Export folder"
		}
	}
	return cfg, nil
}
