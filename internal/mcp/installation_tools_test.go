package mcp

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"videocutlist/internal/installation"
)

type installationStorageFake struct {
	identity string
	err      error
	calls    int
}

func (storage *installationStorageFake) GetOrCreate(context.Context, string) (string, error) {
	storage.calls++
	return storage.identity, storage.err
}

func (storage *installationStorageFake) Reidentify(_ context.Context, identity string) (string, error) {
	storage.identity = identity
	return identity, storage.err
}

func TestInstallationToolRedactsLocalDiagnostics(t *testing.T) {
	storage := &installationStorageFake{identity: "inst_randomopaqueidentifier0123456789"}
	identity, err := installation.NewService(storage)
	if err != nil {
		t.Fatal(err)
	}
	info := InstallationToolInfo{
		Version: "1.2.3", DisplayName: "My/VideoCutList\nServer",
		URL:        "https://example.test/mcp/path?token=secret#fragment",
		FFmpegPath: "/private/secret/ffmpeg", FFprobePath: "/private/secret/ffprobe",
		CacheDir: "/private/secret/cache", ExportDir: "/private/secret/exports",
	}
	tool := InstallationTools(identity, info)[0]
	result, err := tool.Call(Context{Request: httptest.NewRequest("POST", "/mcp", nil)}, jsontext.Value(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	response := string(encoded)
	for _, private := range []string{"/private/secret", "?token=secret", "#fragment", "stderr", "shell"} {
		if strings.Contains(response, private) {
			t.Fatalf("diagnostic response contains %q: %s", private, response)
		}
	}
	for _, expected := range []string{storage.identity, "MyVideoCutListServer", "https://example.test", `"status":"not_found"`, `"available":false`, `"tools":true`, `"resources":false`} {
		if !strings.Contains(response, expected) {
			t.Fatalf("diagnostic response lacks %q: %s", expected, response)
		}
	}
}

func TestInstallationToolMasksIdentityStorageErrors(t *testing.T) {
	storage := &installationStorageFake{err: errors.New("/private/db bearer=secret stderr")}
	identity, err := installation.NewService(storage)
	if err != nil {
		t.Fatal(err)
	}
	tool := InstallationTools(identity, InstallationToolInfo{})[0]
	_, err = tool.Call(Context{Request: httptest.NewRequest("POST", "/mcp", nil)}, jsontext.Value(`{}`))
	if err == nil {
		t.Fatal("expected storage error")
	}
	encoded, marshalErr := json.Marshal(toolError(err))
	if marshalErr != nil {
		t.Fatal(marshalErr)
	}
	response := string(encoded)
	for _, private := range []string{"/private/db", "bearer=secret", "stderr"} {
		if strings.Contains(response, private) {
			t.Fatalf("sanitized tool error contains %q: %s", private, response)
		}
	}
}

func TestInstallationToolRequiresExistingReadPermission(t *testing.T) {
	storage := &installationStorageFake{identity: "inst_notcalled"}
	identity, err := installation.NewService(storage)
	if err != nil {
		t.Fatal(err)
	}
	tools := InstallationTools(identity, InstallationToolInfo{})
	transport := &Transport{config: TransportConfig{Credentials: &CredentialStore{}, Tools: tools}}
	_, rpcErr := transport.callTool(httptest.NewRequest("POST", "/mcp", nil), jsontext.Value(`{"name":"get_installation","arguments":{}}`), Credential{Permissions: []Permission{PermissionMediaRead}})
	if rpcErr == nil || rpcErr.Message != "Unknown or unauthorized tool" {
		t.Fatalf("restricted call error = %v", rpcErr)
	}
	if storage.calls != 0 {
		t.Fatalf("identity read ran without projects:read: %d calls", storage.calls)
	}
}

func TestInstallationToolInputAndSanitizers(t *testing.T) {
	storage := &installationStorageFake{identity: "inst_randomopaqueidentifier0123456789"}
	identity, err := installation.NewService(storage)
	if err != nil {
		t.Fatal(err)
	}
	tool := InstallationTools(identity, InstallationToolInfo{Version: "/private/version"})[0]
	if _, err := tool.Call(Context{Request: httptest.NewRequest("POST", "/mcp", nil)}, jsontext.Value(`{"path":"secret"}`)); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("unexpected tool arguments: %v", err)
	}
	if got := safeExecutableVersion([]byte("ffmpeg version 7.1.2 Copyright"), "ffmpeg"); got != "7.1.2" {
		t.Fatalf("safe executable version = %q", got)
	}
	if got := safeExecutableVersion([]byte("ffmpeg version /private/path"), "ffmpeg"); got != "unknown" {
		t.Fatalf("unsafe executable version = %q", got)
	}
	if got := safeVersion("/private/version"); got != "unknown" {
		t.Fatalf("unsafe application version = %q", got)
	}
	if got := safeInstallationURL("https://user:secret@example.test/private"); got != "" {
		t.Fatalf("URL with credentials = %q", got)
	}

	var output boundedOutput
	output.limit = 4096
	input := bytes.Repeat([]byte("x"), output.limit+1)
	written, err := output.Write(input)
	if err != nil || written != len(input) || output.Len() != output.limit {
		t.Fatalf("bounded diagnostic output wrote %d bytes and retained %d: %v", written, output.Len(), err)
	}
}

func TestExecutableDiagnosticRespectsContextDeadline(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test executable uses a POSIX shell")
	}
	path := filepath.Join(t.TempDir(), "ffmpeg")
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexec sleep 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	started := time.Now()
	status := executableDiagnostic(ctx, path, "ffmpeg")
	if elapsed := time.Since(started); elapsed > 500*time.Millisecond {
		t.Fatalf("diagnostic exceeded caller deadline: %s", elapsed)
	}
	if status.Status != "unavailable" || status.Available {
		t.Fatalf("timed-out diagnostic = %+v, want unavailable", status)
	}
}
