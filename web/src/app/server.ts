import { createJobObservation } from "../features/queue/jobObservation";
import type * as EffectApiTypes from "../generated/effect-api";
import { useAtomValue } from "@effect/atom-solid";
import { Cause, Effect, Option, Schedule, type Context } from "effect";
import * as AsyncResult from "effect/reactivity/AsyncResult";
import * as Atom from "effect/reactivity/Atom";
import * as AtomRegistry from "effect/reactivity/AtomRegistry";
import * as AtomHttpApi from "effect/reactivity/AtomHttpApi";
import type * as KeyValueStore from "effect/persistence/KeyValueStore";
import { createMemo, type Accessor } from "solid-js";
import {
  ApiFailure,
  apiErrorStatus,
  apiErrorCode,
  createApiClient,
  createNativeHttpClientLayer,
  type ApiClient,
  type ClientConfiguration,
  type NativeMediaApiClient,
} from "../api";
import { VideoCutListApi } from "../generated/effect-api";
import {
  type FolderPage as GeneratedFolderPage,
  type LibraryStatus as GeneratedLibraryStatus,
  type Project,
  type ProjectPage,
  type ExportCapabilities,
} from "../generated/effect-api";
import {
  PANEL_PREFERENCES_KEY,
  defaultPanelPreferences,
  panelPreferencesSchema,
} from "./panelPreferences";
import { defaultWorkspacePanelState, type WorkspacePanelState } from "./panelState";
import {
  browserPreferencesKey,
  browserPreferencesSchema,
  defaultBrowserPreferences,
  decodeLegacyBrowserPreferences,
  legacyDestinationKey,
  legacyLoopSelectedSegmentKey,
  legacySettingsKey,
  legacyWaveformVisibleKey,
} from "../features/settings/model";
import {
  browserPersistenceLayer,
  createPersistencePolicy,
  type PersistedValue,
} from "./persistence";

type Media = EffectApiTypes.Media;
export type LibrarySearch = {
  q: string;
  extension: string;
  sort: "name" | "newest" | "duration" | "size";
};

export interface ServerState extends Readonly<ReturnType<typeof createJobObservation>> {
  readonly desktop: ClientConfiguration["desktop"];
  readonly preferenceDefaults: typeof defaultBrowserPreferences;
  readonly api: ApiClient & Pick<NativeMediaApiClient, "mediaRequest">;
  readonly registry: AtomRegistry.AtomRegistry;
  readonly runtime: Atom.AtomRuntime<KeyValueStore.KeyValueStore>;
  readonly persistence: ReturnType<typeof createPersistencePolicy>;
  readonly preferences: PersistedValue<typeof browserPreferencesSchema>;
  readonly panelPreferences: PersistedValue<typeof panelPreferencesSchema>;
  readonly workspacePanelState: Atom.Writable<WorkspacePanelState>;
  readonly generatedApi: ReturnType<typeof createGeneratedApi>;
  readonly media: (
    id: string,
    revision?: number,
  ) => Atom.Atom<AsyncResult.AsyncResult<Media, Error>>;
  readonly exportCapabilities: (
    id: string,
    revision: number,
  ) => Atom.Atom<AsyncResult.AsyncResult<ExportCapabilities, unknown>>;
  readonly mediaTree: (
    folderId: string | undefined,
    cursor: string | undefined,
    revision: number,
    search?: LibrarySearch,
  ) => Atom.Atom<AsyncResult.AsyncResult<GeneratedFolderPage, unknown>>;
  readonly mediaLibraryStatus: (
    revision: number,
  ) => Atom.Atom<AsyncResult.AsyncResult<GeneratedLibraryStatus, unknown>>;
  readonly project: (
    id: string,
    revision?: number,
  ) => Atom.Atom<AsyncResult.AsyncResult<Project, unknown>>;
  readonly projectPage: (query: {
    limit?: number;
    cursor?: string;
  }) => Atom.Atom<AsyncResult.AsyncResult<ProjectPage, unknown>>;
  readonly mediaRevision: Atom.Writable<number>;
  refreshMedia(): void;
}

function createGeneratedApi(configuration: ClientConfiguration) {
  const api = createApiClient(configuration);
  return AtomHttpApi.Service()("WorkspaceApi", {
    api: VideoCutListApi,
    httpClient: createNativeHttpClientLayer(configuration),
    baseUrl: api.url(""),
  });
}

