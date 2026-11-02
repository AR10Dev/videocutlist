package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"time"

	"videocutlist/internal/installation"
)

const installationDiagnosticTimeout = 2 * time.Second

// InstallationToolInfo contains safe metadata and private paths used only for diagnostics.
type InstallationToolInfo struct {
	Version, DisplayName, URL string
	FFmpegPath, FFprobePath   string
	CacheDir, ExportDir       string
}

// InstallationTools exposes the stable installation identity and bounded local diagnostics.
func InstallationTools(identity *installation.Service, info InstallationToolInfo) []Tool {
	if identity == nil {
		return nil
	}
	return []Tool{{
		Name: "get_installation", Description: "Get this installation's opaque identity, safe capabilities, and read-only local diagnostics.",
		Permission: PermissionProjectsRead, InputSchema: map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{}},
		Resource: func(_ Context, raw json.RawMessage) (Resource, error) {
			if err := decodeToolArguments(raw, &struct{}{}); err != nil {
				return Resource{}, err
			}
			return Resource{ProjectSummary: true}, nil
		},
		Call: func(ctx Context, raw json.RawMessage) (ToolResult, error) {
			if err := decodeToolArguments(raw, &struct{}{}); err != nil {
				return ToolResult{}, err
			}
			id, err := identity.ID(ctx.Request.Context())
			if err != nil {
				return ToolResult{}, err
			}
			return toolData("Installation diagnostics retrieved.", map[string]any{
				"installationId": id,
				"displayName":    safeDisplayName(info.DisplayName),
				"url":            safeInstallationURL(info.URL),
				"version":        safeVersion(info.Version),
				"capabilities":   map[string]bool{"tools": true, "resources": false, "prompts": false},
				"diagnostics": map[string]any{
					"ffmpeg":  executableDiagnostic(ctx.Request.Context(), info.FFmpegPath, "ffmpeg"),
					"ffprobe": executableDiagnostic(ctx.Request.Context(), info.FFprobePath, "ffprobe"),
					"cache":   directoryDiagnostic(info.CacheDir),
					"export":  directoryDiagnostic(info.ExportDir),
				},
			}), nil
		},
	}}
}

type executableStatus struct {
	Status    string `json:"status"`
	Available bool   `json:"available"`
	Version   string `json:"version"`
}

func executableDiagnostic(ctx context.Context, configuredPath, command string) executableStatus {
	path := configuredPath
	if path == "" {
		path = command
	}
	resolved, err := exec.LookPath(path)
	if err != nil {
		return executableStatus{Status: "not_found"}
	}
	ctx, cancel := context.WithTimeout(ctx, installationDiagnosticTimeout)
	defer cancel()
	output := &boundedOutput{limit: 4096}
	process := exec.CommandContext(ctx, resolved, "-version")
	process.Stdout, process.Stderr = output, io.Discard
	if err := process.Run(); err != nil {
		return executableStatus{Status: "unavailable"}
	}
	return executableStatus{Status: "available", Available: true, Version: safeExecutableVersion(output.Bytes(), command)}
}

type boundedOutput struct {
	bytes.Buffer
	limit int
}

func (output *boundedOutput) Write(data []byte) (int, error) {
	length := len(data)
	if remaining := output.limit - output.Len(); remaining > 0 {
		output.Buffer.Write(data[:min(len(data), remaining)])
	}
	return length, nil
}

func safeExecutableVersion(output []byte, command string) string {
	line, _, _ := strings.Cut(string(output), "\n")
	fields := strings.Fields(line)
	if len(fields) < 3 || fields[0] != command || fields[1] != "version" {
		return "unknown"
	}
	version := fields[2]
	if len(version) == 0 || len(version) > 64 {
		return "unknown"
	}
	for _, character := range version {
		if (character < 'a' || character > 'z') && (character < 'A' || character > 'Z') && (character < '0' || character > '9') && !strings.ContainsRune(".+-_", character) {
			return "unknown"
		}
	}
	return version
}

type directoryStatus struct {
	Status         string `json:"status"`
	Readable       bool   `json:"readable"`
	WritableByMode bool   `json:"writableByMode"`
}

func directoryDiagnostic(path string) directoryStatus {
	if path == "" {
		return directoryStatus{Status: "not_configured"}
	}
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return directoryStatus{Status: "not_found"}
	}
	if err != nil {
		return directoryStatus{Status: "unavailable"}
	}
	if !info.IsDir() {
		return directoryStatus{Status: "not_directory"}
	}
	status := directoryStatus{Status: "unavailable", WritableByMode: info.Mode().Perm()&0o222 != 0}
	directory, err := os.Open(path)
	if err != nil {
		return status
	}
	defer func() { _ = directory.Close() }()
	if _, err := directory.ReadDir(1); err != nil && !errors.Is(err, io.EOF) {
		return status
	}
	status.Status, status.Readable = "available", true
	return status
}

func safeDisplayName(name string) string {
	var value strings.Builder
	for _, character := range name {
		if character < 32 || character == 127 || character == '/' || character == '\\' {
			continue
		}
		if value.Len()+len(string(character)) > 120 {
			break
		}
		value.WriteRune(character)
	}
	if strings.TrimSpace(value.String()) == "" {
		return "VideoCutList"
	}
	return strings.TrimSpace(value.String())
}

func safeInstallationURL(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.User != nil {
		return ""
	}
	return (&url.URL{Scheme: parsed.Scheme, Host: parsed.Host}).String()
}

func safeVersion(version string) string {
	if version == "" || len(version) > 80 {
		return "unknown"
	}
	for _, character := range version {
		if (character < 'a' || character > 'z') && (character < 'A' || character > 'Z') && (character < '0' || character > '9') && !strings.ContainsRune(".+-_", character) {
			return "unknown"
		}
	}
	return version
}
