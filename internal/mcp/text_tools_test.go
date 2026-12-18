package mcp

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	store "videocutlist/internal/db"
	librarymedia "videocutlist/internal/library/media"
	"videocutlist/internal/texttracks"
)

type textToolMedia struct {
	items map[string]librarymedia.Media
}

func (m textToolMedia) List(context.Context, string, int) (librarymedia.MediaPage, error) {
	return librarymedia.MediaPage{}, nil
}

func (m textToolMedia) Get(_ context.Context, id string) (librarymedia.Media, error) {
	return m.items[id], nil
}

type textToolService struct {
	gets int
}

func (textToolService) List(context.Context, string) ([]texttracks.Track, error) {
	return []texttracks.Track{{StreamIndex: 2, Codec: "subrip", Supported: true}}, nil
}

func (s *textToolService) Get(context.Context, string, int) (texttracks.TrackText, error) {
	s.gets++
	return texttracks.TrackText{Track: texttracks.Track{StreamIndex: 2, Codec: "subrip", Supported: true}, Cues: []texttracks.Cue{{StartMS: 100, EndMS: 500, Text: "secret caption"}}}, nil
}

func TestTextTrackToolsAuthorizeEachMediaResource(t *testing.T) {
	media := textToolMedia{items: map[string]librarymedia.Media{
		"m_allowed": {ID: "m_allowed", RootID: "root_one"},
		"m_other":   {ID: "m_other", RootID: "root_two"},
	}}
	service := &textToolService{}
	tools := TextTrackTools(media, service)
	if len(tools) != 2 || tools[0].Permission != PermissionMediaRead || tools[1].Permission != PermissionMediaRead {
		t.Fatalf("unexpected tools: %+v", tools)
	}
	request := httptest.NewRequest("POST", "/mcp", nil).WithContext(t.Context())
	context := Context{Request: request}
	allowed := Credential{Permissions: []Permission{PermissionMediaRead}, MediaScope: MediaScope{Kind: MediaScopeMedia, MediaIDs: []string{"m_allowed"}}}
	arguments := []jsontext.Value{jsontext.Value(`{"mediaId":"m_allowed"}`), jsontext.Value(`{"mediaId":"m_allowed","streamIndex":2}`)}
	for i, tool := range tools {
		resource, err := tool.Resource(context, arguments[i])
		if err != nil {
			t.Fatal(err)
		}
		if resource.MediaID != "m_allowed" || resource.RootID != "root_one" || !allowed.Allows(tool.Permission, resource) {
			t.Fatalf("resource is not correctly scoped: %+v", resource)
		}
	}
	deniedRaw := jsontext.Value(`{"mediaId":"m_other"}`)
	resource, err := tools[0].Resource(context, deniedRaw)
	if err != nil {
		t.Fatal(err)
	}
	if allowed.Allows(tools[0].Permission, resource) {
		t.Fatalf("out-of-scope resource was authorized: %+v", resource)
	}
}

func TestGetTextTrackToolDeniesOutOfScopeBeforeExtraction(t *testing.T) {
	db, err := store.OpenDatabase(t.Context(), filepath.Join(t.TempDir(), "text-tools.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	repository, err := store.NewMCPStorage(db)
	if err != nil {
		t.Fatal(err)
	}
	credentials, err := NewCredentialStore(repository)
	if err != nil {
		t.Fatal(err)
	}
	created, err := credentials.Create(t.Context(), CredentialInput{
		Name: "Selected media reader", Permissions: []Permission{PermissionMediaRead},
		MediaScope:   MediaScope{Kind: MediaScopeMedia, MediaIDs: []string{"m_allowed"}},
		ProjectScope: ProjectScope{Kind: ProjectScopeAll}, ExpiresAt: new(time.Now().Add(time.Hour)),
	})
	if err != nil {
		t.Fatal(err)
	}
	media := textToolMedia{items: map[string]librarymedia.Media{"m_other": {ID: "m_other", RootID: "root_two"}}}
	service := &textToolService{}
	transport := &Transport{config: TransportConfig{Credentials: credentials, Tools: TextTrackTools(media, service)}}
	result, rpcErr := transport.callTool(httptest.NewRequest("POST", "/mcp", nil).WithContext(t.Context()), jsontext.Value(`{"name":"get_text_track","arguments":{"mediaId":"m_other","streamIndex":2}}`), created.Credential)
	if rpcErr != nil {
		t.Fatal(rpcErr)
	}
	if !result.IsError || service.gets != 0 {
		t.Fatalf("out-of-scope request reached extraction: result=%+v gets=%d", result, service.gets)
	}
	if errorData, ok := result.StructuredContent["error"].(map[string]any); !ok || errorData["code"] != "access_denied" {
		t.Fatalf("unexpected denial response: %+v", result.StructuredContent)
	}
}

func TestTextTrackToolsDiscloseCuesOnlyThroughGet(t *testing.T) {
	media := textToolMedia{items: map[string]librarymedia.Media{"m_allowed": {ID: "m_allowed", RootID: "root_one"}}}
	service := &textToolService{}
	tools := TextTrackTools(media, service)
	request := httptest.NewRequest("POST", "/mcp", nil).WithContext(t.Context())
	context := Context{Request: request}
	listResult, err := tools[0].Call(context, jsontext.Value(`{"mediaId":"m_allowed"}`))
	if err != nil {
		t.Fatal(err)
	}
	if service.gets != 0 {
		t.Fatal("listing tracks unexpectedly extracted cue text")
	}
	encoded, err := json.Marshal(listResult.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	if string(encoded) == "" || strings.Contains(string(encoded), "secret caption") {
		t.Fatalf("unexpected list response: %s", encoded)
	}
	getResult, err := tools[1].Call(context, jsontext.Value(`{"mediaId":"m_allowed","streamIndex":2}`))
	if err != nil {
		t.Fatal(err)
	}
	encoded, err = json.Marshal(getResult.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	if service.gets != 1 || !jsontext.Value(encoded).IsValid() || !strings.Contains(string(encoded), "secret caption") {
		t.Fatalf("get did not explicitly return cue text: %s", encoded)
	}
}
