import { Show } from "solid-js";
import { Notice } from "../../components/Notice";
import {
  ChevronRight,
  Download,
  Film,
  FolderOpen,
  PanelLeft,
  PanelRight,
  Scissors,
} from "@lucide/solid";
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
  openMobileTask: (task: "cuts" | "export", trigger: HTMLButtonElement) => void;
}) {
  const workspace = useWorkspace();
  const { activeSegment, activeSegmentIndex, editingInMs, editingOutMs, duration } =
    workspace.editor;
  const cutCount = () => workspace.editor.present().segments.length;
  const openCuts = (event: { currentTarget: HTMLButtonElement }) =>
    props.openMobileTask("cuts", event.currentTarget);
  const time = (ms: number | undefined, fallback = "unset") =>
    ms === undefined ? fallback : formatTime(ms, duration());
  installEditorShortcuts(workspace.editor);
  const mediaPanelAction = () => (props.mediaOpen ? "Hide media library" : "Show media library");
  const MediaToggle = () => (
    <button
      class={props.narrow ? "btn btn-ghost" : "btn btn-ghost btn-sm btn-square"}
      type="button"
      title={mediaPanelAction()}
      aria-label={mediaPanelAction()}
      aria-expanded={props.mediaOpen ? "true" : "false"}
      aria-controls="media-panel"
      onClick={() => props.openMediaPanel()}
    >
      {props.narrow ? (
        <>
          <FolderOpen size={18} aria-hidden="true" /> Media
        </>
      ) : (
        <PanelLeft size={16} aria-hidden="true" />
      )}
    </button>
  );
  const tasksPanelAction = () => (props.tasksOpen ? "Hide editing tools" : "Show editing tools");
  return (
    <>
      <section class="editor-panel" aria-labelledby="timeline-heading" inert={props.inert}>
        <div class="panel-heading editor-heading">
          <h2 id="timeline-heading" tabindex={-1}>
            <span class="sr-only">Timeline</span>
            <Film size={16} aria-hidden="true" />
            <span aria-hidden="true" title={workspace.selected()?.name}>
              {workspace.selected()?.name ?? "Preview"}
            </span>
          </h2>

          <Show when={!props.narrow}>
            <div class="panel-actions">
              <MediaToggle />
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
              </button>
            </div>
          </Show>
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
            Playhead {time(workspace.editor.playheadMs())}.{" "}
            <span
              role={props.narrow ? "status" : undefined}
              aria-label={props.narrow ? "Cut range" : undefined}
            >
              In marker {time(editingInMs())}. Out marker {time(editingOutMs())}.{" "}
              {cutCount() ? `${cutCount()} ${cutCount() === 1 ? "cut" : "cuts"}.` : "No cuts."}
            </span>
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
        </section>
      </Show>
      <Show when={props.narrow}>
        <Show when={workspace.selected()}>
          <button class="cut-readout" type="button" inert={props.inert} onClick={openCuts}>
            <Scissors size={18} aria-hidden="true" />
            <span>
              <strong>
                {activeSegment()?.label || (activeSegment() ? "Selected cut" : "Mark a cut")}
              </strong>
              <span>
                {editingInMs() === undefined && editingOutMs() === undefined
                  ? "Choose in and out points"
                  : `${time(editingInMs(), "—")} – ${time(editingOutMs(), "—")}`}
              </span>
            </span>
            <Show when={activeSegmentIndex() !== undefined}>
              Cut {activeSegmentIndex()! + 1} of {cutCount()}
            </Show>
            <ChevronRight size={16} aria-hidden="true" />
          </button>
        </Show>
        <div class="mobile-dock" inert={props.inert}>
          <MediaToggle />
          <button
            class="btn btn-ghost"
            type="button"
            aria-label={`Cuts (${cutCount()}) — ${tasksPanelAction()}`}
            aria-expanded={props.tasksOpen ? "true" : "false"}
            aria-controls="segments-panel"
            onClick={openCuts}
          >
            <Scissors size={18} aria-hidden="true" /> Cuts ({cutCount()})
          </button>
          <button
            class="btn btn-primary"
            type="button"
            onClick={(event) => props.openMobileTask("export", event.currentTarget)}
          >
            <Download size={18} aria-hidden="true" /> Export
          </button>
        </div>
      </Show>
    </>
  );
}
