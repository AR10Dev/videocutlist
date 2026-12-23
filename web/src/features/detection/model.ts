import type * as EffectApiTypes from "../../generated/effect-api";
import type { Segment } from "../segments/model";

export type DetectionKind = EffectApiTypes.DetectionInput["kind"];
type RangeCandidate = Extract<
  NonNullable<EffectApiTypes.DetectionJob["candidates"]>[number],
  { source: "silence" | "black" }
>;
export type Candidate = NonNullable<EffectApiTypes.DetectionJob["candidates"]>[number];
export type DetectionProject = {
  id: string;
  mediaId: string;
  revision: number;
  segments: Segment[];
};

type CandidateFields = {
  startMs?: unknown;
  endMs?: unknown;
  pointMs?: unknown;
};

export type CandidateSkipReason = "stale" | "invalid" | "overlap" | "point";
export type SkippedCandidate = {
  candidate: Candidate;
  reason: CandidateSkipReason;
};

export type CandidateAcceptance = {
  segments: Segment[];
  accepted: RangeCandidate[];
  skipped: SkippedCandidate[];
};

const validSources = new Set<DetectionKind>(["silence", "black", "scene"]);
const fieldsOf = (candidate: Candidate) => candidate as CandidateFields;

export function candidatePointMs(candidate: Candidate): number | undefined {
  if (candidate.source !== "scene") return undefined;
  const fields = fieldsOf(candidate);
  if (Number.isInteger(fields.pointMs)) return fields.pointMs as number;
  if (
    Number.isInteger(fields.startMs) &&
    Number.isInteger(fields.endMs) &&
    (fields.endMs as number) - (fields.startMs as number) === 1
  )
    return fields.startMs as number;
  return undefined;
}

export function candidateRange(
  candidate: Candidate,
  durationMs = Infinity,
  padding = 0,
): { startMs: number; endMs: number } | undefined {
  if (candidate.source === "scene") return undefined;
  const fields = fieldsOf(candidate);
  if (!Number.isInteger(fields.startMs) || !Number.isInteger(fields.endMs)) return undefined;
  const startMs = fields.startMs as number;
  const endMs = fields.endMs as number;
  if (startMs < 0 || endMs <= startMs || endMs > durationMs) return undefined;
  return { startMs: Math.max(0, startMs - padding), endMs: Math.min(durationMs, endMs + padding) };
}

function candidateSkipReason(
  candidate: Candidate,
  project: DetectionProject,
  durationMs: number,
): CandidateSkipReason | undefined {
  if (
    candidate.projectId !== project.id ||
    candidate.mediaId !== project.mediaId ||
    candidate.projectRevision !== project.revision
  )
    return "stale";
  if (
    !candidate.id ||
    !validSources.has(candidate.source) ||
    !Number.isFinite(durationMs) ||
    durationMs < 0
  )
    return "invalid";
  if (candidate.source === "scene") {
    const point = candidatePointMs(candidate);
    return point === undefined || point < 0 || point > durationMs ? "invalid" : "point";
  }
  if (!candidateRange(candidate, durationMs)) return "invalid";
  return undefined;
}

const overlaps = (
  candidate: { startMs: number; endMs: number },
  segment: { startMs: number; endMs: number },
) => candidate.startMs < segment.endMs && segment.startMs < candidate.endMs;

const sortStart = (candidate: Candidate) =>
  candidateRange(candidate)?.startMs ?? candidatePointMs(candidate) ?? Number.MAX_SAFE_INTEGER;

export function acceptCandidates(
  candidates: Candidate[],
  project: DetectionProject,
  durationMs: number,
  padding = 0,
): CandidateAcceptance {
  const accepted: RangeCandidate[] = [];
  const skippedWithIndex: { skipped: SkippedCandidate; index: number }[] = [];
  const ordered = candidates
    .map((candidate, index) => ({ candidate, index }))
    .sort((a, b) => sortStart(a.candidate) - sortStart(b.candidate) || a.index - b.index);

  for (const { candidate, index } of ordered) {
    const reason = candidateSkipReason(candidate, project, durationMs);
    if (reason) {
      skippedWithIndex.push({ skipped: { candidate, reason }, index });
      continue;
    }
    const range = candidateRange(candidate, durationMs, padding);
    if (!range) {
      skippedWithIndex.push({ skipped: { candidate, reason: "invalid" }, index });
      continue;
    }
    if (
      project.segments.some((segment) => overlaps(range, segment)) ||
      accepted.some((item) => overlaps(range, item))
    ) {
      skippedWithIndex.push({ skipped: { candidate, reason: "overlap" }, index });
      continue;
    }
    accepted.push({ ...candidate, ...range } as RangeCandidate);
  }

  const skipped = skippedWithIndex.sort((a, b) => a.index - b.index).map(({ skipped }) => skipped);
  const segments = [
    ...project.segments,
    ...accepted.map((candidate) => ({
      startMs: candidate.startMs,
      endMs: candidate.endMs,
      label: candidate.source,
      included: true,
    })),
  ];
  return { segments, accepted, skipped };
}

export function skippedCandidateSummary(skipped: SkippedCandidate[]) {
  const counts = new Map<CandidateSkipReason, number>();
  for (const { reason } of skipped) counts.set(reason, (counts.get(reason) ?? 0) + 1);
  const labels: [CandidateSkipReason, string][] = [
    ["stale", "stale"],
    ["invalid", "invalid"],
    ["overlap", "overlapping"],
    ["point", "scene points"],
  ];
  return labels
    .filter(([reason]) => counts.has(reason))
    .map(([reason, label]) => `${counts.get(reason)} ${label}`)
    .join(", ");
}
