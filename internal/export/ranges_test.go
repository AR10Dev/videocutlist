package export

import (
	"reflect"
	"testing"
	"videocutlist/internal/projects/model"
)

func TestPlanRanges(t *testing.T) {
	whole := []model.Segment{{EndMS: 1000}}
	if _, blocked := PlanRanges(whole, "gaps", "merge", 1000); blocked == nil || blocked.Code != "empty_selection" {
		t.Fatalf("no gaps: %+v", blocked)
	}
	segments := make([]model.Segment, MaxExportOutputs+1)
	for i := range segments {
		segments[i] = model.Segment{StartMS: int64(i), EndMS: int64(i + 1)}
	}
	if _, blocked := PlanRanges(segments, "segments", "separate", 2000); blocked == nil || blocked.Code != "too_many_outputs" {
		t.Fatalf("too many separate files: %+v", blocked)
	}
	if _, blocked := PlanRanges(segments, "segments", "merge", 2000); blocked != nil {
		t.Fatal(blocked)
	}
}

func TestResolveRanges(t *testing.T) {
	segments := []model.Segment{
		{StartMS: 400, EndMS: 700},
		{StartMS: 100, EndMS: 500},
		(model.Segment{StartMS: 800, EndMS: 900}).WithIncluded(false),
	}
	original := append([]model.Segment(nil), segments...)
	for _, tc := range []struct {
		name, selection string
		want            []model.Segment
	}{
		{"included in project order", "segments", segments[:2]},
		{"complement merges overlap and ignores excluded", "gaps", []model.Segment{{StartMS: 0, EndMS: 100}, {StartMS: 700, EndMS: 1000}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := ResolveRanges(segments, tc.selection, 1000); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("ranges = %#v, want %#v", got, tc.want)
			}
		})
	}
	if !reflect.DeepEqual(segments, original) {
		t.Fatal("export changed project segment order")
	}
	if got := ResolveRanges(nil, "gaps", 1000); !reflect.DeepEqual(got, []model.Segment{{StartMS: 0, EndMS: 1000}}) {
		t.Fatalf("empty selection gaps = %#v", got)
	}
}
