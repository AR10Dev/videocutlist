package transport

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"reflect"
	"testing"
)

func TestJSONV2GeneratedCollectionsAndOptionalValues(t *testing.T) {
	for _, test := range []struct {
		value MediaPage
		want  string
	}{
		{MediaPage{}, `{"items":[]}`},
		{MediaPage{Items: []Media{}}, `{"items":[]}`},
		{MediaPage{NextCursor: NewNullNullable[string]()}, `{"items":[],"nextCursor":null}`},
		{MediaPage{NextCursor: NewNullableWithValue("")}, `{"items":[],"nextCursor":""}`},
		{MediaPage{NextCursor: NewNullableWithValue("next-page")}, `{"nextCursor":"next-page","items":[]}`},
	} {
		data, err := json.Marshal(test.value)
		if err != nil {
			t.Fatal(err)
		}
		assertSameJSON(t, data, []byte(test.want))
		var decoded MediaPage
		if err := json.Unmarshal(data, &decoded); err != nil {
			t.Fatal(err)
		}
		if decoded.NextCursor.IsZero() != test.value.NextCursor.IsZero() || decoded.NextCursor.IsNull() != test.value.NextCursor.IsNull() {
			t.Fatalf("lost nullable state: %s", data)
		}
		reencoded, err := json.Marshal(decoded)
		if err != nil {
			t.Fatal(err)
		}
		assertSameJSON(t, reencoded, data)
	}
	data, err := json.Marshal(Segment{Included: new(false), Id: new("")})
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]jsontext.Value
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	if string(fields["included"]) != "false" || string(fields["id"]) != `""` || string(fields["startMs"]) != "0" {
		t.Fatalf("lost explicit zero values: %s", data)
	}
	data, err = json.Marshal(ProjectExportOptions{StreamIndexes: new([]int{})})
	if err != nil {
		t.Fatal(err)
	}
	assertSameJSON(t, data, []byte(`{"streamIndexes":[]}`))
}

func TestJSONV2GeneratedUnionRejectsInvalidSyntax(t *testing.T) {
	for _, body := range []string{`{"id":"a","id":"b"}`, "{\"id\":\"\xff\"}", `{} {}`} {
		var detection DetectionCandidate
		if json.Unmarshal([]byte(body), &detection) == nil {
			t.Fatalf("detection accepted %q", body)
		}
		var automation Automation200JSONResponseBody
		if json.Unmarshal([]byte(body), &automation) == nil {
			t.Fatalf("automation accepted %q", body)
		}
	}
	var detection DetectionCandidate
	data, err := json.Marshal(detection)
	if err != nil || string(data) != "null" {
		t.Fatalf("zero union: %s (%v)", data, err)
	}
}

func assertSameJSON(t *testing.T, got, want []byte) {
	t.Helper()
	var actual, expected any
	if err := json.Unmarshal(got, &actual); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(want, &expected); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(actual, expected) {
		t.Fatalf("JSON mismatch:\ngot  %s\nwant %s", got, want)
	}
}
