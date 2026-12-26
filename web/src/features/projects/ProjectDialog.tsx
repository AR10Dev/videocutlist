import { createEffect, createSignal, onCleanup, Show } from "solid-js";
import { useWorkspace } from "../../app/WorkspaceContext";
import { useServerAtom } from "../../app/server";
import { createProjectToolsSession } from "./import";
import { ProjectBrowser } from "./ProjectBrowser";

import { useConfirmation, discardChanges } from "../../components/ConfirmDialog";

export function ProjectDialog(props: { onClose: () => void; restoreFocus: () => void }) {
  const workspace = useWorkspace();
  const confirm = useConfirmation();
  const tools = createProjectToolsSession(workspace, () => confirm(discardChanges));
  const operationState = useServerAtom(() => tools.result);
  const pending = () => operationState.waiting();
  const [dialog, setDialog] = createSignal<HTMLDialogElement>();
  createEffect(dialog, (element) => element?.showModal());
  onCleanup(() => {
    tools.close();
  });

  const importCutList = (event: Event & { currentTarget: HTMLInputElement }) => {
    const file = event.currentTarget.files?.[0];
    event.currentTarget.value = "";
    if (!file) return;
    tools.import(file);
  };

  return (
    <dialog
      ref={setDialog}
      class="modal"
      aria-labelledby="project-tools-heading"
      onKeyDown={(event) => {
        // Keep the closing dropdown from consuming the dialog's native Escape.
        if (event.key === "Escape") event.stopPropagation();
      }}
      onClose={() => {
        props.onClose();
        props.restoreFocus();
      }}
    >
      <div class="modal-box project-tools max-h-[min(90dvh,760px)] max-w-2xl">
        <div class="project-tools-header">
          <h2 id="project-tools-heading" class="m-0 text-lg font-bold">
            Project tools
          </h2>
          <form method="dialog">
            <button
              class="btn btn-ghost btn-sm"
              type="submit"
              aria-label="Close project tools"
              autofocus
            >
              Close
            </button>
          </form>
        </div>
        <section aria-labelledby="current-project-heading" class="mt-4 grid gap-2">
          <h3 id="current-project-heading" class="sr-only">
            Current project
          </h3>
          <label for="project-name">Project name</label>
          <input
            id="project-name"
            class="input input-sm w-full min-w-0"
            value={workspace.projectName()}
            onInput={(event) => {
              workspace.editProjectName(event.currentTarget.value);
            }}
          />
          <div class="flex flex-wrap items-center justify-between gap-2">
            <span class="text-xs text-base-content/80">Revision {workspace.revision()}</span>
            <button
              class="btn btn-primary btn-sm"
              type="button"
              disabled={workspace.projects.saveState() === "saving"}
              onClick={() => void workspace.projects.saveProject()}
            >
              {workspace.projects.saveState() === "saving" ? "Saving…" : "Save project"}
            </button>
          </div>
          <div class="flex flex-wrap gap-2">
            <button
              class="btn btn-sm"
              disabled={
                !workspace.activeItemId() ||
                workspace.dirty() ||
                workspace.projects.saveState() === "saving"
              }
              onClick={() => workspace.projects.duplicate()}
            >
              Duplicate project
            </button>
            <button
              class="btn btn-sm"
              disabled={pending() || !workspace.activeItemId()}
              onClick={() => tools.export("json")}
            >
              Download project JSON
            </button>
          </div>
          <Show when={workspace.revision() > 1}>
            <details>
              <summary>Revision history</summary>
              <p class="text-sm">
                Open a previous save as a draft. Save to restore it, or reload to discard it. Up to
                25 previous revisions are kept.
              </p>
              <form
                class="flex flex-wrap gap-2"
                onSubmit={(event) => {
                  event.preventDefault();
                  workspace.projects.openRevision(
                    Number(new FormData(event.currentTarget).get("revision")),
                  );
                }}
              >
                <input
                  class="input input-sm w-28"
                  required
                  type="number"
                  name="revision"
                  aria-label="Previous revision"
                  min={Math.max(1, workspace.revision() - 25)}
                  max={workspace.revision() - 1}
                  value={workspace.revision() - 1}
                />
                <button
                  class="btn btn-sm"
                  disabled={workspace.dirty() || workspace.projects.loadPending()}
                >
                  Open revision
                </button>
              </form>
            </details>
          </Show>
        </section>
        <details class="mt-4">
          <summary>Interchange</summary>
          <p class="text-xs text-base-content/80">Project ID: {workspace.projectId()}</p>
          <p class="text-sm text-base-content/70">
            Import a project JSON, CSV cut list, or chapters text. Legacy project JSON requires its
            media to be selected. Chapters include every cut and lose exclusion flags. Use CSV to
            keep them.
          </p>
          <label for="import-cut-list">Import cut list</label>
          <input
            id="import-cut-list"
            class="file-input file-input-sm mt-1 w-full min-w-0"
            type="file"
            accept="application/json,.json,text/csv,.csv,text/plain,.txt,.chapters"
            disabled={pending()}
            onChange={importCutList}
          />
          <div class="mt-2 flex flex-wrap gap-2">
            <button
              class="btn btn-ghost btn-sm"
              type="button"
              disabled={pending() || !workspace.activeItemId()}
              onClick={() => tools.export("csv")}
            >
              Download CSV cut list
            </button>
            <button
              class="btn btn-ghost btn-sm"
              type="button"
              disabled={pending() || !workspace.activeItemId()}
              onClick={() => tools.export("chapters")}
            >
              Download chapters
            </button>
          </div>
        </details>
        <ProjectBrowser />
        <Show when={workspace.projects.relink()}>
          <p role="alert">
            A video is missing or changed. Close project tools and choose a replacement in Media.
          </p>
        </Show>
        <p class="project-message" role="status" aria-live="polite">
          {workspace.status()}
        </p>
      </div>
      <form method="dialog" class="modal-backdrop" aria-hidden="true">
        <button type="submit" tabindex={-1}>
          Close project tools
        </button>
      </form>
    </dialog>
  );
}
