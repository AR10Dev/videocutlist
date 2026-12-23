package interchange

import (
	"slices"
	"testing"

	"videocutlist/internal/projects/model"
)

func TestReorderedCutsRoundTrip(t *testing.T) {
	want := []model.Segment{
		{StartMS: 3000, EndMS: 4000, Included: true},
		{StartMS: 1000, EndMS: 3000, Label: "first  cut", Included: true},
	}
	for _, tc := range []struct {
		name   string
		export func([]model.Segment) ([]byte, error)
		parse  func([]byte, int64) ([]model.Segment, error)
		text   string
	}{
		{"legacy CSV", ExportCSV, ParseCSV, "start,end,label\n00:00:03.000,00:00:04.000,\n00:00:01.000,00:00:03.000,first  cut\n"},
		{"chapters", ExportChapters, ParseChapters, "00:00:03.000 --> 00:00:04.000\n00:00:01.000 --> 00:00:03.000 first  cut\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := slices.Clone(want)
			data, err := tc.export(input)
			if err != nil || string(data) != tc.text || !slices.Equal(input, want) {
				t.Fatalf("export = %q, %v; input = %+v", data, err, input)
			}
			got, err := tc.parse(data, 5000)
			if err != nil || !slices.Equal(got, want) {
				t.Fatalf("parse = %+v, %v; want %+v", got, err, want)
			}
		})
	}
}

func TestCSVIncludedColumn(t *testing.T) {
	segments := []model.Segment{
		{EndMS: 1000, Label: "default"},
		(model.Segment{StartMS: 2000, EndMS: 3000}).WithIncluded(false),
	}
	data, err := ExportCSV(segments)
	const want = "start,end,label,included\n00:00:00.000,00:00:01.000,default,true\n00:00:02.000,00:00:03.000,,false\n"
	if err != nil || string(data) != want {
		t.Fatalf("ExportCSV = %q, %v", data, err)
	}
	got, err := ParseCSV(data, 3000)
	if err != nil || len(got) != 2 || !got[0].IsIncluded() || got[1].IsIncluded() {
		t.Fatalf("ParseCSV = %+v, %v", got, err)
	}
	chapters, err := ExportChapters(got)
	if err != nil || string(chapters) != "00:00:00.000 --> 00:00:01.000 default\n00:00:02.000 --> 00:00:03.000\n" {
		t.Fatalf("ExportChapters = %q, %v", chapters, err)
	}
}

func TestParseChaptersOmittedLabel(t *testing.T) {
	got, err := ParseChapters([]byte("0 intro\n1 --> 2  \n3 final\n"), 4000)
	want := []model.Segment{
		{EndMS: 1000, Label: "intro", Included: true},
		{StartMS: 1000, EndMS: 2000, Included: true},
		{StartMS: 3000, EndMS: 4000, Label: "final", Included: true},
	}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("ParseChapters = %+v, %v; want %+v", got, err, want)
	}
}

func TestParseRejectsInvalidRangesAndColumns(t *testing.T) {
	for _, text := range []string{
		"0 --> 0", "1 --> 0 title", "1 --> 1", "2 --> 1", "0 --> 6", "1 -->", "1 --> bad",
		"2 --> 4\n0 --> 1\n1 --> 3", "2 later\n1 earlier",
	} {
		if _, err := ParseChapters([]byte(text), 5000); err == nil {
			t.Errorf("ParseChapters accepted %q", text)
		}
	}
	for _, text := range []string{
		"label\n2,4,\n0,1,\n1,3,", "label\n1,1,", "label\n1,0,", "label\n0,6,",
		"label\n0,1,,false", "label,other\n0,1,,true", "label,included\n0,1,", "label,included\n0,1,,bad",
	} {
		if _, err := ParseCSV([]byte("start,end,"+text), 5000); err == nil {
			t.Errorf("ParseCSV accepted %q", text)
		}
	}
}

func TestExportRejectsInvalidRanges(t *testing.T) {
	for _, segments := range [][]model.Segment{
		{{StartMS: -1, EndMS: 1}}, {{StartMS: 1, EndMS: 1}}, {{StartMS: 2, EndMS: 1}},
		{{StartMS: 2, EndMS: 4}, {EndMS: 1}, {StartMS: 1, EndMS: 3}},
	} {
		if _, err := ExportCSV(segments); err == nil {
			t.Errorf("ExportCSV accepted %+v", segments)
		}
		if _, err := ExportChapters(segments); err == nil {
			t.Errorf("ExportChapters accepted %+v", segments)
		}
	}
}
