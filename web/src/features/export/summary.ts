import type { EditableProjectItem } from "../projects/model";
import { segmentIncluded, type Segment } from "../segments/model";

export type ExportSummary = {
  id: string;
  name: string;
  ranges: Segment[];
  duration: number;
  outputs: number;
  includedSegments: number;
  excludedSegments: number;
  mediaId: string;
  filenamePreviews: string[];
};

export function exportRanges(segments: Segment[], selection: string, duration: number): Segment[] {
  const included = segments.filter(segmentIncluded);
  if (selection !== "gaps") return included;
  const gaps: Segment[] = [];
  let cursor = 0;
  for (const segment of included.sort((a, b) => a.startMs - b.startMs)) {
    if (cursor < segment.startMs) gaps.push({ startMs: cursor, endMs: segment.startMs });
    cursor = Math.max(cursor, segment.endMs);
  }
  if (cursor < duration) gaps.push({ startMs: cursor, endMs: duration });
  return gaps;
}

function previewFilename(item: EditableProjectItem, number: number) {
  const { filenameTemplate, container = "mkv", mode = "merge" } = item.exportOptions;
  const values: Record<string, string> = {
    source: item.media.name.replace(/\.[^.]+$/, ""),
    segment: String(number),
    mode,
    ext: container,
    date: "YYYYMMDD",
    time: "HHMMSS",
  };
  const name = (filenameTemplate ?? "{source}-{segment}.{ext}")
    .replace(/\{(\w+)\}/g, (token, key: string) => values[key] ?? token)
    .replace(/[^\p{L}\p{Nd}._-]/gu, "_")
    .replace(/^[._]+|[._]+$/g, "");
  const extension = "." + container;
  const base = name.endsWith(extension) ? name.slice(0, -extension.length) : name;
  return (base || "cut") + "-…" + extension;
}

export function summarizeExports(items: EditableProjectItem[]): ExportSummary[] {
  return items.map((item) => {
    const options = item.exportOptions;
    const sourceSegments = item.timeline.present.segments;
    const included = sourceSegments.filter(segmentIncluded);
    const ranges = exportRanges(
      sourceSegments,
      options.selection ?? "segments",
      item.media.durationMs,
    );
    const outputs = ranges.length && options.mode !== "separate" ? 1 : ranges.length;
    const filenamePreviews = Array.from({ length: Math.min(outputs, 5) }, (_, index) =>
      previewFilename(item, index + 1),
    );
    return {
      id: item.id,
      name: item.media.name,
      ranges,
      duration: ranges.reduce((total, range) => total + range.endMs - range.startMs, 0),
      outputs,
      includedSegments: included.length,
      excludedSegments: sourceSegments.length - included.length,
      mediaId: item.media.id,
      filenamePreviews,
    };
  });
}
