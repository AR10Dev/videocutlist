import type * as EffectApiTypes from "../../generated/effect-api";

export type Segment = EffectApiTypes.Project["items"][number]["segments"][number];

const MAX_SEGMENT_LABEL_CODEPOINTS = 200;

export const validateSegmentLabel = (label: string): string | undefined =>
  Array.from(label).length > MAX_SEGMENT_LABEL_CODEPOINTS
    ? `Segment labels must be ${MAX_SEGMENT_LABEL_CODEPOINTS} Unicode characters or fewer.`
    : undefined;

export const segmentIncluded = (segment: Segment) => segment.included !== false;

export const newSegmentId = () => {
  const randomUUID = globalThis.crypto?.randomUUID?.();
  if (randomUUID) return `s_${randomUUID.replaceAll("-", "")}`;
  return `s_${Date.now().toString(36)}_${Math.random().toString(36).slice(2)}`;
};

const defaultSegmentName = /^Segment (\d+)$/;

export const nextSegmentName = (segments: Segment[]) => {
  const names = new Set(
    segments.flatMap((segment) => (typeof segment.label === "string" ? [segment.label] : [])),
  );
  let largest = 0;
  for (const name of names) {
    const match = defaultSegmentName.exec(name);
    if (match) largest = Math.max(largest, Number(match[1]));
  }
  let number = largest + 1;
  let name = `Segment ${String(number).padStart(3, "0")}`;
  while (names.has(name)) {
    number += 1;
    name = `Segment ${String(number).padStart(3, "0")}`;
  }
  return name;
};

const legacySegmentId = (scope: string, segment: Segment) => {
  let hash = 2166136261;
  const value = `${scope}:${segment.startMs}:${segment.endMs}`;
  for (let position = 0; position < value.length; position += 1) {
    hash ^= value.charCodeAt(position);
    hash = Math.imul(hash, 16777619);
  }
  return `s_legacy_${(hash >>> 0).toString(36)}`;
};

export const normalizeSegments = (segments: Segment[], scope = "media") => {
  const used = new Set<string>();
  return segments.map((segment, index) => {
    let id = segment.id || legacySegmentId(scope, segment);
    if (used.has(id)) id = `${id}_${index.toString(36)}`;
    used.add(id);
    return { ...segment, id, included: segmentIncluded(segment) };
  });
};

export function validateSegments(segments: Segment[], durationMs: number): string | undefined {
  const ordered = [...segments].sort((a, b) => a.startMs - b.startMs);
  let previousEnd: number | undefined;
  for (const segment of ordered) {
    if (typeof segment.label === "string") {
      const labelError = validateSegmentLabel(segment.label);
      if (labelError) return labelError;
    }
    if (!Number.isInteger(segment.startMs) || !Number.isInteger(segment.endMs))
      return "Markers use whole milliseconds.";
    if (segment.startMs < 0 || segment.endMs > durationMs || segment.startMs >= segment.endMs)
      return "Each segment must be inside the media and have In before Out.";
    if (previousEnd !== undefined && previousEnd > segment.startMs)
      return "Segments cannot overlap.";
    previousEnd = segment.endMs;
  }
}
