import { createEffect, createMemo, createSignal, For, onCleanup, Show } from "solid-js";
import { animate } from "motion";
import { AudioLines, Minimize, Minus, Plus, Scan } from "@lucide/solid";
import { viewportScale } from "../preview/assets";
import { formatTime } from "../preview/model";
import { segmentIncluded, type Segment } from "../segments/model";
import {
  fitSelectionZoom,
  timelineNudgeMs,
  timelineTimeFromPointer,
  visibleTimelineWindow,
} from "./timeline";
import { useWorkspace } from "../../app/WorkspaceContext";
import { isComposing } from "./shortcuts";
import { TimelineCanvas } from "./TimelineCanvas";
import { previewCutDrag, segmentBoundaryLimits, type CutPart } from "./segmentEditing";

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

type MarkerDrag = { kind: "playhead" | "draft-in" | "draft-out" };
type CutDrag = { kind: "segment"; part: CutPart; index: number };
type DragTarget = MarkerDrag | (CutDrag & { segment: Segment; originX: number });

export function Timeline() {
  const workspace = useWorkspace();
  let drag: { pointerId: number; lastX: number; target: DragTarget } | undefined;
  const [preview, setPreview] = createSignal<ReturnType<typeof previewCutDrag>>();
  const [hoverMs, setHoverMs] = createSignal<number>();
  const zoom = createMemo(() => workspace.editor.present().zoom);
  const activeIndex = createMemo(workspace.editor.activeSegmentIndex);
  const [rulerWidth, setRulerWidth] = createSignal(0);
  const ticks = createMemo(() => {
    const duration = workspace.editor.duration();
    const minStep = (duration * 100) / Math.max(1, rulerWidth());
    const unit = minStep >= 3_600_000 ? 3_600_000 : minStep >= 60_000 ? 60_000 : 1;
    const scale = unit * 10 ** Math.floor(Math.log10(Math.max(1, minStep / unit)));
    const step = [1, 2, 5, 10].map((n) => n * scale).find((n) => n >= minStep) ?? scale;
    const lastLabel = duration * (1 - 86 / Math.max(86, rulerWidth()));
    return Array.from({ length: Math.floor(lastLabel / step) + 1 }, (_, i) => i * step);
  });
  let scroller: HTMLDivElement | undefined;
  let timeline: HTMLDivElement | undefined;

  const pointerTime = (clientX: number, anchorMs?: number) => {
    if (!timeline) return 0;
    const bounds = timeline.getBoundingClientRect();
    const duration = workspace.editor.duration();
    // Keep fractional positions across wheel events despite scrollLeft rounding to pixels.
    if (
      anchorMs !== undefined &&
      Math.abs(clientX - bounds.left - (anchorMs / duration) * bounds.width) <= 0.5
    )
      return anchorMs;
    return timelineTimeFromPointer(clientX, bounds.left, bounds.width, duration);
  };
  const updateWindow = () => {
    if (!scroller || !timeline || scroller.clientWidth === 0) return;
    const current = workspace.visibleTimelineRange();
    const duration = workspace.editor.duration();
    const width = timeline.getBoundingClientRect().width;
    const widthPx = scroller.clientWidth;
    if (current.widthPx && current.widthPx !== widthPx && duration > 0)
      scroller.scrollLeft = (current.startMs / duration) * width;
    const next = {
      ...visibleTimelineWindow(scroller.scrollLeft, widthPx, width, duration),
      widthPx,
    };
    setRulerWidth(timeline.clientWidth);
    if (
      current.startMs !== next.startMs ||
      current.endMs !== next.endMs ||
      current.widthPx !== next.widthPx
    )
      workspace.setVisibleTimelineRange(next);
  };
  const positionFromPointer = (clientX: number, target: DragTarget, shift = false) => {
    if (target.kind === "segment") {
      const { part, segment, originX } = target;
      if (!timeline) return;
      const bounds = timeline.getBoundingClientRect();
      const delta = clientX - bounds.left - originX;
      if (!preview() && Math.abs(delta) < 3) return;
      const msPerPixel = workspace.editor.duration() / bounds.width;
      const origin = part === "end" ? segment.endMs : segment.startMs;
      const next = previewCutDrag(workspace.editor.present().segments, segment, part, {
        positionMs: origin + delta * msPerPixel,
        durationMs: workspace.editor.duration(),
        playheadMs: workspace.editor.playheadMs(),
        snapDistanceMs: shift ? 0 : 8 * msPerPixel,
      });
      setPreview(next);
      setHoverMs(next.snapMs ?? (part === "end" ? next.endMs : next.startMs));
      return;
    }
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
  };
  const scaleTimeline = (scaleY: number) => {
    if (timeline && !globalThis.matchMedia("(prefers-reduced-motion: reduce)").matches)
      animate(timeline, { scaleY }, { duration: 0.1 });
  };
  const beginDrag = (start: MarkerDrag | CutDrag, event: PointerEvent) => {
    event.stopPropagation();
    if (drag || !event.isPrimary || event.button !== 0) return;
    event.preventDefault();
    let target: DragTarget;
    if (start.kind === "segment") {
      // Commit any focused timecode before taking the drag snapshot.
      if (event.currentTarget instanceof HTMLElement)
        event.currentTarget.focus({ preventScroll: true });
      const segment = workspace.editor.present().segments[start.index];
      if (!segment || !timeline) return;
      target = {
        ...start,
        segment,
        originX: event.clientX - timeline.getBoundingClientRect().left,
      };
    } else {
      target = start;
      workspace.editor.beginDrag();
    }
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
    if (target.kind === "segment") {
      const { index, part, segment } = target;
      const next = preview();
      setPreview();
      setHoverMs();
      if (commit && workspace.editor.present().segments[index] === segment) {
        if (!next && part === "body") workspace.editor.setActiveSegmentIndex(index);
        if (next && !next.blocked) {
          workspace.editor.setActiveSegmentIndex(index, false);
          workspace.editor.updateSegment(
            index,
            part === "body"
              ? { startMs: next.startMs }
              : { boundary: part, valueMs: part === "start" ? next.startMs : next.endMs },
          );
        }
      }
    } else if (commit) workspace.editor.commitDrag(target.kind);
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
  let zoomAnchor: { timeMs: number; clientX?: number } | undefined;
  const setZoom = (value: number, clientX?: number) => {
    const next = viewportScale(value);
    if (next === zoom()) return;
    zoomAnchor = {
      timeMs:
        clientX === undefined
          ? (hoverMs() ?? workspace.editor.playheadMs())
          : pointerTime(clientX, hoverMs()),
      clientX,
    };
    workspace.editor.updateTimeline({ zoom: next });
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
      // Restore the anchor after layout, before the next wheel event reads the resized lanes.
      if (zoomAnchor && scroller && timeline) {
        const { timeMs, clientX } = zoomAnchor;
        zoomAnchor = undefined;
        const offset =
          clientX === undefined
            ? scroller.clientWidth / 2
            : clientX - scroller.getBoundingClientRect().left;
        scroller.scrollLeft =
          (timeMs / workspace.editor.duration()) * timeline.getBoundingClientRect().width - offset;
        if (clientX !== undefined && hoverMs() !== undefined)
          setHoverMs(pointerTime(clientX, timeMs));
      }
      updateWindow();
    },
  );
  const handlePointerMove = (event: PointerEvent) => {
    if (!drag || event.pointerId !== drag.pointerId || event.clientX === drag.lastX) return;
    drag.lastX = event.clientX;
    positionFromPointer(event.clientX, drag.target, event.shiftKey);
  };
  const handlePointerUp = (event: PointerEvent) => {
    if (event.pointerId !== drag?.pointerId) return;
    if (drag.target.kind === "segment")
      positionFromPointer(event.clientX, drag.target, event.shiftKey);
    endDrag(true);
  };
  const handlePointerCancel = (event: PointerEvent) => {
    if (event.pointerId === drag?.pointerId) endDrag(false);
  };
  const handleWindowBlur = () => endDrag(false);
  const handleDragKey = (event: KeyboardEvent) => {
    if (!drag || isComposing(event)) return;
    if (event.key === "Shift" && drag.target.kind === "segment")
      positionFromPointer(drag.lastX, drag.target, event.shiftKey);
    if (event.key !== "Escape" || event.type !== "keydown") return;
    event.preventDefault();
    event.stopPropagation();
    endDrag(false);
  };
  globalThis.addEventListener("pointermove", handlePointerMove);
  globalThis.addEventListener("pointerup", handlePointerUp);
  globalThis.addEventListener("pointercancel", handlePointerCancel);
  globalThis.addEventListener("blur", handleWindowBlur);
  globalThis.addEventListener("keydown", handleDragKey, true);
  globalThis.addEventListener("keyup", handleDragKey, true);
  onCleanup(() => {
    endDrag(false);
    globalThis.removeEventListener("pointermove", handlePointerMove);
    globalThis.removeEventListener("pointerup", handlePointerUp);
    globalThis.removeEventListener("pointercancel", handlePointerCancel);
    globalThis.removeEventListener("blur", handleWindowBlur);
    globalThis.removeEventListener("keydown", handleDragKey, true);
    globalThis.removeEventListener("keyup", handleDragKey, true);
  });

  return (
    <>
      <div class="timeline-toolbar">
        <div class="position-readout">
          <strong>{formatTime(workspace.editor.playheadMs(), workspace.editor.duration())}</strong>
          <span>
            <i> / </i>
            {formatTime(workspace.editor.duration(), workspace.editor.duration())}
          </span>
        </div>
        <div class="timeline-tools">
          <button
            class="btn btn-sm btn-ghost waveform-toggle"
            type="button"
            aria-pressed={workspace.preview.waveformVisible() ? "true" : "false"}
            onClick={() =>
              workspace.preview.setWaveformVisibility(!workspace.preview.waveformVisible())
            }
          >
            <AudioLines size={16} aria-hidden="true" /> Waveform
          </button>
          <div class="zoom-controls">
            <button
              class="btn btn-sm btn-ghost btn-square"
              type="button"
              aria-label="Zoom out"
              title="Zoom out"
              disabled={zoom() <= 1}
              onClick={() => setZoom(zoom() / 2)}
            >
              <Minus size={16} aria-hidden="true" />
            </button>
            <span>{Number(zoom().toFixed(1))}×</span>
            <button
              class="btn btn-sm btn-ghost btn-square"
              type="button"
              aria-label="Zoom in"
              title="Zoom in"
              disabled={zoom() >= 16}
              onClick={() => setZoom(zoom() * 2)}
            >
              <Plus size={16} aria-hidden="true" />
            </button>
          </div>
          <button
            class="btn btn-sm btn-ghost"
            type="button"
            aria-label="Fit selected cut"
            title="Fit selected cut"
            disabled={!workspace.editor.activeSegment()}
            onClick={fitSelection}
          >
            <Scan size={16} aria-hidden="true" />
            <span>Fit selected cut</span>
          </button>
          <button
            class="btn btn-sm btn-ghost"
            type="button"
            aria-label="Fit timeline"
            title="Fit timeline"
            onClick={onFit}
          >
            <Minimize size={16} aria-hidden="true" />
            <span>Fit timeline</span>
          </button>
        </div>
      </div>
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
          if (event.ctrlKey) {
            event.preventDefault();
            if (drag || !event.deltaY) return;
            const unitsToDouble =
              event.deltaMode === WheelEvent.DOM_DELTA_PIXEL
                ? 400
                : event.deltaMode === WheelEvent.DOM_DELTA_LINE
                  ? 12
                  : 1;
            setZoom(zoom() * 2 ** (-event.deltaY / unitsToDouble), event.clientX);
            return;
          }
          if (zoom() <= 1 || !scroller) return;
          if (Math.abs(event.deltaX) > Math.abs(event.deltaY) || event.shiftKey) {
            event.preventDefault();
            if (drag) return;
            scroller.scrollLeft += event.deltaX || event.deltaY;
            if (hoverMs() !== undefined) setHoverMs(pointerTime(event.clientX));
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
          <div
            class="timeline-lane timeline-ruler"
            role="img"
            aria-label="Timeline ruler"
            onPointerDown={(event) => {
              if (event.pointerType === "touch") event.stopPropagation();
            }}
            onPointerUp={(event) => {
              if (!drag && event.pointerType === "touch" && event.isPrimary)
                workspace.editor.updateTimeline({ playheadMs: pointerTime(event.clientX) });
            }}
          >
            <For each={ticks()}>
              {(tick) => (
                <span style={{ left: `${(tick / workspace.editor.duration()) * 100}%` }}>
                  {formatTime(tick, workspace.editor.duration()).replace(/\.000$/, "")}
                </span>
              )}
            </For>
          </div>
          <div class="cut-lane" />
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
                const dragging = () => preview()?.segment === segment();
                const active = () => (preview() ? dragging() : activeIndex() === index());
                const range = () => (dragging() ? preview()! : segment());
                return (
                  <div
                    class={[
                      "timeline-segment",
                      {
                        "is-active": active(),
                        "is-excluded": !included(),
                        "is-dragging": dragging(),
                        "is-blocked": dragging() && preview()?.blocked,
                      },
                    ]}
                    style={{
                      left: `${(range().startMs / workspace.editor.duration()) * 100}%`,
                      width: `${((range().endMs - range().startMs) / workspace.editor.duration()) * 100}%`,
                    }}
                  >
                    <button
                      class="timeline-segment-select"
                      type="button"
                      aria-pressed={active() ? "true" : "false"}
                      aria-label={`${label()} · ${included() ? "included" : "excluded"}`}
                      aria-keyshortcuts="ArrowLeft ArrowRight"
                      title="Drag to move · Hold Shift to ignore snapping"
                      onClick={(event) => {
                        if (!event.detail) workspace.editor.setActiveSegmentIndex(index());
                      }}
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
                        beginDrag({ kind: "segment", part: "body", index: index() }, event)
                      }
                    >
                      <span class="timeline-segment-label">{label()}</span>
                    </button>
                    <span class="timeline-segment-index" aria-hidden="true">
                      {index() + 1}
                    </span>
                    <Show when={active()}>
                      <For each={["start", "end"] as const}>
                        {(boundary) => {
                          const value = () =>
                            boundary === "start" ? range().startMs : range().endMs;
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
                                  { kind: "segment", part: boundary, index: index() },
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
            <Show when={preview()?.snapMs !== undefined && !preview()?.blocked}>
              <span
                class="timeline-snap"
                style={{ left: `${(preview()!.snapMs! / workspace.editor.duration()) * 100}%` }}
              />
            </Show>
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
              style={{
                left: `clamp(4em, ${(hoverMs()! / workspace.editor.duration()) * 100}%, 100% - 4em)`,
              }}
            >
              {preview()?.blocked ? "Overlap" : formatTime(hoverMs()!, workspace.editor.duration())}
            </span>
          </Show>
        </div>
      </div>
    </>
  );
}
