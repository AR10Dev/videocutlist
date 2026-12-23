import { useAtomValue } from "@effect/atom-solid";
import { apiErrorCode, apiErrorStatus } from "../../api";
import type * as EffectApiTypes from "../../generated/effect-api";
import { untrack, type Accessor, type Setter } from "solid-js";
import { Cause, Effect } from "effect";
import * as AtomRegistry from "effect/reactivity/AtomRegistry";
import * as AsyncResult from "effect/reactivity/AsyncResult";
import * as Atom from "effect/reactivity/Atom";
import { readServerAtom, useServerAtom } from "../../app/server";
import { newProjectId, validProjectId, type ProjectRecovery } from "./lifecycle";
import {
  copyProjectDocument,
  restoreProjectItem,
  type EditableProjectItem,
  type Media,
  type Project,
} from "./model";
import { validateSegments } from "../segments/model";
import { createProjectRecovery } from "./recovery";
import { createProjectSave, type ProjectSaveDeps } from "./save";
import type { TimelineHistory } from "../editor/timeline";
import type { AppSettings } from "../settings/model";

export type ProjectsControllerDeps = ProjectSaveDeps & {
  contextKey: Accessor<string>;
  selected: Accessor<Media | undefined>;
  activeItemId: Accessor<string | undefined>;
  projectItems: Accessor<EditableProjectItem[]>;
  setProjectItems: Setter<EditableProjectItem[]>;
  setSelectedExportItems: Setter<string[]>;
  replaceContext: (context: {
    projectId: string;
    projectName: string;
    revision: number;
    activeItemId?: string;
    selected?: Media;
    dirty: boolean;
  }) => void;
  replaceTimeline: (history: TimelineHistory) => void;
  setPreviewCenterMs: (ms: number) => void;
  settings: Accessor<AppSettings>;
  setMuted: Setter<boolean>;
  clearDetectionContext: () => void;
  setDiagnostics: () => void;
};

