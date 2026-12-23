package export

import (
	"cmp"
	"fmt"
	"slices"
	"videocutlist/internal/projects/model"
)

// PlanRanges is shared by preflight, batch admission and the worker.
func PlanRanges(segments []model.Segment, selection, mode string, duration int64) ([]model.Segment, *Finding) {
	ranges := ResolveRanges(segments, selection, duration)
	switch {
	case len(ranges) == 0:
		return nil, &Finding{Severity: "blocked", Code: "empty_selection", Message: "No time ranges remain for the selected export."}
	case mode == "separate" && len(ranges) > MaxExportOutputs:
		return nil, &Finding{Severity: "blocked", Code: "too_many_outputs", Message: fmt.Sprintf("Separate exports support at most %d outputs.", MaxExportOutputs)}
	}
	return ranges, nil
}

func rangeDuration(segments []model.Segment) int64 {
	var duration int64
	for _, segment := range segments {
		duration += segment.EndMS - segment.StartMS
	}
	return duration
}

func ResolveRanges(segments []model.Segment, selection string, duration int64) []model.Segment {
	included := make([]model.Segment, 0, len(segments))
	for _, segment := range segments {
		if segment.IsIncluded() {
			included = append(included, segment)
		}
	}
	if selection != "gaps" {
		return included
	}
	slices.SortFunc(included, func(a, b model.Segment) int { return cmp.Compare(a.StartMS, b.StartMS) })
	var gaps []model.Segment
	cursor := int64(0)
	for _, segment := range included {
		if cursor < segment.StartMS {
			gaps = append(gaps, model.Segment{StartMS: cursor, EndMS: segment.StartMS})
		}
		if segment.EndMS > cursor {
			cursor = segment.EndMS
		}
	}
	if cursor < duration {
		gaps = append(gaps, model.Segment{StartMS: cursor, EndMS: duration})
	}
	return gaps
}
