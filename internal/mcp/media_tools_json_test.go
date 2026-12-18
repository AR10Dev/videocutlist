package mcp

import (
	"encoding/json/jsontext"
	"testing"
)

func TestDecodeToolArgumentsStrictJSONV2(t *testing.T) {
	for _, body := range []string{
		`{"id":"a","id":"b"}`, `{"ID":"a"}`, `{"extra":true}`, `{"id":"a"} {}`, "{\"id\":\"\xff\"}", `[]`, `null`,
	} {
		var args struct {
			ID string `json:"id"`
		}
		if decodeToolArguments(jsontext.Value(body), &args) == nil {
			t.Fatalf("accepted %q", body)
		}
	}
	var args struct {
		ID string `json:"id"`
	}
	if err := decodeToolArguments(jsontext.Value(`{"id":"valid"}`), &args); err != nil || args.ID != "valid" {
		t.Fatalf("valid arguments: %v, %#v", err, args)
	}
}
