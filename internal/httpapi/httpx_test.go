package httpapi

import (
	"encoding/json/v2"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"videocutlist/internal/projects/model"
)

func TestReadJSONStrictV2(t *testing.T) {
	for name, body := range map[string]string{
		"duplicate":         `{"name":"a","name":"b"}`,
		"escaped duplicate": `{"name":"a","\u006eame":"b"}`,
		"invalid UTF8":      "{\"name\":\"\xff\"}",
		"case":              `{"Name":"a"}`,
		"unknown":           `{"other":true}`,
		"trailing":          `{"name":"a"} {}`,
	} {
		t.Run(name, func(t *testing.T) {
			var value struct {
				Name string `json:"name"`
			}
			if err := ReadJSON(httptest.NewRequest("POST", "/", strings.NewReader(body)), &value); err == nil {
				t.Fatal("accepted invalid body")
			}
		})
	}
	var value struct {
		Name string `json:"name"`
	}
	if err := ReadJSON(httptest.NewRequest("POST", "/", strings.NewReader(" {\"name\":\"ok\"} \n")), &value); err != nil || value.Name != "ok" {
		t.Fatalf("valid body: %v, %#v", err, value)
	}
}

func TestReadJSONCustomSegmentInheritsStrictness(t *testing.T) {
	for _, body := range []string{`{"startMs":0,"endMs":1,"extra":true}`, `{"startMs":0,"StartMs":1}`, `{"included":true,"included":false}`, "{\"label\":\"\xff\"}"} {
		var value model.Segment
		if err := ReadJSON(httptest.NewRequest("POST", "/", strings.NewReader(body)), &value); err == nil {
			t.Fatalf("accepted %q", body)
		}
	}
}

func TestProjectInputRequiredFieldsAndDefaults(t *testing.T) {
	for _, missing := range []string{"revision", "schemaVersion", "name", "items"} {
		fields := map[string]any{"revision": 1, "schemaVersion": 2, "name": "project", "items": []any{}}
		delete(fields, missing)
		body, err := json.Marshal(fields)
		if err != nil {
			t.Fatal(err)
		}
		var input ProjectInput
		if err := json.Unmarshal(body, &input); err == nil {
			t.Fatalf("accepted missing %s", missing)
		}
	}
	for _, body := range []string{
		`{"revision":1,"schemaVersion":2,"name":"p","items":[],"Revision":2}`,
		`{"revision":1,"schemaVersion":2,"name":"p","items":[{"id":"i","mediaId":"m","segments":[{"startMs":0,"endMs":1,"unknown":1}]}]}`,
	} {
		var input ProjectInput
		if json.Unmarshal([]byte(body), &input) == nil {
			t.Fatalf("accepted %s", body)
		}
	}
	var input ProjectInput
	body := `{"revision":1,"schemaVersion":2,"name":"p","items":[{"id":"i","mediaId":"m","segments":[{"startMs":0,"endMs":1},{"startMs":1,"endMs":2,"included":false}]}]}`
	if err := json.Unmarshal([]byte(body), &input); err != nil {
		t.Fatal(err)
	}
	segments := input.input().Document.Items[0].Segments
	if !segments[0].IsIncluded() || segments[1].IsIncluded() {
		t.Fatalf("lost included defaults: %#v", segments)
	}
}

func TestWriteJSONMarshalFailureDoesNotCommitSuccess(t *testing.T) {
	writer := httptest.NewRecorder()
	WriteJSON(writer, http.StatusCreated, map[string]any{"partial": "must not escape", "invalid": math.NaN()})
	if writer.Code != http.StatusInternalServerError || strings.Contains(writer.Body.String(), "must not escape") || !strings.Contains(writer.Body.String(), "response_encoding_failed") {
		t.Fatalf("status %d: %s", writer.Code, writer.Body)
	}
	var value any
	if err := json.Unmarshal(writer.Body.Bytes(), &value); err != nil {
		t.Fatal(err)
	}
}
