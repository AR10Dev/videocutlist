import { Show } from "solid-js";
import { Notice } from "../../components/Notice";
import { Download, Film, PanelLeft, PanelRight, Redo2, Undo2 } from "@lucide/solid";
import { installEditorShortcuts } from "./shortcuts";
import { Timeline } from "./Timeline";
import { formatTime } from "../preview/model";
import { PreviewPlayer } from "../preview/PreviewPlayer";
import { useWorkspace } from "../../app/WorkspaceContext";

export function EditorView(props: {
  inert: boolean;
  onChooseMedia: () => void;
  mediaOpen: boolean;
  tasksOpen: boolean;
  openMediaPanel: () => void;
  openTaskPanel: () => void;
  narrow: boolean;
  openExport: (trigger: HTMLButtonElement) => void;
}) {
  const workspace = useWorkspace();
  installEditorShortcuts(workspace.editor);
  const mediaPanelAction = () => (props.mediaOpen ? "Hide media library" : "Show media library");
  const tasksPanelAction = () => (props.tasksOpen ? "Hide editing tools" : "Show editing tools");
  return (
    <>
      <section class="editor-panel" aria-labelledby="timeline-heading" inert={props.inert}>
        <div class="panel-heading editor-heading">
          <h2 id="timeline-heading" tabindex={-1}>
            <span class="sr-only">Timeline</span>
            <span aria-hidden="true" title={workspace.selected()?.name}>
              {workspace.selected()?.name ?? "Preview"}
            </span>
          </h2>
          <div class="editor-heading-actions">
            <button
              class="btn btn-sm btn-square btn-ghost"
              type="button"
              title="Undo"
              aria-label="Undo"
              disabled={!workspace.editor.timeline().past.length}
              onClick={workspace.editor.undo}
            >
              <Undo2 size={16} aria-hidden="true" />
            </button>
            <button
              class="btn btn-sm btn-square btn-ghost"
              type="button"
              title="Redo"
              aria-label="Redo"
              disabled={!workspace.editor.timeline().future.length}
              onClick={workspace.editor.redo}
            >
              <Redo2 size={16} aria-hidden="true" />
            </button>
          </div>
          <div class="panel-actions">
            <button
              class="btn btn-ghost btn-sm btn-square"
              type="button"
              title={mediaPanelAction()}
              aria-label={mediaPanelAction()}
              aria-expanded={props.mediaOpen ? "true" : "false"}
              aria-controls="media-panel"
              onClick={() => props.openMediaPanel()}
            >
              <PanelLeft size={16} aria-hidden="true" />
              <Show when={props.narrow}>Media</Show>
            </button>
            <button
              class="btn btn-ghost btn-sm btn-square"
              type="button"
              title={tasksPanelAction()}
              aria-label={tasksPanelAction()}
              aria-expanded={props.tasksOpen ? "true" : "false"}
              aria-controls="segments-panel"
              onClick={() => props.openTaskPanel()}
            >
              <PanelRight size={16} aria-hidden="true" />
              <Show when={props.narrow}>Tools</Show>
            </button>
            <Show when={props.narrow}>
              <button
                class="btn btn-primary btn-sm"
                type="button"
                onClick={(event) => props.openExport(event.currentTarget)}
              >
                <Download size={16} aria-hidden="true" />
                Export
              </button>
            </Show>
          </div>
        </div>
        <Show
          when={workspace.selected()}
          fallback={
            <section class="editor-onboarding" aria-labelledby="editor-onboarding-heading">
              <Film size={40} strokeWidth={1.5} class="text-base-content/60" aria-hidden="true" />
              <h3 id="editor-onboarding-heading">Choose a video to begin</h3>
              <p>Mark an in point and an out point to create your first cut.</p>
              <button class="btn btn-primary" type="button" onClick={props.onChooseMedia}>
                Choose a video
              </button>
            </section>
          }
        >
          <Show when={workspace.metadataError()}>
            {(message) => (
              <Notice variant="error">
                <span>{message()}</span>
                <button
                  class="btn btn-ghost btn-xs"
                  type="button"
                  disabled={workspace.metadataLoading()}
                  onClick={workspace.retryMetadata}
                >
                  {workspace.metadataLoading() ? "Retrying…" : "Retry metadata"}
                </button>
              </Notice>
            )}
          </Show>
          <p id="timeline-description" class="sr-only">
            Playhead {formatTime(workspace.editor.playheadMs(), workspace.editor.duration())}. In
            marker{" "}
            {workspace.editor.editingInMs() === undefined
              ? "unset"
              : formatTime(workspace.editor.editingInMs()!, workspace.editor.duration())}
            . Out marker{" "}
            {workspace.editor.editingOutMs() === undefined
              ? "unset"
              : formatTime(workspace.editor.editingOutMs()!, workspace.editor.duration())}
            .{" "}
            {workspace.editor.present().segments.length
              ? `${workspace.editor.present().segments.length} cuts selected.`
              : "No cuts selected."}
          </p>
          <Show when={workspace.preview.assetStatus()}>
            {(message) => (
              <Notice variant="info">
                <span>{message()}</span>
                <button
                  class="btn btn-ghost btn-xs"
                  type="button"
                  onClick={workspace.preview.retryAssets}
                >
                  Retry assets
                </button>
              </Notice>
            )}
          </Show>
          <PreviewPlayer />
          <Show when={workspace.editor.editorStatus()}>
            <p class="control-help" role="alert">
              {workspace.editor.editorStatus()}
            </p>
          </Show>
        </Show>
      </section>
      <Show when={workspace.selected()}>
        <section class="timeline-wrap" aria-label="Timeline controls" inert={props.inert}>
          <Timeline />
          <Show when={props.narrow}>
            <div class="cut-readout" role="status">
              <span>
                {workspace.editor.present().segments.length}{" "}
                {workspace.editor.present().segments.length === 1 ? "cut" : "cuts"}
              </span>
              <Show
                when={
                  workspace.editor.editingInMs() !== undefined ||
                  workspace.editor.editingOutMs() !== undefined
                }
                fallback={<span>Mark a cut with Set in and Set out.</span>}
              >
                <span>
                  In{" "}
                  {workspace.editor.editingInMs() === undefined
                    ? "—"
                    : formatTime(workspace.editor.editingInMs()!, workspace.editor.duration())}
                </span>
                <span>
                  Out{" "}
                  {workspace.editor.editingOutMs() === undefined
                    ? "—"
                    : formatTime(workspace.editor.editingOutMs()!, workspace.editor.duration())}
                </span>
              </Show>
            </div>
          </Show>
        </section>
      </Show>
    </>
  );
}
