import { createEffect, createSignal, onCleanup, Show } from "solid-js";
import { Dialog } from "@kobalte/core/dialog";
import { DropdownMenu } from "@kobalte/core/dropdown-menu";
import { Tabs } from "@kobalte/core/tabs";
import {
  AlertCircle,
  CheckCircle2,
  Clapperboard,
  Download,
  CircleHelp,
  Ellipsis,
  FolderOpen,
  LoaderCircle,
  Redo2,
  Undo2,
  Save,
  Settings,
  X,
} from "@lucide/solid";
import { DetectionView } from "./features/detection/DetectionView";
import { CutsView } from "./features/editor/CutsView";
import { EditorView } from "./features/editor/EditorView";
import { QueueView } from "./features/queue/QueueView";
import { ExportView } from "./features/export/ExportView";
import { LibraryView } from "./features/media/LibraryView";
import { SettingsView } from "./features/settings/SettingsView";
import { ProjectDialog } from "./features/projects/ProjectDialog";
import { authenticationRequiredEvent } from "./api";
import { ProjectNotices } from "./features/projects/ProjectNotices";
import { createWorkspaceController } from "./app/controller";
import { createWorkspacePanelController } from "./app/panelController";
import { WorkspaceProvider } from "./app/WorkspaceContext";
import {
  ConfirmationProvider,
  createConfirmation,
  discardChanges,
} from "./components/ConfirmDialog";
import { applyAppearance } from "./features/settings/model";

