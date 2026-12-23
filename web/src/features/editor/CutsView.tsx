import {
  createEffect,
  createMemo,
  createSignal,
  createUniqueId,
  For,
  onCleanup,
  Show,
} from "solid-js";
import {
  ArrowDown,
  ArrowUp,
  Clock,
  GripVertical,
  Play,
  Repeat2,
  Scissors,
  Trash2,
} from "@lucide/solid";
import { isComposing } from "./shortcuts";
import { formatTime } from "../preview/model";
import { segmentIncluded, type Segment } from "../segments/model";
import { useWorkspace } from "../../app/WorkspaceContext";

export function CutsView() {
  const workspace = useWorkspace();
  const { boundaryDrafts, boundaryErrors, labelDrafts, labelErrors } = workspace.editor;
  const { selectedSegmentIds, setSelectedSegmentIds, editSelection } = workspace.editor;
  const [boundaryAnnouncement, setBoundaryAnnouncement] = createSignal("");
  let list: HTMLOListElement | undefined;
  const focusAfterRemoval = (index: number) => {
    requestAnimationFrame(() => {
      const row = list?.isConnected && (list.children[index] ?? list.lastElementChild);
      const button = row ? row.querySelector<HTMLButtonElement>(".cut-select") : undefined;
      (button ?? document.getElementById("cuts-tab"))?.focus();
    });
  };
  createEffect(
    () => workspace.editor.activeSegment()?.id,
    (id, previous) => {
      if (!id || id === previous) return;
      const index = workspace.editor.activeSegmentIndex();
      if (index !== undefined) list?.children[index]?.scrollIntoView({ block: "nearest" });
    },
  );
  const moveCut = (from: number, target: number, button?: HTMLButtonElement) => {
    workspace.editor.moveSegment(from, target);
    requestAnimationFrame(() => {
      const row = list?.children[target];
      if (button?.disabled) row?.querySelector<HTMLButtonElement>(".cut-select")?.focus();
      row?.scrollIntoView({ block: "nearest" });
    });
  };
  const [moving, setMoving] = createSignal<number>();
  const [destination, setDestination] = createSignal<number>();
  const dropSide = (index: number) => {
    const from = moving();
    if (from === undefined || index !== destination()) return;
    return index < from ? "before" : "after";
  };
  let cancelReorder: (() => void) | undefined;
  onCleanup(() => cancelReorder?.());

  const beginReorder = (event: PointerEvent & { currentTarget: HTMLElement }, from: number) => {
    if (cancelReorder || !event.isPrimary || event.button !== 0 || !list) return;
    const rows = list;
    const panel = rows.closest<HTMLElement>(".task-panel");
    if (!panel) return;
    const grips = rows.querySelectorAll(".cut-grip");
    const navigation = panel.querySelector(".task-navigation");
    const segments = workspace.editor.present().segments;
    const { currentTarget: grip, pointerId } = event;
    event.preventDefault();
    grip.setPointerCapture(pointerId);
    const listeners = new AbortController();
    const { signal } = listeners;
    let frame = 0;
    const cancel = () => {
      listeners.abort();
      cancelAnimationFrame(frame);
      if (grip.hasPointerCapture(pointerId)) grip.releasePointerCapture(pointerId);
      setMoving();
      setDestination();
      cancelReorder = undefined;
    };
    cancelReorder = cancel;
    const update = (pointer: PointerEvent) => {
      if (pointer.pointerId !== pointerId) return;
      cancelAnimationFrame(frame);
      if (!grip.isConnected || segments !== workspace.editor.present().segments) return cancel();
      if (moving() === undefined && Math.abs(pointer.clientY - event.clientY) < 3) return;
      setMoving(from);
      const { clientX: x, clientY: y } = pointer;
      const bounds = panel.getBoundingClientRect();
      if (x < bounds.left || x > bounds.right || y < bounds.top || y > bounds.bottom) {
        setDestination();
        return;
      }
      const top = navigation?.getBoundingClientRect().bottom ?? bounds.top;
      const atBottom =
        y > bounds.bottom - 32 && rows.getBoundingClientRect().bottom > bounds.bottom;
      const scroll = y < top + 32 ? -8 : atBottom ? 8 : 0;
      if (scroll && pointer.type === "pointermove") {
        const before = panel.scrollTop;
        panel.scrollTop += scroll;
        if (before !== panel.scrollTop) frame = requestAnimationFrame(() => update(pointer));
      }
      // Compare row headers, not the expanded inspector, to find the insertion slot.
      let slot = 0;
      for (const handle of grips) {
        const rect = handle.getBoundingClientRect();
        if (Math.max(y, top) < rect.top + rect.height / 2) break;
        slot++;
      }
      const target = slot > from ? slot - 1 : slot;
      setDestination(target === from ? undefined : target);
    };
    grip.addEventListener("pointermove", update, { signal });
    globalThis.addEventListener(
      "pointerup",
      (pointer: PointerEvent) => {
        if (pointer.pointerId !== pointerId) return;
        update(pointer);
        const target = destination();
        cancel();
        if (target !== undefined) moveCut(from, target);
      },
      { signal },
    );
    const abortPointer = (pointer: PointerEvent) => {
      if (pointer.pointerId === pointerId) cancel();
    };
    globalThis.addEventListener("pointercancel", abortPointer, { signal });
    globalThis.addEventListener("lostpointercapture", abortPointer, { signal });
    globalThis.addEventListener("blur", cancel, { signal });
    globalThis.addEventListener(
      "keydown",
      (key) => {
        if (key.key !== "Escape" || isComposing(key)) return;
        key.preventDefault();
        key.stopPropagation();
        cancel();
      },
      { signal, capture: true },
    );
  };
  const segmentKey = (id: string | undefined, index: number) => id ?? `index-${index}`;
  const segments = createMemo(() => workspace.editor.present().segments);
  const activeIndex = createMemo(workspace.editor.activeSegmentIndex);
  const segmentById = createMemo(
    () =>
      new Map(
        segments().map(
          (segment, index) => [segmentKey(segment.id, index), { segment, index }] as const,
        ),
      ),
  );
  const boundaryValue = (segment: Segment, index: number, boundary: "start" | "end") => {
    const key = segmentKey(segment.id, index);
    return (
      boundaryDrafts()[key]?.[boundary] ??
      formatTime(
        boundary === "start" ? segment.startMs : segment.endMs,
        workspace.editor.duration(),
      )
    );
  };
  const labelValue = (segment: Segment, index: number) =>
    labelDrafts()[segmentKey(segment.id, index)] ?? segment.label ?? "";
  const handleBoundaryKey = (
    event: KeyboardEvent & { currentTarget: HTMLInputElement },
    commit: () => void,
    cancel: () => void,
  ) => {
    if (isComposing(event)) return;
    if (event.key === "Enter") {
      event.preventDefault();
      commit();
    } else if (event.key === "Escape") {
      event.preventDefault();
      cancel();
      event.currentTarget.blur();
    }
  };
  return (
    <section class="cuts-panel" aria-labelledby="cuts-tab">
      <header class="task-heading">
        <h2 class="sr-only">Cuts</h2>
        <div class="cut-summary text-sm" role="status">
          <strong>
            {segments().length} {segments().length === 1 ? "cut" : "cuts"}
          </strong>
          <span class="sr-only"> · </span>
          <Clock size={14} aria-hidden="true" />
          <Show when={segments().some((segment) => !segmentIncluded(segment))}>
            {segments().filter(segmentIncluded).length} included ·{" "}
          </Show>
          {formatTime(
            segments()
              .filter(segmentIncluded)
              .reduce((total, segment) => total + segment.endMs - segment.startMs, 0),
            workspace.editor.duration(),
          )}
        </div>
      </header>
      <p class="sr-only" role="status">
        {boundaryAnnouncement()}
      </p>
      <Show
        when={segments().length}
        fallback={
          <div class="text-sm text-base-content/70">
            <p>Press I and O to mark a cut.</p>
          </div>
        }
      >
        <div class="cut-selection-actions" role="group" aria-label="Batch edit cuts">
          <button
            type="button"
            class="btn btn-ghost btn-sm"
            onClick={() => setSelectedSegmentIds(new Set(segmentById().keys()))}
          >
            Select all
          </button>
          <button
            type="button"
            class="btn btn-ghost btn-sm"
            onClick={() => setSelectedSegmentIds(new Set())}
          >
            Select none
          </button>
          <span role="status">{selectedSegmentIds().size} selected</span>
          <button
            type="button"
            class="btn btn-sm"
            aria-label="Include selected cuts"
            disabled={!selectedSegmentIds().size}
            onClick={() => editSelection("include")}
          >
            Include
          </button>
          <button
            type="button"
            class="btn btn-sm"
            aria-label="Exclude selected cuts"
            disabled={!selectedSegmentIds().size}
            onClick={() => editSelection("exclude")}
          >
            Exclude
          </button>
          <button
            type="button"
            class="btn btn-sm text-error"
            aria-label="Delete selected cuts"
            disabled={!selectedSegmentIds().size}
            onClick={() => {
              editSelection("delete");
              focusAfterRemoval(0);
            }}
          >
            Delete
          </button>
        </div>
        <ol ref={(el) => (list = el)} class="cuts-list" aria-label="Selected cuts">
          <For each={segments().map((segment, index) => segmentKey(segment.id, index))}>
            {(id) => {
              const current = () => segmentById().get(id);
              return (
                <Show when={current()}>
                  {(entry) => {
                    const segment = () => entry().segment;
                    const index = () => entry().index;
                    const active = () => activeIndex() === index();
                    const name = () =>
                      segment().label || `Segment ${String(index() + 1).padStart(3, "0")}`;
                    return (
                      <li
                        class={[
                          "cut-row",
                          {
                            "is-active": active(),
                            "is-moving": moving() === index(),
                            "is-excluded": !segmentIncluded(segment()),
                          },
                        ]}
                        aria-label={`${name()}${segmentIncluded(segment()) ? " included" : " excluded"}`}
                        data-segment-id={id}
                        data-drop={dropSide(index())}
                      >
                        <label class="cut-selection" title="Select for batch editing">
                          <input
                            class="checkbox checkbox-sm checkbox-primary"
                            type="checkbox"
                            checked={selectedSegmentIds().has(id)}
                            aria-label={`Select cut ${index() + 1} for batch editing: ${name()}`}
                            onChange={(event) => {
                              const selected = new Set(selectedSegmentIds());
                              if (event.currentTarget.checked) selected.add(id);
                              else selected.delete(id);
                              setSelectedSegmentIds(selected);
                            }}
                          />
                        </label>
                        <Show when={segments().length > 1}>
                          <span
                            class="cut-grip"
                            aria-hidden="true"
                            title="Drag to change export order"
                            onPointerDown={(event) => beginReorder(event, index())}
                          >
                            <GripVertical size={16} />
                            {String(index() + 1).padStart(2, "0")}
                          </span>
                        </Show>
                        <button
                          class="cut-select"
                          type="button"
                          aria-pressed={active() ? "true" : "false"}
                          title={name()}
                          onClick={() => workspace.editor.setActiveSegmentIndex(index())}
                        >
                          <span class="sr-only">Select cut {index() + 1}: </span>
                          <strong class="truncate">{name()}</strong>
                          <span class="sr-only">
                            {formatTime(segment().startMs, workspace.editor.duration())} –{" "}
                            {formatTime(segment().endMs, workspace.editor.duration())}
                          </span>
                          <small>
                            {formatTime(
                              segment().endMs - segment().startMs,
                              workspace.editor.duration(),
                            )}
                          </small>
                        </button>
                        <label class="cut-inclusion" title="Include in export">
                          <input
                            class="checkbox checkbox-sm"
                            type="checkbox"
                            checked={segmentIncluded(segment())}
                            aria-label={`Include cut ${index() + 1} in export`}
                            onChange={(event) =>
                              workspace.editor.updateSegmentIncluded(
                                index(),
                                event.currentTarget.checked,
                              )
                            }
                          />
                        </label>
                        <Show when={active()}>
                          <div class="cut-inspector">
                            <label class="cut-label">
                              <input
                                class={[
                                  "input input-sm validator",
                                  {
                                    "input-error": Boolean(labelErrors()[id]),
                                  },
                                ]}
                                aria-label={`Label cut ${index() + 1}`}
                                aria-invalid={labelErrors()[id] ? "true" : "false"}
                                aria-describedby={
                                  labelErrors()[id] ? `label-error-${id}` : undefined
                                }
                                value={labelValue(segment(), index())}
                                placeholder="Custom name"
                                onInput={(event) =>
                                  workspace.editor.editLabelDraft(id, event.currentTarget.value)
                                }
                                onBlur={() => workspace.editor.commitLabelDraft(id)}
                              />
                              <Show when={labelErrors()[id]}>
                                {(message) => (
                                  <small
                                    id={`label-error-${id}`}
                                    class="validator-hint control-help"
                                    role="alert"
                                  >
                                    {message()}
                                  </small>
                                )}
                              </Show>
                            </label>
                            <div
                              class="cut-bounds"
                              role="group"
                              aria-label={`Bounds for cut ${index() + 1}`}
                            >
                              <For each={["start", "end"] as const}>
                                {(boundary) => {
                                  const label = boundary === "start" ? "In" : "Out";
                                  const name = () => `Cut ${index() + 1} ${label}`;
                                  const fieldId = createUniqueId();
                                  const errorId = `${fieldId}-error`;
                                  const error = () => boundaryErrors()[id]?.[boundary];
                                  const commit = () => {
                                    const message = workspace.editor.confirmBoundary(id, boundary);
                                    if (message) setBoundaryAnnouncement(`${name()}: ${message}`);
                                  };
                                  const cancel = () => {
                                    workspace.editor.cancelBoundary(id, boundary);
                                    setBoundaryAnnouncement("");
                                  };
                                  return (
                                    <div class="min-w-0">
                                      <label for={fieldId}>{label}</label>
                                      <input
                                        id={fieldId}
                                        class={[
                                          "input input-sm w-full",
                                          { "input-error": Boolean(error()) },
                                        ]}
                                        aria-label={name()}
                                        aria-invalid={error() ? "true" : "false"}
                                        aria-describedby={error() ? errorId : undefined}
                                        value={boundaryValue(segment(), index(), boundary)}
                                        onInput={(event) => {
                                          workspace.editor.setBoundaryDraft(
                                            id,
                                            boundary,
                                            event.currentTarget.value,
                                          );
                                          setBoundaryAnnouncement("");
                                        }}
                                        onBlur={commit}
                                        onKeyDown={(event) =>
                                          handleBoundaryKey(event, commit, cancel)
                                        }
                                      />
                                      <Show when={error()}>
                                        {(message) => (
                                          <small id={errorId} class="mt-1 block text-error">
                                            {message()}
                                          </small>
                                        )}
                                      </Show>
                                    </div>
                                  );
                                }}
                              </For>
                            </div>
                            <div class="cut-actions">
                              <button
                                class="btn btn-ghost btn-sm btn-square"
                                title="Move up"
                                aria-label={`Move cut ${index() + 1} up`}
                                disabled={index() === 0}
                                onClick={(event) =>
                                  moveCut(index(), index() - 1, event.currentTarget)
                                }
                              >
                                <ArrowUp size={16} />
                              </button>
                              <button
                                class="btn btn-ghost btn-sm btn-square"
                                title="Move down"
                                aria-label={`Move cut ${index() + 1} down`}
                                disabled={index() === segments().length - 1}
                                onClick={(event) =>
                                  moveCut(index(), index() + 1, event.currentTarget)
                                }
                              >
                                <ArrowDown size={16} />
                              </button>
                              <button
                                class="btn btn-ghost btn-sm btn-square"
                                title="Split at playhead"
                                aria-label={`Split cut ${index() + 1} at playhead`}
                                disabled={
                                  workspace.editor.playheadMs() <= segment().startMs ||
                                  workspace.editor.playheadMs() >= segment().endMs
                                }
                                onClick={workspace.editor.splitActiveSegment}
                              >
                                <Scissors size={16} />
                              </button>

                              <button
                                class="btn btn-ghost btn-sm btn-square"
                                title="Play cut"
                                aria-label={`Play cut ${index() + 1}`}
                                aria-keyshortcuts={workspace.editor.shortcut("P")}
                                onClick={() => workspace.preview.playActiveSegment(false)}
                              >
                                <Play size={16} aria-hidden="true" />
                              </button>
                              <button
                                class="btn btn-ghost btn-sm btn-square"
                                title="Loop cut"
                                aria-label={`Loop cut ${index() + 1}`}
                                aria-keyshortcuts={workspace.editor.shortcut("L")}
                                onClick={workspace.preview.toggleLoopSelectedSegment}
                              >
                                <Repeat2 size={16} aria-hidden="true" />
                              </button>
                              <button
                                class="btn btn-ghost btn-sm btn-square text-error"
                                title="Remove cut"
                                aria-label={`Remove cut ${index() + 1}`}
                                onClick={() => {
                                  const removed = index();
                                  workspace.editor.removeSegment(removed);
                                  focusAfterRemoval(removed);
                                }}
                              >
                                <Trash2 size={16} />
                              </button>
                            </div>
                          </div>
                        </Show>
                      </li>
                    );
                  }}
                </Show>
              );
            }}
          </For>
        </ol>
      </Show>
    </section>
  );
}