export function createServerState(
  api: ApiClient & Pick<NativeMediaApiClient, "mediaRequest">,
  registry: AtomRegistry.AtomRegistry,
  configuration: ClientConfiguration,
) {
  const generatedApi = createGeneratedApi(configuration);

  const runtime = Atom.runtime(browserPersistenceLayer);
  const persistence = createPersistencePolicy(runtime, registry, configuration.desktop?.id);
  const preferenceDefaults =
    configuration.desktop?.server === ""
      ? {
          ...defaultBrowserPreferences,
          lastDestinationId: configuration.desktop.exports ? "server" : "subfolder",
        }
      : defaultBrowserPreferences;
  const preferences = persistence.value({
    key: browserPreferencesKey,
    schema: browserPreferencesSchema,
    defaultValue: preferenceDefaults,
    legacy: {
      restore: (store) =>
        Effect.gen(function* () {
          const settings = yield* store.get(legacySettingsKey);
          const waveform = yield* store.get(legacyWaveformVisibleKey);
          const loop = yield* store.get(legacyLoopSelectedSegmentKey);
          const destination = yield* store.get(legacyDestinationKey);
          return decodeLegacyBrowserPreferences(settings, waveform, loop, destination);
        }),
    },
  });
  const panelPreferences = persistence.value({
    key: PANEL_PREFERENCES_KEY,
    schema: panelPreferencesSchema,
    defaultValue: defaultPanelPreferences(),
  });
  const workspacePanelState = Atom.keepAlive(
    Atom.make<WorkspacePanelState>(defaultWorkspacePanelState),
  );
  const mediaRevision = Atom.keepAlive(Atom.make(0));
  const jobs = createJobObservation(api, registry, runtime);
  const project = (id: string, revision?: number) =>
    generatedApi.query("default", "getProject", {
      params: { projectId: id },
      query: revision ? { revision } : {},
    });
  const projectPage = (query: { limit?: number; cursor?: string }) =>
    generatedApi.query("default", "listProjects", { query });
  const mediaTree = Atom.family((key: string) => {
    const [folderId, cursor, revision, search] = JSON.parse(key) as [
      string | null,
      string | null,
      number,
      LibrarySearch | null,
    ];
    return generatedApi
      .query("default", "browseMediaTree", {
        query: {
          ...search,
          ...(folderId !== null ? { folderId } : {}),
          ...(cursor !== null ? { cursor } : {}),
        },
        reactivityKeys: [`media:${revision}`],
        timeToLive: "5 minutes",
      })
      .pipe(
        Atom.swr({ staleTime: 0, revalidateOnMount: true, revalidateOnFocus: true }),
      ) as Atom.Atom<AsyncResult.AsyncResult<GeneratedFolderPage, unknown>>;
  });
  const mediaLibraryStatus = Atom.family((revision: number) => {
    return generatedApi
      .query("default", "mediaLibraryStatus", {
        reactivityKeys: [`media:${revision}`],
        timeToLive: "5 minutes",
      })
      .pipe(
        Atom.swr({ staleTime: 0, revalidateOnMount: true, revalidateOnFocus: true }),
      ) as Atom.Atom<AsyncResult.AsyncResult<GeneratedLibraryStatus, unknown>>;
  });
  const metadata = Atom.family((key: string) => {
    const [id] = JSON.parse(key) as [string, number];
    return runtime
      .atom((get) => {
        get(mediaRevision);
        let attempt = 0;
        return Effect.suspend(() => {
          const query = generatedApi.query("default", "getMedia", {
            params: { mediaId: id },
            reactivityKeys: [`media-metadata:${id}:${attempt++}`],
            timeToLive: "0 seconds",
          });
          return Effect.acquireUseRelease(
            Effect.sync(() => registry.mount(query)),
            () => AtomRegistry.getResult(registry, query, { suspendOnWaiting: true }),
            (release) => Effect.sync(release),
          ) as Effect.Effect<Media, unknown>;
        }).pipe(
          Effect.catchCause((cause) => {
            if (Cause.hasInterrupts(cause)) return Effect.failCause(cause);
            const error = Cause.squash(cause);
            return Effect.fail(
              error instanceof Error
                ? error
                : new Error("Metadata request failed.", { cause: error }),
            );
          }),
          Effect.retry({
            times: 3,
            schedule: Schedule.exponential("1 second"),
            while: (error) => apiErrorCode(error) !== "not_found" && apiErrorStatus(error) !== 404,
          }),
          Effect.mapError((error) => {
            const status = error instanceof ApiFailure ? error.status : apiErrorStatus(error);
            return new Error(
              status ? `Metadata request failed (${status}).` : "Metadata request failed.",
              { cause: error },
            );
          }),
        );
      })
      .pipe(
        Atom.setIdleTTL("5 minutes"),
        Atom.swr({ staleTime: 0, revalidateOnMount: true, revalidateOnFocus: true }),
      );
  });
  const capabilities = Atom.family((key: string) => {
    const [id, revision] = JSON.parse(key) as [string, number];
    return generatedApi.query("default", "getExportCapabilities", {
      params: { mediaId: id },
      reactivityKeys: [`export-capabilities:${revision}`],
    }) as Atom.Atom<AsyncResult.AsyncResult<ExportCapabilities, unknown>>;
  });
  const exportCapabilities = (id: string, revision: number) =>
    capabilities(JSON.stringify([id, revision]));
  const media = (id: string, revision = registry.get(mediaRevision)) =>
    metadata(JSON.stringify([id, revision]));
  const libraryTree = (
    folderId: string | undefined,
    cursor: string | undefined,
    revision: number,
    search?: LibrarySearch,
  ) => mediaTree(JSON.stringify([folderId ?? null, cursor ?? null, revision, search]));
  return {
    api,
    registry,
    desktop: configuration.desktop,
    preferenceDefaults,
    runtime,
    persistence,
    preferences,
    panelPreferences,
    workspacePanelState,
    generatedApi,
    media,
    exportCapabilities,
    mediaTree: libraryTree,
    mediaLibraryStatus,
    project,
    projectPage,
    ...jobs,
    mediaRevision,
    refreshMedia() {
      registry.update(mediaRevision, (revision) => revision + 1);
    },
  };
}

