import { useAtomValue } from "@effect/atom-solid";
import { Effect } from "effect";
import * as AtomRegistry from "effect/reactivity/AtomRegistry";
import type { Accessor } from "solid-js";
import * as Atom from "effect/reactivity/Atom";
import type { ServerState } from "../../app/server";
import {
  recentProjectsKey,
  validProjectId,
  recoverySchema,
  recoveryKey,
  rememberedProjectKey,
  rememberedProjectSchema,
  recentProjectsSchema,
  type ProjectRecovery,
} from "./lifecycle";
import { serializeProjectItem, type EditableProjectItem } from "./model";
import { recoveryStorage } from "./recoveryStorage";

export type ProjectRecoveryDeps = {
  server: ServerState;
  projectId: Accessor<string>;
  projectName: Accessor<string>;
  revision: Accessor<number>;
  dirty: Accessor<boolean>;
  editorVersion: Accessor<number>;
  editableItems: () => EditableProjectItem[];
};

export function createProjectRecovery(deps: ProjectRecoveryDeps, isDisposed: () => boolean) {
  const { registry, runtime } = deps.server;
  const recoveryDrafts = recoveryStorage();
  const recoveryValue = deps.server.persistence.value({
    key: recoveryKey,
    schema: recoverySchema,
    defaultValue: null,
    removeWhen: (value) => value === null,
    storage: recoveryDrafts.storage,
  });
  const recentValue = deps.server.persistence.value({
    key: recentProjectsKey,
    schema: recentProjectsSchema,
    defaultValue: [],
  });
  const rememberedValue = deps.server.persistence.value({
    key: rememberedProjectKey,
    schema: rememberedProjectSchema,
    defaultValue: null,
    removeWhen: (value) => value === null,
    legacy: {
      onDecodeFailure: true,
      restore: (_store, raw) => Effect.succeed(validProjectId(raw) ? raw : undefined),
    },
  });
  const observedRecovery = useAtomValue(() => recoveryValue.value);
  const recovery = () => {
    observedRecovery();
    return registry.get(recoveryValue.value) ?? undefined;
  };
  const observedRestoration = useAtomValue(() => recoveryValue.status);
  const restoration = () => {
    observedRestoration();
    return registry.get(recoveryValue.status);
  };
  const observedRecent = useAtomValue(() => recentValue.value);
  const recent = () => {
    observedRecent();
    return registry.get(recentValue.value);
  };
  const initialized = Effect.gen(function* () {
    for (const value of [recoveryValue, recentValue, rememberedValue])
      yield* AtomRegistry.getResult(registry, value.initialize, { suspendOnWaiting: true });
  });
  const rememberCommand = runtime.fn(({ id, label }: { id: string; label: string }) =>
    initialized.pipe(
      Effect.tap(() =>
        Effect.sync(() => {
          if (isDisposed() || id !== deps.projectId()) return;
          registry.set(
            recentValue.value,
            [
              { id, label, lastOpened: Date.now() },
              ...recent().filter((item) => item.id !== id),
            ].slice(0, 20),
          );
          registry.set(rememberedValue.value, id);
        }),
      ),
    ),
  );
  const releaseRemember = registry.mount(rememberCommand);
  const remember = (id: string, label: string) => registry.set(rememberCommand, { id, label });
  const captureRecovery = () => {
    if (!deps.dirty()) return;
    const items = deps.editableItems();
    if (!items.length) return;
    const snapshot: ProjectRecovery = {
      version: 1,
      projectId: deps.projectId(),
      revision: deps.revision(),
      schemaVersion: 2,
      name: deps.projectName(),
      items: items.map(serializeProjectItem),
      savedAt: Date.now(),
    };
    registry.set(recoveryValue.value, snapshot);
  };
  const clearRecoveryCommand = runtime.fn(
    (request: { id?: string; captured: typeof recoverySchema.Type; editorVersion: number }) =>
      initialized.pipe(
        Effect.tap(() =>
          Effect.sync(() => {
            if (
              isDisposed() ||
              request.editorVersion !== deps.editorVersion() ||
              registry.get(recoveryValue.value) !== request.captured
            )
              return;
            if (
              request.id &&
              (request.captured?.projectId !== request.id || recoveryDrafts.isPending())
            )
              return;
            registry.set(recoveryValue.value, null);
          }),
        ),
      ),
  );
  const releaseClearRecovery = registry.mount(clearRecoveryCommand);
  const clearRecovery = (id: string | undefined) =>
    registry.set(clearRecoveryCommand, {
      id,
      captured: registry.get(recoveryValue.value),
      editorVersion: deps.editorVersion(),
    });

  return {
    recovery,
    restoration,
    recent,
    captureRecovery,
    clearRecovery,
    dismissRecovery: () => clearRecovery(undefined),
    markRecovered: recoveryDrafts.markRecovered,
    remember,
    forget: () => registry.set(rememberedValue.value, null),
    startupProject: initialized.pipe(
      Effect.map(() =>
        registry.get(recoveryValue.value) ? null : registry.get(rememberedValue.value),
      ),
    ),
    dispose: () => {
      registry.set(rememberCommand, Atom.Interrupt);
      registry.set(clearRecoveryCommand, Atom.Interrupt);
      releaseRemember();
      releaseClearRecovery();
    },
  };
}
