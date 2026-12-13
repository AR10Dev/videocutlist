import { createMemo, createSignal, createUniqueId, For, Show } from "solid-js";
import { ArrowDown, ArrowUp, Play, Repeat2, Scissors, Trash2 } from "@lucide/solid";
import { formatTime } from "../preview/model";
import { segmentIncluded, type Segment } from "../segments/model";
import { useWorkspace } from "../../app/WorkspaceContext";

export function CutsView() {
  const workspace = useWorkspace();
  const { boundaryDrafts, boundaryErrors, labelDrafts, labelErrors } = workspace.editor;
  const [boundaryAnnouncement, setBoundaryAnnouncement] = createSignal("");
  const segmentKey = (id: string | undefined, index: number) => id ?? `index-${index}`;
  const segmentById = createMemo(
    () =>
      new Map(
        workspace.editor
          .present()
          .segments.map(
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
    // Safari can report isComposing=false on the key that confirms composition.
    if (event.isComposing || event.keyCode === 229) return;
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
      <header class="task-heading flex items-baseline justify-between gap-2">
        <h2>Cuts</h2>
        <div class="cut-summary text-sm" role="status">
          {workspace.editor.present().segments.length}{" "}
          {workspace.editor.present().segments.length === 1 ? "cut" : "cuts"} ·{" "}
          <Show
            when={workspace.editor.present().segments.some((segment) => !segmentIncluded(segment))}
          >
            {workspace.editor.present().segments.filter(segmentIncluded).length} included ·{" "}
          </Show>
          {formatTime(
            workspace.editor
              .present()
              .segments.filter(segmentIncluded)
              .reduce((total, segment) => total + segment.endMs - segment.startMs, 0),
            workspace.editor.duration(),
          )}
        </div>
      </header>
      <p class="sr-only" role="status">
        {boundaryAnnouncement()}
      </p>
      <Show
        when={workspace.editor.present().segments.length}
        fallback={
          <div class="text-sm text-base-content/70">
            <p>Press I and O to mark a cut.</p>
          </div>
        }
      >
        <ol class="cuts-list" aria-label="Selected cuts">
          <For
            each={workspace.editor
              .present()
              .segments.map((segment, index) => segmentKey(segment.id, index))}
          >
            {(id) => {
              const current = () => segmentById().get(id);
              return (
                <Show when={current()}>
                  {(entry) => {
                    const segment = () => entry().segment;
                    const index = () => entry().index;
                    return (
                      <li
                        class={[
                          "cut-row",
                          {
                            "is-active": workspace.editor.activeSegmentIndex() === index(),
                            "is-excluded": !segmentIncluded(segment()),
                          },
                        ]}
                        aria-label={`${segment().label || `Segment ${String(index() + 1).padStart(3, "0")}`}${segmentIncluded(segment()) ? " included" : " excluded"}`}
                        data-segment-id={id}
                      >
                        <button
                          class="cut-select"
                          type="button"
                          aria-pressed={
                            workspace.editor.activeSegmentIndex() === index() ? "true" : "false"
                          }
                          onClick={() => workspace.editor.setActiveSegmentIndex(index())}
                        >
                          <strong>
                            <span class="sr-only">Select cut {index() + 1}: </span>
                            {segment().label || `Segment ${String(index() + 1).padStart(3, "0")}`}
                          </strong>
                          <span class="text-xs">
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
                            aria-describedby={labelErrors()[id] ? `label-error-${id}` : undefined}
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
                          class="grid grid-cols-2 gap-2"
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
                                    onKeyDown={(event) => handleBoundaryKey(event, commit, cancel)}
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
                        <details class="cut-menu">
                          <summary class="btn btn-ghost btn-sm">Actions</summary>
                          <div class="cut-menu-panel">
                            <div class="cut-actions">
                              <button
                                class="btn btn-ghost btn-sm btn-square"
                                title="Move up"
                                aria-label={`Move cut ${index() + 1} up`}
                                disabled={index() === 0}
                                onClick={() => workspace.editor.moveSegment(index(), -1)}
                              >
                                <ArrowUp size={16} />
                              </button>
                              <button
                                class="btn btn-ghost btn-sm btn-square"
                                title="Move down"
                                aria-label={`Move cut ${index() + 1} down`}
                                disabled={
                                  index() === workspace.editor.present().segments.length - 1
                                }
                                onClick={() => workspace.editor.moveSegment(index(), 1)}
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
                                onClick={() => {
                                  const playheadMs = workspace.editor.playheadMs();
                                  if (workspace.editor.activeSegmentIndex() !== index()) {
                                    workspace.editor.setActiveSegmentIndex(index());
                                    workspace.editor.updateTimeline({ playheadMs });
                                  }
                                  workspace.editor.splitActiveSegment();
                                }}
                              >
                                <Scissors size={16} />
                              </button>
                              <button
                                class="btn btn-ghost btn-sm btn-square text-error"
                                title="Remove cut"
                                aria-label={`Remove cut ${index() + 1}`}
                                onClick={() => workspace.editor.removeSegment(index())}
                              >
                                <Trash2 size={16} />
                              </button>
                            </div>
                            <div class="cut-actions">
                              <button
                                class="btn btn-ghost btn-xs"
                                aria-label={`Play cut ${index() + 1}`}
                                aria-keyshortcuts="P"
                                onClick={() => {
                                  workspace.editor.setActiveSegmentIndex(index());
                                  workspace.preview.playActiveSegment(false);
                                }}
                              >
                                <Play size={14} aria-hidden="true" /> Play
                              </button>
                              <button
                                class="btn btn-ghost btn-xs"
                                aria-label={`Loop cut ${index() + 1}`}
                                aria-keyshortcuts="L"
                                onClick={() => {
                                  workspace.editor.setActiveSegmentIndex(index());
                                  workspace.preview.toggleLoopSelectedSegment();
                                }}
                              >
                                <Repeat2 size={14} aria-hidden="true" /> Loop
                              </button>
                            </div>
                          </div>
                        </details>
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
