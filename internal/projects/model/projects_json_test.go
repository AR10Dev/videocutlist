package model

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"testing"
)

func TestSegmentJSONDefaults(t *testing.T) {
	for _, test := range []struct {
		body     string
		included bool
	}{
		{`{"startMs":0,"endMs":1}`, true},
		{`{"startMs":0,"endMs":1,"included":null}`, true},
		{`{"startMs":0,"endMs":1,"included":false}`, false},
		{`{"startMs":0,"endMs":1,"included":true}`, true},
	} {
		var segment Segment
		if err := json.Unmarshal([]byte(test.body), &segment); err != nil {
			t.Fatal(err)
		}
		if segment.Included != test.included || segment.IsIncluded() != test.included {
			t.Fatalf("%s: %#v", test.body, segment)
		}
		data, err := json.Marshal(segment)
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]jsontext.Value
		if err := json.Unmarshal(data, &fields); err != nil {
			t.Fatal(err)
		}
		if string(fields["startMs"]) != "0" || string(fields["included"]) != map[bool]string{true: "true", false: "false"}[test.included] {
			t.Fatalf("lost required zero/false: %s", data)
		}
	}
}

func TestCandidateJSONPointZeroAndLegacy(t *testing.T) {
	for _, test := range []struct {
		body    string
		pointMs string
	}{
		{`{"source":"scene","pointMs":0}`, "0"},
		{`{"source":"scene","startMs":1234,"endMs":1235,"confidence":0.5}`, "1234"},
		{`{"source":"scene","startMs":0,"endMs":1,"confidence":0.5}`, "0"},
	} {
		body := test.body
		var candidate Candidate
		if err := json.Unmarshal([]byte(body), &candidate, json.RejectUnknownMembers(true)); err != nil {
			t.Fatal(err)
		}
		data, err := json.Marshal(candidate)
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]jsontext.Value
		if err := json.Unmarshal(data, &fields); err != nil {
			t.Fatal(err)
		}
		if string(fields["pointMs"]) != test.pointMs || fields["startMs"] != nil || fields["endMs"] != nil || fields["confidence"] != nil {
			t.Fatalf("wrong point contract: %s", data)
		}
	}
	for _, body := range []string{`{"source":"scene","unknown":0}`, `{"source":"scene","pointMs":0,"pointMs":1}`, "{\"id\":\"\xff\"}"} {
		var candidate Candidate
		if json.Unmarshal([]byte(body), &candidate, json.RejectUnknownMembers(true)) == nil {
			t.Fatalf("accepted %q", body)
		}
	}
}
