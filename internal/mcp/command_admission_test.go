package mcp

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"strings"
	"testing"
)

func TestCommandAdmissionPreservesLegacyJSONDigests(t *testing.T) {
	payloads := []struct {
		name          string
		operation     string
		target        string
		payload       any
		legacyFeature string
	}{
		{
			name:      "omitted segment IDs",
			operation: "update_cutlist",
			target:    "p_123",
			payload: struct {
				ProjectID        string             `json:"projectId"`
				ExpectedRevision int64              `json:"expectedRevision"`
				Operations       []cutlistOperation `json:"operations"`
			}{
				ProjectID:        "p_123",
				ExpectedRevision: 1,
				Operations:       []cutlistOperation{{Type: "remove", SegmentID: "s_123"}},
			},
			legacyFeature: `"segmentIds":null`,
		},
		{
			name:      "HTML-sensitive project name",
			operation: "create_project",
			target:    "c_json_test",
			payload: struct {
				Name     string   `json:"name"`
				MediaIDs []string `json:"mediaIds"`
			}{Name: "A&B", MediaIDs: []string{"m_123"}},
			legacyFeature: `"name":"A\u0026B"`,
		},
	}

	for _, test := range payloads {
		t.Run(test.name, func(t *testing.T) {
			legacyJSON, err := json.Marshal(test.payload)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(legacyJSON), test.legacyFeature) {
				t.Fatalf("legacy encoding %s does not contain %s", legacyJSON, test.legacyFeature)
			}
			expectedDigest := sha256.Sum256(legacyJSON)
			admission, err := mcpCommandAdmission("json-upgrade", "c_json_test", test.operation, test.target, test.payload)
			if err != nil {
				t.Fatal(err)
			}
			if got, want := admission.Digest, hex.EncodeToString(expectedDigest[:]); got != want {
				t.Fatalf("digest=%s, want legacy digest %s for %s", got, want, legacyJSON)
			}
		})
	}
}

func TestCommandAdmissionDeterministicJSON(t *testing.T) {
	expected := sha256.Sum256([]byte(`{"a":{"x":false,"y":0},"z":[]}`))
	for range 100 {
		payload := map[string]any{"z": []string{}, "a": map[string]any{"y": 0, "x": false}}
		admission, err := mcpCommandAdmission("json-test", "c_json_test", "export", "project", payload)
		if err != nil {
			t.Fatal(err)
		}
		if admission.Digest != hex.EncodeToString(expected[:]) {
			t.Fatalf("unstable hash: %s", admission.Digest)
		}
	}
	if _, err := mcpCommandAdmission("json-test", "c_json_test", "export", "project", map[string]any{"invalid": math.NaN()}); err == nil {
		t.Fatal("accepted non-JSON payload")
	}
}