export function serverResultError(
  result: AsyncResult.AsyncResult<unknown, unknown>,
): Error | undefined {
  if (!AsyncResult.isFailure(result)) return;
  const error = Cause.squash(result.cause);
  return error instanceof Error ? error : new Error("Request could not be completed.");
}

export function useServerAtom<A, E = Error>(
  atom: Accessor<Atom.Atom<AsyncResult.AsyncResult<A, E>>>,
) {
  const result = useAtomValue(atom);
  const value = createMemo(() => Option.getOrUndefined(AsyncResult.value(result())));
  const error = createMemo(() => serverResultError(result()));
  return { result, value, error, waiting: () => result().waiting };
}

export function readServerAtom<A, E>(
  server: Pick<ServerState, "registry">,
  atom: Atom.Atom<AsyncResult.AsyncResult<A, E>>,
): Effect.Effect<A, E> {
  return Effect.acquireUseRelease(
    Effect.sync(() => server.registry.mount(atom)),
    () => AtomRegistry.getResult(server.registry, atom, { suspendOnWaiting: true }),
    (release) => Effect.sync(release),
  );
}

export function runGeneratedRequest<A, E>(
  server: ServerState,
  request: Effect.Effect<A, E, Context.Service.Identifier<ServerState["generatedApi"]>>,
): Effect.Effect<A, E> {
  return Effect.acquireUseRelease(
    Effect.sync(() => server.registry.mount(server.generatedApi.runtime)),
    () =>
      readServerAtom(server, server.generatedApi.runtime).pipe(
        Effect.flatMap((services) => request.pipe(Effect.provideContext(services))),
      ),
    (release) => Effect.sync(release),
  );
}

export function runServerMutation<Arg, A, E>(
  registry: AtomRegistry.AtomRegistry,
  atom: Atom.AtomResultFn<Arg, A, E>,
  argument: Arg,
): Effect.Effect<A, E> {
  return Effect.acquireUseRelease(
    Effect.sync(() => registry.mount(atom)),
    () => {
      registry.set(atom, argument);
      return AtomRegistry.getResult(registry, atom, { suspendOnWaiting: true });
    },
    (release) =>
      Effect.sync(() => {
        registry.set(atom, Atom.Reset);
        release();
      }),
  );
}