export function App(props: { workspace?: string; switchWorkspace?: () => void }) {
  const controller = createWorkspaceController();
  const confirmation = createConfirmation();
  const { selected, projectName, revision } = controller;
  const [accessExpired, setAccessExpired] = createSignal(false);
  if (controller.server.desktop?.server) {
    const expired = () => setAccessExpired(true);
    window.addEventListener(authenticationRequiredEvent, expired);
    onCleanup(() => window.removeEventListener(authenticationRequiredEvent, expired));
  }
  const projectSaveState = controller.projects.saveState;
  const { settingsOpen, setSettingsOpen, openSettings, appearance } = controller.settings;
  createEffect(appearance, (preference) => {
    const media = window.matchMedia("(prefers-color-scheme: dark)");
    const apply = () => applyAppearance(preference, media.matches);
    apply();
    if (preference === "system") media.addEventListener("change", apply);
    return () => media.removeEventListener("change", apply);
  });
  const panel = createWorkspacePanelController({
    server: controller.server,
    selected,
    activeItem: controller.activeItemId,
    dirty: controller.dirty,
    closeSettings: setSettingsOpen,
  });
  const {
    activeTask,
    selectTask,
    narrowViewport,
    mediaWidth,
    segmentsWidth,
    mediaOpen,
    tasksOpen,
    projectToolsOpen,
    setProjectToolsOpen,
    openMediaPanel,
    closeMediaPanel,
    toggleMediaPanel,
    toggleTaskPanel,
    openTaskPanel,
    closeTaskPanel,
    closeOpenDrawer,
    resetPanelWidth,
    resizePanelWithKeyboard,
    beginPanelResize,
  } = panel;
  const mediaDrawerOpen = () => narrowViewport() && mediaOpen();
  const drawerId = () => {
    if (!narrowViewport() || settingsOpen()) return;
    if (mediaOpen()) return "media-panel";
    if (tasksOpen()) return "segments-panel";
  };
  let projectMenuTrigger: HTMLButtonElement | undefined;
  let openedSettingsOnDesktop = false;
  let settingsTrigger: HTMLButtonElement | undefined;
  let shortcutReturnFocus: HTMLElement | undefined;
  let queueDetails!: HTMLDetailsElement;
  const [queueTarget, setQueueTarget] = createSignal<{ batchId: string }>();
  const viewExportJob = (batchId: string) => {
    queueDetails.open = true;
    setQueueTarget({ batchId });
  };
  let disposed = false;
  const scheduledFrames = new Set<number>();
  const scheduleFrame = (callback: () => void) => {
    const frame = requestAnimationFrame(() => {
      scheduledFrames.delete(frame);
      if (!disposed) callback();
    });
    scheduledFrames.add(frame);
  };
  createEffect(activeTask, () => {
    document.getElementById("segments-panel")?.scrollTo(0, 0);
  });
  createEffect(drawerId, (id) => {
    if (!id) return;
    document.body.classList.add("drawer-open");
    scheduleFrame(() => {
      if (drawerId() !== id) return;
      const drawer = document.getElementById(id);
      if (drawer && !drawer.contains(document.activeElement))
        drawer
          .querySelector<HTMLButtonElement>("[data-drawer-close]")
          ?.focus({ preventScroll: true });
    });
    return () => document.body.classList.remove("drawer-open");
  });
  const dismissDrawer = (event: KeyboardEvent) => {
    if (
      drawerId() &&
      event.key === "Escape" &&
      !event.isComposing &&
      event.keyCode !== 229 &&
      !event.defaultPrevented &&
      event.target instanceof Element &&
      !event.target.closest(".modal, dialog, [role='menu']")
    ) {
      event.preventDefault();
      closeOpenDrawer();
    }
  };
  const openHelp = () => {
    shortcutReturnFocus = projectMenuTrigger;
    controller.editor.setShortcutHelpOpen(true);
  };
  const loadProjectFromMenu = () => setProjectToolsOpen(true);
  const newProject = async () => {
    const identity = controller.server.registry.get(controller.workspaceIdentity);
    const accepted = !controller.dirty() || (await confirmation.confirm(discardChanges));
    projectMenuTrigger?.focus({ preventScroll: true });
    if (identity === controller.server.registry.get(controller.workspaceIdentity))
      controller.projects.newProject(accepted);
  };
  async function switchWorkspace() {
    if (
      await confirmation.confirm({
        title: "Switch workspace?",
        message: `Leave ${props.workspace}? Unsaved changes may be lost. Local jobs and active downloads will stop. Server jobs keep running.`,
        action: "Switch workspace",
      })
    )
      props.switchWorkspace?.();
  }
  const Notices = () => (
    <ProjectNotices reconnect={accessExpired() ? () => void switchWorkspace() : undefined} />
  );
  const closeSettings = () => {
    setSettingsOpen(false);
    scheduleFrame(() => {
      if (settingsOpen()) return;
      if (openedSettingsOnDesktop && narrowViewport() && !mediaOpen())
        panel.restoreTriggerFocus("media");
      else settingsTrigger?.focus({ preventScroll: true });
    });
  };
  onCleanup(() => {
    disposed = true;
    for (const frame of scheduledFrames) cancelAnimationFrame(frame);
    scheduledFrames.clear();
  });
  const ProjectHeader = () => (
    <header
      class="project-sidebar-header"
      aria-label="Project controls"
      inert={drawerId() === "segments-panel"}
    >
      <h1 class="brand" aria-label="VideoCutList">
        <Clapperboard size={20} aria-hidden="true" /> <span>VideoCutList</span>
      </h1>
      <div class="project-identity">
        <strong title={projectName()}>{projectName()}</strong>
        <span
          class="project-save-state"
          aria-label="Project status"
          role="status"
          title={
            projectSaveState() === "failed"
              ? controller.projects.saveError() || "Save failed. Try again."
              : undefined
          }
        >
          {projectSaveState() === "saving" ? (
            <>
              <LoaderCircle class="spin" size={13} aria-hidden="true" /> Saving…
            </>
          ) : projectSaveState() === "failed" ? (
            <>
              <AlertCircle size={13} aria-hidden="true" /> Save failed
            </>
          ) : projectSaveState() === "unsaved" ? (
            <>
              <span class="status-dot" aria-hidden="true" />
              {revision() === 0 ? "Not saved yet" : "Unsaved changes"}
            </>
          ) : (
            <>
              <CheckCircle2 size={13} aria-hidden="true" /> Saved
            </>
          )}
        </span>
      </div>
      <div class="project-header-actions">
        <Show when={!mediaDrawerOpen()}>
          <div class="history-actions">
            <button
              class="btn btn-sm btn-square btn-ghost"
              type="button"
              title="Undo"
              aria-label="Undo"
              disabled={!controller.editor.timeline().past.length}
              onClick={controller.editor.undo}
            >
              <Undo2 size={16} aria-hidden="true" />
            </button>
            <button
              class="btn btn-sm btn-square btn-ghost"
              type="button"
              title="Redo"
              aria-label="Redo"
              disabled={!controller.editor.timeline().future.length}
              onClick={controller.editor.redo}
            >
              <Redo2 size={16} aria-hidden="true" />
            </button>
          </div>
        </Show>
        <button
          class="btn btn-ghost btn-sm btn-square min-h-8 min-w-8"
          type="button"
          title={projectSaveState() === "failed" ? "Retry save" : "Save project"}
          aria-label="Save project from project header"
          disabled={projectSaveState() === "saving"}
          onClick={() => void controller.projects.saveProject()}
        >
          <Save size={16} aria-hidden="true" />
        </button>
        <button
          class="btn btn-ghost btn-sm btn-square min-h-8 min-w-8"
          type="button"
          ref={(element) => (settingsTrigger = element)}
          title="Settings"
          aria-label="Settings"
          onClick={() => {
            openedSettingsOnDesktop = !narrowViewport();
            void openSettings();
          }}
        >
          <Settings size={16} aria-hidden="true" />
        </button>
        <DropdownMenu modal={false} placement="bottom-end">
          <DropdownMenu.Trigger
            ref={(element) => (projectMenuTrigger = element)}
            class="btn btn-ghost btn-sm btn-square min-h-8 min-w-8"
            title="Project menu"
            aria-label="Project menu"
          >
            <Ellipsis size={17} aria-hidden="true" />
          </DropdownMenu.Trigger>
          <DropdownMenu.Portal>
            <DropdownMenu.Content
              as="ul"
              class="menu menu-sm z-70 max-h-[min(70dvh,540px)] w-60 overflow-y-auto rounded-box bg-base-200 p-2 shadow-lg"
              onCloseAutoFocus={(event) => {
                if (projectToolsOpen() || controller.editor.shortcutHelpOpen())
                  event.preventDefault();
              }}
            >
              <li>
                <DropdownMenu.Item
                  as="button"
                  class="data-highlighted:bg-base-300"
                  onSelect={() => {
                    newProject().catch((error: unknown) =>
                      controller.setStatus(`Could not create project: ${String(error)}`),
                    );
                  }}
                >
                  New project
                </DropdownMenu.Item>
              </li>
              <li>
                <DropdownMenu.Item
                  as="button"
                  class="data-highlighted:bg-base-300"
                  onSelect={loadProjectFromMenu}
                >
                  <FolderOpen size={15} aria-hidden="true" /> Load project
                </DropdownMenu.Item>
              </li>
              <li>
                <DropdownMenu.Item
                  as="button"
                  class="data-highlighted:bg-base-300"
                  onSelect={() => setProjectToolsOpen(true)}
                >
                  <FolderOpen size={15} aria-hidden="true" /> Project tools
                </DropdownMenu.Item>
              </li>
              <li>
                <DropdownMenu.Item
                  as="button"
                  class="data-highlighted:bg-base-300"
                  onSelect={openHelp}
                >
                  <CircleHelp size={15} aria-hidden="true" /> Keyboard help
                </DropdownMenu.Item>
              </li>
              <Show when={props.workspace}>
                <li>
                  <DropdownMenu.Item
                    as="button"
                    class="grid data-highlighted:bg-base-300"
                    onSelect={() => void switchWorkspace()}
                  >
                    Switch workspace
                    <span class="truncate text-xs font-normal" title={props.workspace}>
                      {props.workspace}
                    </span>
                  </DropdownMenu.Item>
                </li>
              </Show>
            </DropdownMenu.Content>
          </DropdownMenu.Portal>
        </DropdownMenu>
        <Show when={mediaDrawerOpen()}>
          <button
            class="btn btn-ghost btn-sm btn-square ml-1"
            type="button"
            data-drawer-close
            aria-label="Close media library"
            onClick={() => closeMediaPanel()}
          >
            <X size={18} aria-hidden="true" />
          </button>
        </Show>
        <Show when={!narrowViewport()}>
          <button
            type="button"
            class="btn btn-sm btn-primary ml-3"
            onClick={() => openTaskPanel("export")}
          >
            <Download size={16} aria-hidden="true" />
            Export
          </button>
        </Show>
      </div>
    </header>
  );
  return (
    <ConfirmationProvider value={confirmation.confirm}>
      <WorkspaceProvider value={controller}>
        <confirmation.View />
        <main
          class={["app-shell", { "settings-open": settingsOpen() }]}
          aria-label="VideoCutlist segment selection"
          style={{
            "--media-panel-width": `${mediaOpen() ? mediaWidth() : 0}px`,
            "--segments-panel-width": `${tasksOpen() ? segmentsWidth() : 0}px`,
            "--media-handle-width": `${mediaOpen() ? 12 : 0}px`,
            "--segments-handle-width": `${tasksOpen() ? 12 : 0}px`,
          }}
          onKeyDown={dismissDrawer}
        >
          <Show when={!mediaDrawerOpen()}>
            <ProjectHeader />
          </Show>
          <Show when={!drawerId()}>
            <Notices />
          </Show>
          <Show when={projectToolsOpen()}>
            <ProjectDialog
              onClose={() => setProjectToolsOpen(false)}
              restoreFocus={() => projectMenuTrigger?.focus()}
            />
          </Show>
          <Dialog
            open={controller.editor.shortcutHelpOpen()}
            onOpenChange={controller.editor.setShortcutHelpOpen}
          >
            <Dialog.Portal>
              <div class="modal modal-open">
                <Dialog.Overlay class="modal-backdrop" />
                <Dialog.Content
                  aria-modal="true"
                  class="modal-box"
                  onOpenAutoFocus={() => {
                    shortcutReturnFocus ??=
                      document.activeElement instanceof HTMLElement
                        ? document.activeElement
                        : undefined;
                  }}
                  onCloseAutoFocus={() => {
                    shortcutReturnFocus?.focus();
                    shortcutReturnFocus = undefined;
                  }}
                >
                  <Dialog.Title id="shortcut-help-heading" class="text-lg font-bold">
                    Keyboard shortcuts
                  </Dialog.Title>
                  <p class="shortcut-help">
                    Outside text fields and dialogs; focused controls take priority.
                  </p>
                  <div
                    class="grid grid-cols-1 gap-3 sm:grid-cols-2"
                    aria-label="Keyboard shortcut reference"
                  >
                    <section>
                      <strong>Playback</strong>
                      <ul class="text-sm">
                        <li>Space: play / pause · , / .: step one frame</li>
                        <li>[ / ]: previous / next keyframe</li>
                        <li>← / →: seek 1 second when no boundary is selected</li>
                        <li>
                          {controller.editor.shortcut("P")} / {controller.editor.shortcut("L")}:
                          play / loop active cut · {controller.editor.shortcut("R")}: preview cuts
                          in order on the timeline
                        </li>
                      </ul>
                    </section>
                    <section>
                      <strong>Editing</strong>
                      <ul class="text-sm">
                        <li>
                          {controller.editor.shortcut("I")} / {controller.editor.shortcut("O")}:
                          mark In / Out · {controller.editor.shortcut("C")}: new draft ·{" "}
                          {controller.editor.shortcut("B")}: split
                        </li>
                        <li>← / →: nudge focused cut or boundary 100 ms</li>
                        <li>Ctrl+wheel: zoom at cursor · Shift+wheel: pan timeline</li>
                        <li>Delete / Backspace: remove active cut</li>
                        <li>
                          Ctrl/Cmd+Z: undo · Ctrl/Cmd+Y: redo · {controller.editor.shortcut("E")}:
                          create clips
                        </li>
                        <li>
                          Drag a cut on the timeline to move it. Hold Shift to disable snapping.
                        </li>
                        <li>Drag a grip in Cuts to change export order without changing times.</li>
                        <li>Esc: cancel drag, deselect cut or clear incomplete marks</li>
                      </ul>
                    </section>
                    <section>
                      <strong>Detection</strong>
                      <ul class="text-sm">
                        <li>When focus is in the candidate list:</li>
                        <li>A / Y / Enter on a candidate row: accept</li>
                        <li>R / X / N / Delete / Backspace: dismiss</li>
                      </ul>
                    </section>
                    <section>
                      <strong>Panels</strong>
                      <ul class="text-sm">
                        <li>When a panel separator is focused:</li>
                        <li>← / →: resize 16 px · Home / R: reset width</li>
                        <li>Shift+/: keyboard help</li>
                      </ul>
                    </section>
                  </div>
                  <div class="modal-action">
                    <Dialog.CloseButton class="btn btn-primary" aria-label="Close">
                      Close
                    </Dialog.CloseButton>
                  </div>
                </Dialog.Content>
              </div>
            </Dialog.Portal>
          </Dialog>
          <Show when={drawerId()}>
            <div class="drawer-backdrop" aria-hidden="true" onClick={closeOpenDrawer} />
          </Show>
          <aside
            id="media-panel"
            class={[
              "left-sidebar",
              {
                "is-collapsed": !mediaOpen() || (narrowViewport() && settingsOpen()),
                "drawer-open": drawerId() === "media-panel",
              },
            ]}
            aria-label="Media workspace"
            role={drawerId() === "media-panel" ? "dialog" : undefined}
            aria-modal={drawerId() === "media-panel" ? "true" : undefined}
            inert={!mediaOpen() || settingsOpen() || drawerId() === "segments-panel"}
          >
            <Show when={mediaDrawerOpen()}>
              <ProjectHeader />
            </Show>
            <Show when={drawerId() === "media-panel"}>
              <Notices />
            </Show>
            <LibraryView
              onChoose={(item) => {
                if (controller.projects.chooseLink(item)) return;
                controller.chooseMedia(item);
                if (drawerId() === "media-panel") closeMediaPanel();
              }}
            />
          </aside>
          <div
            class={[
              "panel-resizer media-resizer",
              { "is-collapsed": !mediaOpen() || settingsOpen() },
            ]}
            role="separator"
            aria-label="Resize media panel"
            aria-orientation="vertical"
            aria-valuemin="200"
            aria-valuemax="360"
            aria-valuenow={mediaWidth()}
            tabindex={0}
            onPointerDown={(event) => beginPanelResize("media", event)}
            onDblClick={() => resetPanelWidth("media")}
            onKeyDown={(event) => resizePanelWithKeyboard("media", event)}
          />
          <EditorView
            inert={Boolean(drawerId())}
            mediaOpen={mediaOpen()}
            tasksOpen={tasksOpen()}
            openMediaPanel={toggleMediaPanel}
            narrow={narrowViewport()}
            openTaskPanel={toggleTaskPanel}
            openMobileTask={openTaskPanel}
            onChooseMedia={openMediaPanel}
          />
          <div
            class={["panel-resizer segments-resizer", { "is-collapsed": !tasksOpen() }]}
            role="separator"
            aria-label="Resize segments panel"
            aria-orientation="vertical"
            aria-valuemin="200"
            aria-valuemax="420"
            aria-valuenow={segmentsWidth()}
            tabindex={0}
            onPointerDown={(event) => beginPanelResize("segments", event)}
            onDblClick={() => resetPanelWidth("segments")}
            onKeyDown={(event) => resizePanelWithKeyboard("segments", event)}
          />
          <Tabs
            as="aside"
            value={activeTask()}
            onChange={(value) => {
              if (value === "cuts" || value === "detection" || value === "export")
                selectTask(value);
            }}
            id="segments-panel"
            class={[
              "task-panel",
              {
                "is-collapsed": !tasksOpen() || (narrowViewport() && settingsOpen()),
                "drawer-open": drawerId() === "segments-panel",
              },
            ]}
            aria-label="Segments and workspace tasks"
            role={drawerId() === "segments-panel" ? "dialog" : undefined}
            aria-modal={drawerId() === "segments-panel" ? "true" : undefined}
            inert={!tasksOpen() || settingsOpen() || drawerId() === "media-panel"}
          >
            <div class="task-navigation">
              <Tabs.List
                onKeyDown={dismissDrawer}
                class="tabs workspace-task-tabs"
                aria-label="Workspace tasks"
              >
                <Tabs.Trigger id="cuts-tab" value="cuts" class="tab">
                  Cuts
                </Tabs.Trigger>
                <Tabs.Trigger
                  id="detection-tab"
                  value="detection"
                  class="tab"
                  disabled={!selected() || !controller.activeItemId()}
                >
                  Auto-detect
                </Tabs.Trigger>
                <Tabs.Trigger id="export-tab" value="export" class="tab">
                  Export
                </Tabs.Trigger>
              </Tabs.List>
              <Show when={drawerId() === "segments-panel"}>
                <button
                  class="btn btn-ghost btn-square btn-sm"
                  type="button"
                  data-drawer-close
                  aria-label="Close editing tools"
                  onClick={() => closeTaskPanel()}
                >
                  <X size={18} aria-hidden="true" />
                </button>
              </Show>
            </div>
            <Show when={drawerId() === "segments-panel"}>
              <Notices />
            </Show>
            <Tabs.Content
              id="cuts-tabpanel"
              value="cuts"
              forceMount
              hidden={activeTask() !== "cuts"}
            >
              <CutsView />
            </Tabs.Content>
            <Tabs.Content
              id="export-tabpanel"
              value="export"
              forceMount
              hidden={activeTask() !== "export"}
            >
              <ExportView onViewJob={viewExportJob} />
            </Tabs.Content>
            <Tabs.Content
              id="detection-tabpanel"
              value="detection"
              forceMount
              hidden={activeTask() !== "detection"}
            >
              <DetectionView />
            </Tabs.Content>
            <details
              ref={(element) => (queueDetails = element)}
              class="queue-footer mt-4 border-t border-base-300 pt-3"
            >
              <summary class="cursor-pointer text-sm">
                Queue <span class="badge badge-sm">{controller.export.batches().length}</span>
              </summary>
              <QueueView target={queueTarget()} />
            </details>
          </Tabs>
          <Show when={settingsOpen()}>
            <SettingsView onClose={closeSettings} />
          </Show>
        </main>
      </WorkspaceProvider>
    </ConfirmationProvider>
  );
}