export function createProjectsController(deps: ProjectsControllerDeps) {
  const { registry, runtime } = deps.server;
  let disposed = false;
  const isDisposed = () => disposed;
  const local = createProjectRecovery(deps, isDisposed);
  const saves = createProjectSave(deps, local, isDisposed);

  type LoadRequest = {
    id: string;
    imported?: Project;
    recovery?: ProjectRecovery;
    history?: { revision: number; current: number };
    editorVersion: number;
    project: string;
    context: string;
    media?: string;
  };
  const isCurrentLoad = (request: LoadRequest) =>
    !disposed &&
    request.editorVersion === deps.editorVersion() &&
    request.project === deps.projectId() &&
    request.context === deps.contextKey() &&
    request.media === deps.selected()?.id;

  type LinkRequest = {
    request: LoadRequest;
    project: Project;
    item: EffectApiTypes.ProjectItem;
    candidate?: Media;
  };
  const link = Atom.keepAlive(Atom.make<LinkRequest | undefined>(undefined));
  const pending = useAtomValue(() => link);
  const relink = () => {
    const value = pending();
    return value && isCurrentLoad(value.request) ? value : undefined;
  };
  const performLoad = (request: LoadRequest) =>
    Effect.gen(function* () {
      registry.set(link, undefined);
      saves.cancelAutosave();
      yield* Effect.yieldNow;
      const { id, history } = request;
      let imported = request.imported;
      let loadedProject: Project;
      if (imported) loadedProject = imported;
      else {
        const resource = deps.server.project(id, history?.revision);
        deps.server.registry.refresh(resource);
        loadedProject = yield* readServerAtom(deps.server, resource);
        if (history) {
          if (history.current !== deps.revision()) return "stale" as const;
          loadedProject = imported = { ...loadedProject, revision: history.current };
        }
      }
      const project = copyProjectDocument(loadedProject);
      const sources = yield* Effect.forEach(
        project.items,
        (entry) => {
          const resource = deps.server.media(entry.mediaId);
          registry.refresh(resource);
          return readServerAtom(deps.server, resource).pipe(
            Effect.catch((error) =>
              apiErrorCode(error) === "not_found" || apiErrorStatus(error) === 404
                ? Effect.succeed(undefined)
                : Effect.fail(error),
            ),
          );
        },
        { concurrency: 6 },
      );
      if (
        !isCurrentLoad(request) ||
        (history && history.current !== deps.revision()) ||
        (request.recovery && local.recovery() !== request.recovery)
      )
        return "stale" as const;
      const restored: EditableProjectItem[] = [];
      for (const [index, item] of project.items.entries()) {
        const media = sources[index];
        if (!media || (item.sourceFingerprint && item.sourceFingerprint !== media.etag)) {
          registry.set(link, { request, project, item, candidate: media });
          deps.setStatus("Choose a replacement video in the media library.");
          return "unlinked" as const;
        }
        const error = validateSegments(
          item.segments.map((segment) => ({ ...segment })),
          media.durationMs,
        );
        if (error) return yield* Effect.fail(new Error(error));
        restored.push(restoreProjectItem(item, media));
      }
      const [first] = restored;
      if (!first) return yield* Effect.fail(new Error("Project has no media."));
      Atom.batch(() => {
        deps.clearDetectionContext();
        deps.setDiagnostics();
        deps.replaceContext({
          projectId: project.id,
          projectName: project.name,
          revision: project.revision,
          activeItemId: first.id,
          selected: first.media,
          dirty: Boolean(imported),
        });
        deps.setProjectItems(restored);
        const exportableItems = restored
          .filter(
            (item) =>
              item.timeline.present.segments.length > 0 &&
              !validateSegments(item.timeline.present.segments, item.media.durationMs),
          )
          .map((item) => item.id);
        deps.setSelectedExportItems(exportableItems.length ? exportableItems : [first.id]);
        deps.replaceTimeline(first.timeline);
        deps.setPreviewCenterMs(first.timeline.present.playheadMs);
        saves.resetConflict();
        deps.setMuted(first.muted);
        if (!imported) {
          local.remember(project.id, project.name);
        } else if (request.recovery) {
          // Keep the existing draft until this tab edits or saves the recovered work.
          local.markRecovered();
        } else {
          local.captureRecovery();
        }
        deps.setStatus(
          history
            ? "Revision opened. Save to restore it as the latest revision."
            : imported
              ? "Cut list imported. Save the project to keep it."
              : "Project loaded.",
        );
      });
      return "loaded" as const;
    }).pipe(
      Effect.mapError(
        () =>
          new Error(
            request.history
              ? "Revision unavailable. Only the last 25 saves since history was enabled are retained."
              : "Project could not be loaded. Check its media and try again.",
          ),
      ),
      Effect.tapError((error) =>
        Effect.sync(() => {
          if (isCurrentLoad(request)) deps.setStatus(error.message);
        }),
      ),
    );
  const loadCommand = deps.server.runtime.fn(performLoad);
  const releaseLoad = deps.server.registry.mount(loadCommand);
  const observedLoad = useServerAtom(() => loadCommand);
  const loadResult = () => {
    observedLoad.result();
    return deps.server.registry.get(loadCommand);
  };
  const loadProject = (
    id = deps.projectId(),
    imported?: Project,
    confirmed = !deps.dirty(),
    snapshot?: ProjectRecovery,
    history?: LoadRequest["history"],
  ): void => {
    if (disposed || !confirmed) return;
    if (!validProjectId(id)) {
      deps.setStatus("Project ID is invalid.");
      return;
    }
    deps.server.registry.set(loadCommand, {
      id,
      imported,
      recovery: snapshot,
      history,
      editorVersion: deps.editorVersion(),
      project: deps.projectId(),
      context: deps.contextKey(),
      media: deps.selected()?.id,
    });
  };

  const loadProjectEffect = (id: string, imported?: Project) =>
    Effect.suspend(() => {
      if (disposed) return Effect.void;
      if (!validProjectId(id)) return Effect.fail(new Error("Project ID is invalid."));
      return performLoad({
        id,
        imported,
        editorVersion: deps.editorVersion(),
        project: deps.projectId(),
        context: deps.contextKey(),
        media: deps.selected()?.id,
      }).pipe(Effect.asVoid);
    });
  const importProjectEffect = (document: EffectApiTypes.ProjectInput, confirmed: boolean) =>
    Effect.suspend(() => {
      if (!confirmed) return Effect.void;
      const id = newProjectId();
      return loadProjectEffect(id, {
        ...document,
        id,
        revision: 0,
        updatedAt: new Date().toISOString(),
      });
    });
  const newProjectCommand = deps.server.runtime.fn((confirmed: boolean) =>
    Effect.sync(() => {
      if (!confirmed || disposed) return;
      if (deps.dirty()) local.clearRecovery(deps.projectId());
      saves.cancelAutosave();
      saves.resetConflict();
      deps.clearDetectionContext();
      deps.server.registry.set(loadCommand, Atom.Interrupt);
      deps.replaceContext({
        projectId: newProjectId(),
        projectName: "Untitled project",
        revision: 0,
        dirty: false,
      });
      deps.setProjectItems([]);
      deps.setSelectedExportItems([]);
      deps.setPreviewCenterMs(0);
      deps.setDiagnostics();
      deps.replaceTimeline({
        past: [],
        present: { playheadMs: 0, segments: [], zoom: 1 },
        future: [],
      });
      local.forget();
      deps.setStatus("New project ready.");
    }),
  );
  const releaseNewProject = registry.mount(newProjectCommand);
  const newProject = (confirmed = !deps.dirty()) => {
    registry.set(newProjectCommand, confirmed);
    registry.get(newProjectCommand);
  };
  const recoverProject = () => {
    const snapshot = local.recovery();
    if (!snapshot) return;
    return loadProject(
      snapshot.projectId,
      {
        id: snapshot.projectId,
        revision: snapshot.revision,
        updatedAt: new Date(snapshot.savedAt).toISOString(),
        schemaVersion: 2,
        name: snapshot.name,
        items: snapshot.items,
      },
      true,
      snapshot,
    );
  };
  const saveAsNewCommand = deps.server.runtime.fn((duplicate: boolean) =>
    Effect.sync(() => {
      if (disposed) return;
      saves.cancelAutosave();
      deps.server.registry.set(loadCommand, Atom.Interrupt);
      saves.resetConflict();
      deps.replaceContext({
        projectId: newProjectId(),
        projectName: duplicate
          ? Array.from(deps.projectName()).slice(0, 113).join("") + " (copy)"
          : deps.projectName(),
        revision: 0,
        dirty: true,
        selected: deps.selected(),
        activeItemId: deps.activeItemId(),
      });
      local.captureRecovery();
    }),
  );
  const saveAsNewAndSave = runtime.fn((duplicate: boolean) =>
    Effect.gen(function* () {
      registry.set(saveAsNewCommand, duplicate);
      yield* AtomRegistry.getResult(registry, saveAsNewCommand, { suspendOnWaiting: true });
      return yield* saves.saveProjectEffect();
    }),
  );
  const releaseSaveAsNew = registry.mount(saveAsNewAndSave);
  const saveAsNewProject = () => registry.set(saveAsNewAndSave, false);
  const reloadRemoteProject = () => loadProject(deps.projectId(), undefined, true);
  const startupContext = untrack(deps.contextKey);
  const startupVersion = untrack(deps.editorVersion);
  const startupCommand = runtime.fn(() =>
    local.startupProject.pipe(
      Effect.flatMap((id) => {
        if (
          disposed ||
          !validProjectId(id) ||
          deps.dirty() ||
          startupContext !== deps.contextKey() ||
          startupVersion !== deps.editorVersion()
        )
          return Effect.void;
        registry.set(loadCommand, {
          id,
          editorVersion: deps.editorVersion(),
          project: deps.projectId(),
          context: deps.contextKey(),
          media: deps.selected()?.id,
        });
        return AtomRegistry.getResult(registry, loadCommand, { suspendOnWaiting: true }).pipe(
          Effect.asVoid,
          Effect.catch(() => Effect.void),
        );
      }),
    ),
  );
  const releaseStartup = registry.mount(startupCommand);
  registry.set(startupCommand, undefined);

  return {
    relink,
    cancelLink: () => registry.set(link, undefined),
    chooseLink: (candidate: Media) => {
      const current = relink();
      if (!current) return false;
      registry.set(link, { ...current, candidate });
      return true;
    },
    confirmLink: () => {
      const current = relink();
      if (!current?.candidate) return;
      const { project, item, candidate, request } = current;
      const items = project.items.map((entry) =>
        entry.id !== item.id
          ? entry
          : {
              ...entry,
              mediaId: candidate.id,
              sourceFingerprint: candidate.etag,
              mediaName: candidate.name,
              exportOptions: { ...entry.exportOptions, streamIndexes: undefined },
            },
      );
      loadProject(project.id, { ...project, items }, true, request.recovery);
    },
    explicitSaveCommand: saves.explicitSaveCommand,
    saveAsNewAndSave,
    loadCommand,
    saveProject: saves.saveProject,
    saveProjectEffect: saves.saveProjectEffect,
    saveResult: saves.saveResult,
    scheduleAutosave: saves.scheduleAutosave,
    captureRecovery: local.captureRecovery,
    saveAsNewProject,
    duplicate: () => registry.set(saveAsNewAndSave, true),
    openRevision: (revision: number) =>
      loadProject(deps.projectId(), undefined, !deps.dirty(), undefined, {
        revision,
        current: deps.revision(),
      }),
    reloadRemoteProject,
    recovery: local.recovery,
    recent: local.recent,
    restoration: local.restoration,
    restorationEffect: () =>
      AtomRegistry.getResult(registry, startupCommand, { suspendOnWaiting: true }),
    recoverProject,
    dismissRecovery: local.dismissRecovery,
    saveConflict: saves.saveConflict,
    conflictAtom: saves.conflictAtom,
    saveState: saves.saveState,
    saveError: saves.saveError,
    loadProject,
    loadProjectEffect,
    importProjectEffect,
    loadResult,
    loadPending: () => loadResult().waiting,
    loadError: () => {
      const result = loadResult();
      return AsyncResult.isFailure(result) && !Cause.hasInterrupts(result.cause)
        ? new Error("Project could not be loaded. Check its media and try again.")
        : undefined;
    },
    importProject: (document: EffectApiTypes.ProjectInput, confirmed = !deps.dirty()) => {
      const id = newProjectId();
      return loadProject(
        id,
        { ...document, id, revision: 0, updatedAt: new Date().toISOString() },
        confirmed,
      );
    },
    newProject,
    dispose: () => {
      if (disposed) return;
      disposed = true;
      registry.set(saveAsNewAndSave, Atom.Interrupt);
      registry.set(newProjectCommand, Atom.Interrupt);
      registry.set(loadCommand, Atom.Interrupt);
      registry.set(startupCommand, Atom.Interrupt);
      saves.dispose();
      local.dispose();
      releaseSaveAsNew();
      releaseNewProject();
      releaseStartup();
      releaseLoad();
    },
  };
}
