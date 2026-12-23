import { expect, it } from "@effect/vitest";
import {
  editSelectedSegments,
  previewCutDrag,
  moveSegment,
  resizeSegmentInteractive,
  segmentBoundaryLimits,
} from "./segmentEditing";

const earlier = { startMs: 100, endMs: 200 };
const middle = { startMs: 300, endMs: 400 };
const later = { startMs: 500, endMs: 600 };
const segments = [later, earlier, middle];

it("edits selected cut IDs without changing export order or touching other cuts", () => {
  const cuts = [
    { ...later, id: "c", label: "Last" },
    { ...earlier, id: "a" },
    { ...middle, id: "b", included: false },
  ];
  const selected = new Set(["b", "missing", "c"]);
  const excluded = editSelectedSegments(cuts, selected, "exclude");
  expect(excluded).toEqual([{ ...cuts[0], included: false }, cuts[1], cuts[2]]);
  expect(editSelectedSegments(excluded, selected, "exclude")).toBe(excluded);
  expect(editSelectedSegments(excluded, selected, "include")).toEqual([
    { ...cuts[0], included: true },
    cuts[1],
    { ...cuts[2], included: true },
  ]);
  expect(editSelectedSegments(cuts, selected, "delete")).toEqual([cuts[1]]);
  expect(editSelectedSegments(cuts, new Set(["missing"]), "delete")).toBe(cuts);
  expect(editSelectedSegments(cuts, new Set(), "exclude")).toBe(cuts);
  expect(editSelectedSegments(cuts, new Set(["a", "c"]), "include")).toBe(cuts);
});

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

it("snaps either edge without confusing source position with export order", () => {
  const preview = (at: number, part: "start" | "end" | "body" = "body", tolerance = 10) =>
    previewCutDrag(segments, middle, part, {
      positionMs: at,
      durationMs: 1000,
      playheadMs: 345,
      snapDistanceMs: tolerance,
    });
  expect(preview(204)).toMatchObject({ startMs: 200, endMs: 300, snapMs: 200 });
  expect(preview(392)).toMatchObject({ startMs: 400, endMs: 500, snapMs: 500 });
  expect(preview(249)).toMatchObject({ startMs: 245, endMs: 345, snapMs: 345 });
  expect(preview(341)).toMatchObject({ startMs: 345, endMs: 445, snapMs: 345 });
  expect(preview(341, "body", 0)).toMatchObject({ startMs: 341, endMs: 441, snapMs: undefined });
  expect(preview(450).blocked).toBe(true);
  expect(
    previewCutDrag(segments, middle, "body", {
      positionMs: 402,
      durationMs: 1000,
      playheadMs: 502,
      snapDistanceMs: 10,
    }),
  ).toMatchObject({
    startMs: 400,
    endMs: 500,
    snapMs: 500,
    blocked: false,
  });
  expect(preview(980)).toMatchObject({ startMs: 900, endMs: 1000 });
  expect(preview(202, "start").startMs).toBe(200);
  expect(preview(351, "end").endMs).toBe(345);
  expect(preview(520, "end", 0).endMs).toBe(500);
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
