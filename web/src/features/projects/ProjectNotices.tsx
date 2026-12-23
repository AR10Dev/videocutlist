import { Show } from "solid-js";
import { useWorkspace } from "../../app/WorkspaceContext";

export function ProjectNotices(props: { reconnect: (() => void) | undefined }) {
  const workspace = useWorkspace();
  const missing = () => workspace.projects.saveConflict() === "not_found";
  return (
    <div class="workspace-notices">
      <Show when={workspace.projects.relink()}>
        {(link) => (
          <div class="alert alert-soft alert-warning">
            <span role="alert">
              {link().project.name}: {link().item.mediaName || link().item.mediaId} is missing or
              changed. Choose a replacement in Media. Cuts stay in place; stream selection resets.
            </span>
            <button type="button" class="btn btn-sm" onClick={workspace.projects.cancelLink}>
              Cancel
            </button>
            <Show when={link().candidate}>
              {(media) => (
                <button
                  type="button"
                  class="btn btn-primary btn-sm h-auto whitespace-normal wrap-anywhere"
                  onClick={workspace.projects.confirmLink}
                >
                  Relink to {media().name}
                </button>
              )}
            </Show>
          </div>
        )}
      </Show>
      <Show when={props.reconnect}>
        <div class="alert alert-soft alert-warning">
          <span role="alert">Server access expired. Reopen the workspace to sign in again.</span>
          <button class="btn btn-sm" type="button" onClick={() => props.reconnect?.()}>
            Switch workspace
          </button>
        </div>
      </Show>
      <Show when={workspace.projects.restoration().failure}>
        {(failure) => (
          <div class="alert alert-soft alert-warning pointer-events-none!" role="alert">
            <span>
              Local recovery could not be {failure().operation === "read" ? "read" : "saved"}.
              Unsaved edits may not survive closing this tab.
            </span>
          </div>
        )}
      </Show>
      <Show when={!workspace.dirty() && workspace.projects.recovery()}>
        {(snapshot) => (
          <div class="alert alert-soft alert-info">
            <span role="status">
              Local recovery is available from {new Date(snapshot().savedAt).toLocaleString()}.
            </span>
            <button
              class="btn btn-sm"
              type="button"
              onClick={() => void workspace.projects.recoverProject()}
            >
              Recover local edits
            </button>
            <button
              class="btn btn-ghost btn-sm"
              type="button"
              onClick={workspace.projects.dismissRecovery}
            >
              Dismiss
            </button>
          </div>
        )}
      </Show>
      <Show when={workspace.projects.saveConflict()}>
        <div class="alert alert-soft alert-warning">
          <span role="alert">
            {missing()
              ? workspace.projects.saveError() || "Project not found. Autosave paused."
              : "Another client saved this project. Choose which version to keep."}
          </span>
          <div class="flex flex-wrap gap-2">
            <button
              class="btn btn-sm"
              type="button"
              disabled={workspace.projects.saveState() === "saving"}
              onClick={() =>
                missing()
                  ? workspace.projects.saveProject()
                  : workspace.projects.reloadRemoteProject()
              }
            >
              {missing() ? "Retry save" : "Reload remote project"}
            </button>
            <button
              class="btn btn-sm btn-primary"
              type="button"
              disabled={workspace.projects.saveState() === "saving"}
              onClick={() => void workspace.projects.saveAsNewProject()}
            >
              {missing() ? "Save as new project" : "Save local work as new project"}
            </button>
          </div>
        </div>
      </Show>
      <Show
        when={workspace.projects.saveState() === "failed" && !workspace.projects.saveConflict()}
      >
        <div class="alert alert-soft alert-error" role="alert">
          <span>{workspace.projects.saveError()}</span>
          <button
            class="btn btn-ghost btn-xs"
            type="button"
            onClick={() => void workspace.projects.saveProject()}
          >
            Retry save
          </button>
        </div>
      </Show>
    </div>
  );
}
