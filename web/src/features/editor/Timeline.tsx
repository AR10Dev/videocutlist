import { createEffect, createMemo, createSignal, For, onCleanup, Show } from "solid-js";
import { animate } from "motion";
import { viewportScale } from "../preview/assets";
import { formatTime } from "../preview/model";
import { segmentIncluded } from "../segments/model";
import {
  fitSelectionZoom,
  timelineNudgeMs,
  timelineTimeFromPointer,
  visibleTimelineWindow,
} from "./timeline";
import { useWorkspace } from "../../app/WorkspaceContext";
import { TimelineCanvas } from "./TimelineCanvas";
import { segmentBoundaryLimits } from "./segmentEditing";

function boundaryKeyValue(key: string, value: number, [min, max]: readonly [number, number]) {
  switch (key) {
    case "ArrowLeft":
    case "ArrowDown":
      return Math.max(min, value - timelineNudgeMs);
    case "ArrowRight":
    case "ArrowUp":
      return Math.min(max, value + timelineNudgeMs);
    case "Home":
      return min;
    case "End":
      return max;
  }
}

type DragTarget =
  | { kind: "playhead" | "draft-in" | "draft-out" }
  | { kind: "segment-start" | "segment-end"; index: number }
  | { kind: "segment-body"; index: number; offsetMs: number };

const segmentTone = (segment: { id?: string }) => {
  let hash = 0;
  for (const character of segment.id ?? "segment") hash = (hash * 31 + character.charCodeAt(0)) | 0;
  return Math.abs(hash) % 5;
};

