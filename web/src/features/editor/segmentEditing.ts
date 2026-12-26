import { newSegmentId, segmentIncluded, validateSegments, type Segment } from "../segments/model";

export type SelectionAction = "include" | "exclude" | "delete";

export const editSelectedSegments = (
  segments: Segment[],
  selectedIds: ReadonlySet<string>,
  action: SelectionAction,
) => {
  const selected = (segment: Segment) => segment.id !== undefined && selectedIds.has(segment.id);
  if (action === "delete") {
    const remaining = segments.filter((segment) => !selected(segment));
    return remaining.length === segments.length ? segments : remaining;
  }
  const included = action === "include";
  const needsChange = (segment: Segment) =>
    selected(segment) && segmentIncluded(segment) !== included;
  if (!segments.some(needsChange)) return segments;
  return segments.map((segment) => (needsChange(segment) ? { ...segment, included } : segment));
};

export const removeSegment = (segments: Segment[], index: number) =>
  segments.filter((_, current) => current !== index);

export const moveSegment = (segments: Segment[], index: number, target: number) => {
  if (index === target || !segments[index] || !segments[target]) return segments;
  const next = [...segments];
  next.splice(index, 1);
  next.splice(target, 0, segments[index]);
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

export type CutPart = "body" | "start" | "end";

export function previewCutDrag(
  segments: Segment[],
  segment: Segment,
  part: CutPart,
  {
    positionMs,
    durationMs,
    playheadMs,
    snapDistanceMs,
  }: {
    positionMs: number;
    durationMs: number;
    playheadMs: number;
    snapDistanceMs: number;
  },
) {
  const length = segment.endMs - segment.startMs;
  const [min, max] =
    part === "body"
      ? [0, durationMs - length]
      : segmentBoundaryLimits(segments, segment, part, durationMs);
  const position = Math.max(min, Math.min(max, Math.round(positionMs)));
  const overlaps = (start: number) =>
    part === "body" &&
    segments.some(
      (other) => other !== segment && start < other.endMs && start + length > other.startMs,
    );
  let value = position;
  let snapMs: number | undefined;
  const consider = (edge: number, offset = 0) => {
    const candidate = edge - offset;
    const distance = Math.abs(candidate - position);
    if (candidate < min || candidate > max || distance > snapDistanceMs) return;
    if (snapMs !== undefined && distance >= Math.abs(value - position)) return;
    if (overlaps(candidate)) return;
    value = candidate;
    snapMs = edge;
  };
  if (snapDistanceMs > 0) {
    if (part === "body") {
      for (const other of segments) {
        if (other === segment) continue;
        consider(other.endMs);
        consider(other.startMs, length);
      }
      consider(playheadMs, length);
    } else {
      consider(part === "start" ? min : max);
    }
    consider(playheadMs);
  }
  const startMs = part === "end" ? segment.startMs : value;
  const endMs = part === "body" ? startMs + length : part === "end" ? value : segment.endMs;
  return { segment, startMs, endMs, snapMs, blocked: overlaps(value) };
}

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
