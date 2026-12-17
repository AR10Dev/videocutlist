import { useAtomValue } from "@effect/atom-solid";
import { For, Show, onCleanup } from "solid-js";
import * as AsyncResult from "effect/reactivity/AsyncResult";
import { useServerAtom } from "../../app/server";
import { useWorkspace } from "../../app/WorkspaceContext";
import { useConfirmation, discardChanges } from "../../components/ConfirmDialog";
import { LoadMoreButton } from "../../components/LoadMoreButton";
import { createProjectBrowser } from "./browser";

export function ProjectBrowser() {
  const { projects, server, dirty, workspaceIdentity, setStatus } = useWorkspace();
  const confirm = useConfirmation();
  const browser = createProjectBrowser(server);
  const page = useAtomValue(() => browser.page);
  const operation = useServerAtom(() => browser.result);
  const message = () => {
    if (operation.error()) return operation.error()!.message;
    if (AsyncResult.isSuccess(operation.result()) && !page().items.length)
      return "No saved projects yet. Choose media and save your first project.";
    return "";
  };
  const loadProject = async (id: string) => {
    const identity = server.registry.get(workspaceIdentity);
    const accepted = !dirty() || (await confirm(discardChanges));
    if (identity === server.registry.get(workspaceIdentity))
      projects.loadProject(id, undefined, accepted);
  };
  let projectList!: HTMLUListElement;
  onCleanup(browser.close);
  return (
    <details
      open
      onToggle={(event) => {
        if (event.currentTarget.open) browser.open();
        else browser.close();
      }}
    >
      <summary>Browse saved projects</summary>
      <button class="btn btn-ghost btn-sm" disabled={operation.waiting()} onClick={browser.refresh}>
        Refresh projects
      </button>
      <Show when={operation.waiting()}>
        <p role="status">Loading projects…</p>
      </Show>
      <Show when={message()}>
        <p role="status">{message()}</p>
      </Show>
      <ul
        ref={(element) => (projectList = element)}
        class="project-items"
        aria-label="Saved projects"
        tabindex={-1}
      >
        <For each={page().items}>
          {(project) => (
            <li>
              <button
                class="btn btn-ghost btn-sm"
                title={project.name}
                onClick={() => {
                  loadProject(project.id).catch((error: unknown) =>
                    setStatus(`Could not load project: ${String(error)}`),
                  );
                }}
              >
                <span class="truncate">{project.name}</span>
              </button>
              <small>
                Revision {project.revision} · {new Date(project.updatedAt).toLocaleDateString()}
              </small>
            </li>
          )}
        </For>
      </ul>
      <LoadMoreButton
        label="Load more projects"
        cursor={page().nextCursor}
        waiting={operation.waiting()}
        list={() => projectList}
        onLoad={browser.loadMore}
      />
    </details>
  );
}