export function Timeline() {
  const workspace = useWorkspace();
  let drag: { pointerId: number; lastX: number; target: DragTarget } | undefined;
  const [hoverMs, setHoverMs] = createSignal<number>();
  const zoom = () => workspace.editor.present().zoom;
  const [measuredWindow, setMeasuredWindow] = createSignal<{ startMs: number; endMs: number }>();
  const visibleWindow = () =>
    measuredWindow() ?? { startMs: 0, endMs: workspace.editor.duration() / zoom() };
  let scroller: HTMLDivElement | undefined;
  let timeline: HTMLDivElement | undefined;

  const pointerTime = (clientX: number) => {
    if (!timeline) return 0;
    const bounds = timeline.getBoundingClientRect();
    return timelineTimeFromPointer(clientX, bounds.left, bounds.width, workspace.editor.duration());
  };
  const updateWindow = () => {
    if (!scroller || !timeline || scroller.clientWidth === 0) return;
    const next = {
      ...visibleTimelineWindow(
        scroller.scrollLeft,
        scroller.clientWidth,
        timeline.getBoundingClientRect().width,
        workspace.editor.duration(),
      ),
      widthPx: scroller.clientWidth,
    };
    setMeasuredWindow(next);
    const current = workspace.visibleTimelineRange();
    if (
      current.startMs !== next.startMs ||
      current.endMs !== next.endMs ||
      current.widthPx !== next.widthPx
    )
      workspace.setVisibleTimelineRange(next);
  };
  const positionFromPointer = (clientX: number, target: DragTarget) => {
    const value = pointerTime(clientX);
    setHoverMs(value);
    if (target.kind === "playhead") workspace.editor.updateTimeline({ playheadMs: value });
    else if (target.kind === "draft-in")
      workspace.editor.previewMarker(
        "inMs",
        Math.min(value, workspace.editor.present().outMs ?? workspace.editor.duration()),
      );
    else if (target.kind === "draft-out")
      workspace.editor.previewMarker(
        "outMs",
        Math.max(value, workspace.editor.present().inMs ?? 0),
      );
    else if (target.kind === "segment-start")
      workspace.editor.previewSegment(target.index, { boundary: "start", valueMs: value });
    else if (target.kind === "segment-end")
      workspace.editor.previewSegment(target.index, { boundary: "end", valueMs: value });
    else if (target.kind === "segment-body")
      workspace.editor.previewSegment(target.index, { startMs: value - target.offsetMs });
  };
  const scaleTimeline = (scaleY: number) => {
    if (timeline && !globalThis.matchMedia("(prefers-reduced-motion: reduce)").matches)
      animate(timeline, { scaleY }, { duration: 0.1 });
  };
  const beginDrag = (target: DragTarget, event: PointerEvent) => {
    event.stopPropagation();
    if (drag || !event.isPrimary || event.button !== 0) return;
    event.preventDefault();
    if (target.kind === "segment-body") workspace.editor.setActiveSegmentIndex(target.index);
    workspace.editor.beginDrag();
    drag = { pointerId: event.pointerId, lastX: event.clientX, target };
    try {
      timeline?.setPointerCapture(event.pointerId);
    } catch {
      // Window listeners still track the pointer if the browser rejects capture.
    }
    if (target.kind === "playhead") positionFromPointer(event.clientX, target);
    else workspace.preview.pausePlayback();
    scaleTimeline(0.985);
  };
  const endDrag = (commit: boolean) => {
    if (!drag) return;
    const { pointerId, target } = drag;
    drag = undefined;
    if (timeline?.hasPointerCapture(pointerId)) timeline.releasePointerCapture(pointerId);
    if (commit) workspace.editor.commitDrag("index" in target ? "segment" : target.kind);
    else workspace.editor.cancelDrag();
    scaleTimeline(1);
  };
  const fitSelection = () => {
    const segment = workspace.editor.activeSegment();
    if (!segment || workspace.editor.duration() <= 0) return;
    workspace.editor.updateTimeline({
      zoom: fitSelectionZoom(workspace.editor.duration(), segment.startMs, segment.endMs),
    });
    requestAnimationFrame(() => {
      if (scroller && timeline) {
        const center =
          ((segment.startMs + segment.endMs) / 2 / workspace.editor.duration()) *
          timeline.clientWidth;
        scroller.scrollLeft = Math.max(0, center - scroller.clientWidth / 2);
      }
      updateWindow();
    });
  };
  const setZoom = (zoom: number) => {
    const anchorMs = hoverMs() ?? workspace.editor.playheadMs();
    workspace.editor.updateTimeline({ zoom: Math.max(1, Math.min(16, zoom)) });
    requestAnimationFrame(() => {
      if (scroller && timeline)
        scroller.scrollLeft =
          (anchorMs / workspace.editor.duration()) * timeline.clientWidth -
          scroller.clientWidth / 2;
      updateWindow();
    });
  };
  const onZoom = (event: Event) => setZoom(zoom() * (event as CustomEvent<number>).detail);
  const onFit = () => {
    workspace.editor.updateTimeline({ zoom: 1 });
    requestAnimationFrame(() => {
      if (scroller) scroller.scrollLeft = 0;
      updateWindow();
    });
  };
  globalThis.addEventListener("timeline-zoom", onZoom);
  globalThis.addEventListener("timeline-fit", onFit);
  globalThis.addEventListener("timeline-fit-selection", fitSelection);
  const resizeObserver = new ResizeObserver(updateWindow);
  onCleanup(() => {
    resizeObserver.disconnect();
    globalThis.removeEventListener("timeline-zoom", onZoom);
    globalThis.removeEventListener("timeline-fit", onFit);
    globalThis.removeEventListener("timeline-fit-selection", fitSelection);
  });
  createEffect(
    () => [workspace.editor.duration(), zoom()],
    () => {
      const frame = requestAnimationFrame(updateWindow);
      return () => cancelAnimationFrame(frame);
    },
  );
  const handlePointerMove = (event: PointerEvent) => {
    if (!drag || event.pointerId !== drag.pointerId || event.clientX === drag.lastX) return;
    drag.lastX = event.clientX;
    positionFromPointer(event.clientX, drag.target);
  };
  const handlePointerUp = (event: PointerEvent) => {
    if (event.pointerId === drag?.pointerId) endDrag(true);
  };
  const handlePointerCancel = (event: PointerEvent) => {
    if (event.pointerId === drag?.pointerId) endDrag(false);
  };
  const handleWindowBlur = () => endDrag(false);
  const handleKeyDown = (event: KeyboardEvent) => {
    const target = event.target;
    const isEditable =
      target instanceof HTMLElement &&
      target.closest("input, textarea, select, [contenteditable='true']");
    if (event.key !== "Escape" || !drag || isEditable || event.isComposing || event.keyCode === 229)
      return;
    event.preventDefault();
    event.stopPropagation();
    endDrag(false);
  };
  globalThis.addEventListener("pointermove", handlePointerMove);
  globalThis.addEventListener("pointerup", handlePointerUp);
  globalThis.addEventListener("pointercancel", handlePointerCancel);
  globalThis.addEventListener("blur", handleWindowBlur);
  globalThis.addEventListener("keydown", handleKeyDown, true);
  onCleanup(() => {
    endDrag(false);
    globalThis.removeEventListener("pointermove", handlePointerMove);
    globalThis.removeEventListener("pointerup", handlePointerUp);
    globalThis.removeEventListener("pointercancel", handlePointerCancel);
    globalThis.removeEventListener("blur", handleWindowBlur);
    globalThis.removeEventListener("keydown", handleKeyDown, true);
  });

  return (
    <div class="timeline-wrap">
      <div
        ref={(element) => {
          scroller = element;
          resizeObserver?.observe(element);
        }}
        class="timeline-scroll"
        role="group"
        aria-label="Timeline lanes"
        onScroll={updateWindow}
        onWheel={(event) => {
          if (zoom() <= 1 || !scroller) return;
          if (Math.abs(event.deltaX) > Math.abs(event.deltaY) || event.shiftKey) {
            event.preventDefault();
            scroller.scrollLeft += event.deltaX || event.deltaY;
          }
        }}
      >
        <div
          ref={(element) => (timeline = element)}
          class="timeline-visual"
          style={{ width: `${viewportScale(zoom()) * 100}%` }}
          onPointerDown={(event) => beginDrag({ kind: "playhead" }, event)}
          onPointerMove={(event) => {
            if (!drag && event.isPrimary) setHoverMs(pointerTime(event.clientX));
          }}
          onPointerLeave={() => !drag && setHoverMs()}
          onLostPointerCapture={handlePointerCancel}
        >
          <input
            class="timeline-playhead-input"
            aria-label="Timeline playhead"
            aria-describedby="timeline-description"
            aria-valuetext={`${formatTime(workspace.editor.playheadMs(), workspace.editor.duration())} of ${formatTime(workspace.editor.duration(), workspace.editor.duration())}`}
            type="range"
            min="0"
            max={workspace.editor.duration()}
            step="1"
            value={workspace.editor.playheadMs()}
            onInput={(event) =>
              workspace.editor.updateTimeline({ playheadMs: Number(event.currentTarget.value) })
            }
          />
          <div class="timeline-lane timeline-ruler" role="img" aria-label="Timeline ruler">
            <span>{formatTime(visibleWindow().startMs, workspace.editor.duration())}</span>
            <span>
              {formatTime(
                (visibleWindow().startMs + visibleWindow().endMs) / 2,
                workspace.editor.duration(),
              )}
            </span>
            <span>{formatTime(visibleWindow().endMs, workspace.editor.duration())}</span>
          </div>
          <div class="timeline-lane timeline-thumbnails" role="img" aria-label="Thumbnail lane">
            <TimelineCanvas
              thumbnailURL={workspace.preview.thumbnailURL()}
              waveform={[]}
              lane="thumbnail"
              durationMs={workspace.editor.duration()}
              assetRange={workspace.preview.assetRange()}
            />
          </div>
          <Show when={workspace.preview.waveformVisible()}>
            <div class="timeline-lane timeline-waveform" role="img" aria-label="Waveform lane">
              <TimelineCanvas
                waveform={workspace.preview.waveform()}
                lane="waveform"
                durationMs={workspace.editor.duration()}
                assetRange={workspace.preview.assetRange()}
              />
            </div>
          </Show>
          <div class="timeline-overlays">
            <Show
              when={
                !workspace.editor.editingActive() && workspace.editor.present().inMs !== undefined
              }
            >
              <span
                class="timeline-overlay timeline-in"
                aria-hidden="true"
                style={{
                  left: `${(workspace.editor.present().inMs! / workspace.editor.duration()) * 100}%`,
                }}
                onPointerDown={(event) => beginDrag({ kind: "draft-in" }, event)}
              />
            </Show>
            <Show
              when={
                !workspace.editor.editingActive() && workspace.editor.present().outMs !== undefined
              }
            >
              <span
                class="timeline-overlay timeline-out"
                aria-hidden="true"
                style={{
                  left: `${(workspace.editor.present().outMs! / workspace.editor.duration()) * 100}%`,
                }}
                onPointerDown={(event) => beginDrag({ kind: "draft-out" }, event)}
              />
            </Show>
            <For each={workspace.editor.present().segments} keyed={(segment) => segment.id}>
              {(segment, index) => {
                const label = () =>
                  segment().label || `Segment ${String(index() + 1).padStart(3, "0")}`;
                const included = () => segmentIncluded(segment());
                const active = () => workspace.editor.activeSegmentIndex() === index();
                return (
                  <div
                    class={`timeline-segment segment-tone-${segmentTone(segment())} ${active() ? "is-active" : ""} ${included() ? "is-included" : "is-excluded"}`}
                    style={{
                      left: `${(segment().startMs / workspace.editor.duration()) * 100}%`,
                      width: `${((segment().endMs - segment().startMs) / workspace.editor.duration()) * 100}%`,
                    }}
                  >
                    <button
                      class="timeline-segment-select"
                      type="button"
                      aria-pressed={active() ? "true" : "false"}
                      aria-label={`${label()} · ${included() ? "included" : "excluded"}`}
                      aria-keyshortcuts="ArrowLeft ArrowRight"
                      onClick={() => workspace.editor.setActiveSegmentIndex(index())}
                      onKeyDown={(event) => {
                        if (event.key !== "ArrowLeft" && event.key !== "ArrowRight") return;
                        event.preventDefault();
                        event.stopPropagation();
                        workspace.editor.setActiveSegmentIndex(index());
                        workspace.editor.updateSegment(index(), {
                          startMs:
                            segment().startMs +
                            (event.key === "ArrowLeft" ? -1 : 1) * timelineNudgeMs,
                        });
                      }}
                      onPointerDown={(event) =>
                        beginDrag(
                          {
                            kind: "segment-body",
                            index: index(),
                            offsetMs: pointerTime(event.clientX) - segment().startMs,
                          },
                          event,
                        )
                      }
                    >
                      <span class="timeline-segment-label">{label()}</span>
                    </button>
                    <Show when={active()}>
                      <For each={["start", "end"] as const}>
                        {(boundary) => {
                          const value = () =>
                            boundary === "start" ? segment().startMs : segment().endMs;
                          const limits = createMemo(() =>
                            segmentBoundaryLimits(
                              workspace.editor.present().segments,
                              segment(),
                              boundary,
                              workspace.editor.duration(),
                            ),
                          );
                          return (
                            <span
                              class={`cut-handle cut-handle-${boundary}`}
                              role="slider"
                              tabindex={0}
                              aria-label={`Resize cut ${index() + 1} ${boundary}`}
                              aria-valuemin={limits()[0]}
                              aria-valuemax={limits()[1]}
                              aria-valuenow={value()}
                              aria-valuetext={formatTime(value(), workspace.editor.duration())}
                              onKeyDown={(event) => {
                                const next = boundaryKeyValue(event.key, value(), limits());
                                if (next === undefined) return;
                                event.preventDefault();
                                event.stopPropagation();
                                workspace.editor.updateSegment(index(), {
                                  boundary,
                                  valueMs: next,
                                });
                              }}
                              onPointerDown={(event) =>
                                beginDrag(
                                  {
                                    kind: boundary === "start" ? "segment-start" : "segment-end",
                                    index: index(),
                                  },
                                  event,
                                )
                              }
                            />
                          );
                        }}
                      </For>
                    </Show>
                  </div>
                );
              }}
            </For>
            <span
              class="timeline-overlay timeline-playhead pointer-events-none"
              style={{
                left: `${(workspace.editor.playheadMs() / workspace.editor.duration()) * 100}%`,
              }}
            />
          </div>
          <Show when={hoverMs() !== undefined}>
            <span
              class="timeline-timecode"
              aria-hidden="true"
              style={{ left: `${(hoverMs()! / workspace.editor.duration()) * 100}%` }}
            >
              {formatTime(hoverMs()!, workspace.editor.duration())}
            </span>
          </Show>
        </div>
      </div>
    </div>
  );
}
