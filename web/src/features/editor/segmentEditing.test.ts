import { expect, it } from "@effect/vitest";
import { moveSegment, resizeSegmentInteractive, segmentBoundaryLimits } from "./segmentEditing";

const earlier = { startMs: 100, endMs: 200 };
const middle = { startMs: 300, endMs: 400 };
const later = { startMs: 500, endMs: 600 };
const segments = [later, earlier, middle];

it("clamps trims to chronological neighbors without changing display order", () => {
  expect(segmentBoundaryLimits(segments, middle, "start", 1000)).toEqual([200, 399]);
  expect(segmentBoundaryLimits(segments, middle, "end", 1000)).toEqual([301, 500]);
  expect(resizeSegmentInteractive(segments, 2, "start", 0, 1000)).toEqual([
    later,
    earlier,
    { startMs: 200, endMs: 400 },
  ]);
  expect(resizeSegmentInteractive(segments, 2, "end", 1000, 1000)).toEqual([
    later,
    earlier,
    { startMs: 300, endMs: 500 },
  ]);
});

it("keeps each trim non-empty and inside the media", () => {
  expect(resizeSegmentInteractive([middle], 0, "start", -100, 1000)).toEqual([
    { startMs: 0, endMs: 400 },
  ]);
  expect(resizeSegmentInteractive([middle], 0, "end", 2000, 1000)).toEqual([
    { startMs: 300, endMs: 1000 },
  ]);
  expect(resizeSegmentInteractive([middle], 0, "start", 500, 1000)).toEqual([
    { startMs: 399, endMs: 400 },
  ]);
  expect(resizeSegmentInteractive([middle], 0, "end", 200, 1000)).toEqual([
    { startMs: 300, endMs: 301 },
  ]);
});

it("moves a cut to its new export index without swapping or retiming other cuts", () => {
  expect(moveSegment(segments, -1, 1)).toBe(segments);
  expect(moveSegment(segments, segments.length, -1)).toBe(segments);
  expect(moveSegment(segments, 0, -1)).toBe(segments);
  expect(moveSegment(segments, 0, 0)).toBe(segments);
  expect(moveSegment(segments, 0, 1)).toEqual([earlier, later, middle]);
  expect(moveSegment(segments, 0, 2)).toEqual([earlier, middle, later]);
  expect(moveSegment(segments, 2, 0)).toEqual([middle, later, earlier]);
});
