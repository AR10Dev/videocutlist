import { newSegmentId, validateSegments, type Segment } from "../segments/model";

export const removeSegment = (segments: Segment[], index: number) =>
  segments.filter((_, current) => current !== index);

export const moveSegment = (segments: Segment[], index: number, direction: -1 | 1) => {
  const target = index + direction;
  const current = segments[index];
  const other = segments[target];
  if (!current || !other) return segments;
  const next = [...segments];
  [next[index], next[target]] = [other, current];
  return next;
};

export const segmentBoundaryLimits = (
  segments: Segment[],
  segment: Segment,
  boundary: "start" | "end",
  durationMs: number,
) => {
  if (boundary === "start") {
    let min = 0;
    for (const item of segments) if (item.endMs <= segment.startMs) min = Math.max(min, item.endMs);
    return [min, segment.endMs - 1] as const;
  }
  let max = durationMs;
  for (const item of segments) if (item.startMs >= segment.endMs) max = Math.min(max, item.startMs);
  return [segment.startMs + 1, max] as const;
};

export const resizeSegmentInteractive = (
  segments: Segment[],
  index: number,
  boundary: "start" | "end",
  valueMs: number,
  durationMs: number,
) => {
  const segment = segments[index];
  if (!segment) return segments;
  const [minimum, maximum] = segmentBoundaryLimits(segments, segment, boundary, durationMs);
  const value = Math.max(minimum, Math.min(maximum, Math.round(valueMs)));
  const replacement = {
    ...segment,
    startMs: boundary === "start" ? value : segment.startMs,
    endMs: boundary === "end" ? value : segment.endMs,
  };
  const updated = segments.map((item, position) => (position === index ? replacement : item));
  return validateSegments(updated, durationMs) ? segments : updated;
};

export const moveSegmentTo = (
  segments: Segment[],
  index: number,
  startMs: number,
  durationMs: number,
) => {
  const segment = segments[index];
  if (!segment) return segments;
  const length = segment.endMs - segment.startMs;
  const start = Math.max(0, Math.min(durationMs - length, Math.round(startMs)));
  const next = segments.map((item, position) =>
    position === index ? { ...item, startMs: start, endMs: start + length } : item,
  );
  return validateSegments(next, durationMs) ? segments : next;
};

export const splitSegment = (segments: Segment[], index: number, atMs: number) => {
  const segment = segments[index];
  const at = Math.round(atMs);
  if (!segment || at <= segment.startMs || at >= segment.endMs) return segments;
  return [
    ...segments.slice(0, index),
    { ...segment, endMs: at },
    {
      ...segment,
      startMs: at,
      ...(segment.id ? { id: newSegmentId() } : {}),
    },
    ...segments.slice(index + 1),
  ];
};
