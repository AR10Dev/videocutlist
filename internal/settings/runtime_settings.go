package config

import (
	exporter "videocutlist/internal/export"
	settingsmodel "videocutlist/internal/settings/model"
)

func (c Config) RuntimeSettings() settingsmodel.RuntimeSettings {
	destinations := make([]settingsmodel.RuntimeDestination, len(c.Destinations))
	for i, destination := range c.Destinations {
		destinations[i] = settingsmodel.RuntimeDestination{ID: destination.ID, Label: destination.Label, Description: destination.Description, Kind: destination.Kind, Root: destination.Root, PinnedRoot: destination.PinnedRoot, Retention: destination.RetentionText, MediaRoot: destination.MediaRoot, SameFolder: destination.SameFolder, Subfolder: destination.Subfolder}
	}
	return settingsmodel.RuntimeSettings{MediaRoots: c.MediaRoots, Destinations: destinations, ExportLimit: c.ExportLimit, CacheMaxBytes: c.CacheMaxBytes, PreviewGlobalLimit: c.PreviewGlobalLimit, PreviewBeforeMS: c.PreviewBeforeMS, PreviewAfterMS: c.PreviewAfterMS, PreviewMaxMS: c.PreviewMaxMS, PreviewGridMS: c.PreviewGridMS, MediaMaxFiles: c.MediaMaxFiles, MediaMaxDepth: c.MediaMaxDepth, MCPEnabled: c.MCPEnabled}
}

func (c *Config) ApplyRuntimeSettings(settings settingsmodel.RuntimeSettings) error {
	if err := settingsmodel.ValidateRuntimeSettings(settings); err != nil {
		return err
	}
	c.MediaRoots, c.Destinations = settings.MediaRoots, exporter.RuntimeDestinations(settings.Destinations)
	c.ExportLimit, c.CacheMaxBytes = settings.ExportLimit, settings.CacheMaxBytes
	c.PreviewGlobalLimit = settings.PreviewGlobalLimit
	c.PreviewBeforeMS, c.PreviewAfterMS, c.PreviewMaxMS, c.PreviewGridMS = settings.PreviewBeforeMS, settings.PreviewAfterMS, settings.PreviewMaxMS, settings.PreviewGridMS
	c.MediaMaxFiles, c.MediaMaxDepth, c.MCPEnabled = settings.MediaMaxFiles, settings.MediaMaxDepth, settings.MCPEnabled
	return nil
}
