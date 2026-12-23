import { useAtomValue } from "@effect/atom-solid";
import { Cause, Effect, Exit } from "effect";
import * as AtomRegistry from "effect/reactivity/AtomRegistry";
import * as AsyncResult from "effect/reactivity/AsyncResult";
import * as Atom from "effect/reactivity/Atom";
import type { Setter } from "solid-js";
import { ApiFailure, apiErrorCode } from "../../api";
import { runServerMutation, useServerAtom } from "../../app/server";
import { validateSegments } from "../segments/model";
import { validProjectId } from "./lifecycle";
import { copyProjectDocument, serializeProjectItem, type Project } from "./model";
import type { createProjectRecovery, ProjectRecoveryDeps } from "./recovery";

type SaveState = "unsaved" | "saving" | "saved" | "failed";

export type ProjectSaveDeps = ProjectRecoveryDeps & {
  setRevision: Setter<number>;
  setDirty: Setter<boolean>;
  setStatus: Setter<string>;
};

export function createProjectSave(
  deps: ProjectSaveDeps,
  local: Pick<
    ReturnType<typeof createProjectRecovery>,
    "clearRecovery" | "remember" | "captureRecovery"
  >,
  isDisposed: () => boolean,
) {
  const { registry, runtime } = deps.server;
  const conflict = Atom.keepAlive(
    Atom.make<"revision_conflict" | "not_found" | undefined>(undefined),
  );
  const observedConflict = useAtomValue(() => conflict);
  const saveConflict = () => {
    observedConflict();
    return registry.get(conflict);
  };
  const resetConflict = () => registry.set(conflict, undefined);
  const pendingSave = Atom.keepAlive(Atom.make<"auto" | "explicit" | undefined>(undefined));
  const performSave = Effect.gen(function* () {
    const snapshot = {
      project: deps.projectId(),
      editorVersion: deps.editorVersion(),
      revision: deps.revision(),
      name: deps.projectName(),
      items: deps.editableItems(),
    };
    if (!validProjectId(snapshot.project))
      return yield* Effect.fail(new Error("Project ID is invalid."));
    if (!snapshot.name.trim()) return yield* Effect.fail(new Error("Project name is required."));
    if (Array.from(snapshot.name).length > 120)
      return yield* Effect.fail(new Error("Project name must be 120 Unicode characters or fewer."));
    if (!snapshot.items.length) return yield* Effect.fail(new Error("Add media before saving."));
    for (const item of snapshot.items) {
      const error = validateSegments(item.timeline.present.segments, item.media.durationMs);
      if (error) return yield* Effect.fail(new Error(`${item.media.name}: ${error}`));
    }

    const payload = {
      revision: snapshot.revision,
      schemaVersion: 2 as const,
      name: snapshot.name,
      items: snapshot.items.map(serializeProjectItem),
    };
    const mutation = deps.server.generatedApi.mutation("default", "putProject");
    const result = yield* Effect.exit(
      runServerMutation(registry, mutation, {
        params: { projectId: snapshot.project },
        payload,
      }),
    );
    // Switching the preview does not invalidate a save of the whole project.
    if (
      isDisposed() ||
      snapshot.project !== deps.projectId() ||
      snapshot.revision !== deps.revision()
    )
      return;
    if (Exit.isFailure(result)) {
      if (Cause.hasInterrupts(result.cause)) return yield* Effect.interrupt;
      const failure = Cause.squash(result.cause);
      const code = apiErrorCode(failure);
      if (code === "revision_conflict" || (code === "not_found" && snapshot.revision > 0)) {
        registry.set(pendingSave, undefined);
        registry.set(conflict, code);
        return yield* Effect.fail(
          new Error(
            code === "not_found"
              ? "Project not found. Autosave paused. Retry with the original database or save a new copy."
              : "Project changed on another client. Reload it or save local work as a new project.",
          ),
        );
      }
      return yield* Effect.fail(
        new Error(
          failure instanceof ApiFailure
            ? failure.code === "invalid_project" || failure.code === "source_changed"
              ? failure.message
              : `Project save failed (${failure.status}). Retry when ready.`
            : "Project save failed. Retry when ready.",
        ),
      );
    }
    const project = copyProjectDocument(result.value);
    Atom.batch(() => {
      deps.setRevision(project.revision);
      resetConflict();
      if (snapshot.editorVersion === deps.editorVersion()) {
        deps.setDirty(false);
        local.clearRecovery(snapshot.project);
        local.remember(project.id, project.name);
        deps.setStatus(`Project saved (revision ${project.revision}).`);
      } else {
        deps.setDirty(true);
        local.captureRecovery();
        registry.update(pendingSave, (kind) => kind ?? "auto");

        registry.set(autosaveCommand, Atom.Interrupt);
        deps.setStatus("Project saved; newer edits remain unsaved.");
      }
    });
    return project;
  });

  const saveCommand = runtime.fn(() =>
    Effect.gen(function* () {
      yield* Effect.yieldNow;
      let latest: Project | undefined;
      while (registry.get(pendingSave) && !isDisposed()) {
        registry.set(pendingSave, undefined);
        latest = yield* performSave;
      }
      return latest;
    }).pipe(
      Effect.tapError((error) => Effect.sync(() => deps.setStatus(error.message))),
      Effect.ensuring(Effect.sync(() => registry.set(pendingSave, undefined))),
    ),
  );
  const requestSave = (kind: "auto" | "explicit"): Effect.Effect<Project | undefined, Error> =>
    Effect.suspend(() => {
      if (isDisposed() || (kind === "auto" && saveConflict())) return Effect.succeed(undefined);
      registry.update(pendingSave, (pending) =>
        kind === "explicit" ? "explicit" : (pending ?? "auto"),
      );
      if (!registry.get(saveCommand).waiting) registry.set(saveCommand, undefined);
      return AtomRegistry.getResult(registry, saveCommand, { suspendOnWaiting: true });
    });
  const autosaveCommand = runtime.fn(() =>
    Effect.sleep(750).pipe(Effect.flatMap(() => requestSave("auto"))),
  );
  const releaseSave = registry.mount(saveCommand);
  const releaseAutosave = registry.mount(autosaveCommand);
  const observedSave = useServerAtom(() => saveCommand);
  const saveResult = () => {
    observedSave.result();
    return registry.get(saveCommand);
  };
  const saveError = () => {
    const result = saveResult();
    if (result.waiting || !AsyncResult.isFailure(result) || Cause.hasInterrupts(result.cause))
      return "";
    const failure = Cause.squash(result.cause);
    return failure instanceof Error ? failure.message : "Project save failed. Retry when ready.";
  };
  const saveState = (): SaveState =>
    saveResult().waiting
      ? "saving"
      : saveError()
        ? "failed"
        : deps.revision() > 0 && !deps.dirty()
          ? "saved"
          : "unsaved";
  const cancelAutosave = () => {
    registry.set(autosaveCommand, Atom.Interrupt);
    registry.set(saveCommand, Atom.Interrupt);
    registry.set(pendingSave, undefined);
  };
  const scheduleAutosave = () => {
    if (isDisposed()) return;
    local.captureRecovery();
    if (saveConflict()) return;
    if (!registry.get(saveCommand).waiting) registry.set(saveCommand, Atom.Reset);
    registry.set(autosaveCommand, undefined);
  };
  const saveProjectEffect = () =>
    Effect.suspend(() => {
      if (isDisposed()) return Effect.succeed(undefined);
      registry.set(autosaveCommand, Atom.Interrupt);
      local.captureRecovery();
      return requestSave("explicit");
    });
  const explicitSaveCommand = runtime.fn(() => saveProjectEffect());
  const releaseExplicitSave = registry.mount(explicitSaveCommand);
  const saveProject = () => registry.set(explicitSaveCommand, undefined);

  return {
    explicitSaveCommand,
    saveProject,
    saveProjectEffect,
    saveResult,
    scheduleAutosave,
    saveConflict,
    conflictAtom: conflict,
    saveState,
    saveError,
    cancelAutosave,
    resetConflict,
    dispose: () => {
      registry.set(explicitSaveCommand, Atom.Interrupt);
      cancelAutosave();
      releaseExplicitSave();
      releaseSave();
      releaseAutosave();
    },
  };
}
