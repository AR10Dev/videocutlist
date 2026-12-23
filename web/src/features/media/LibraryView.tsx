import type { LibrarySearch } from "../../app/server";
import { useAtomValue } from "@effect/atom-solid";
import type * as EffectApiTypes from "../../generated/effect-api";
import { For, Show, createMemo, createSignal, onSettled } from "solid-js";
import {
  ChevronDown,
  ChevronRight,
  Film,
  Folder,
  FolderOpen,
  LoaderCircle,
  RefreshCw,
  Search,
} from "@lucide/solid";
import { Option } from "effect";
import * as Atom from "effect/reactivity/Atom";
import * as AsyncResult from "effect/reactivity/AsyncResult";
import type { ServerState } from "../../app/server";
import { createApiClient, resolveBrowserConfiguration, type ApiClient } from "../../api";
import { useWorkspace } from "../../app/WorkspaceContext";
import { LoadMoreButton } from "../../components/LoadMoreButton";
import { formatLibraryDuration, mediaSummary } from "./model";
import { libraryThumbnail } from "./thumbnail";

type Media = EffectApiTypes.Media;

function MediaThumbnail(props: { item: Media; api: ApiClient; server: ServerState }) {
  const [visible, setVisible] = createSignal(false);
  let thumbnail!: HTMLSpanElement;
  onSettled(() => {
    const observer = new IntersectionObserver((entries) => {
      if (!entries.some((entry) => entry.isIntersecting)) return;
      setVisible(true);
      observer.disconnect();
    });
    observer.observe(thumbnail);
    return () => observer.disconnect();
  });
  const empty = Atom.make(AsyncResult.initial<string, Error>());
  const resource = createMemo(() =>
    visible() ? libraryThumbnail(props.server, props.api, props.item) : empty,
  );
  const result = useAtomValue(resource);
  const source = () =>
    result().waiting ? undefined : Option.getOrUndefined(AsyncResult.value(result()));
  return (
    <span ref={(element) => (thumbnail = element)} class="media-thumbnail" aria-hidden="true">
      <Show when={source()} fallback={<Film size={18} />}>
        <img src={source()} alt="" loading="lazy" />
      </Show>
    </span>
  );
}

type Browser = {
  api: ApiClient;
  onChoose: (item: Media) => void;
  projectIds: () => ReadonlySet<string>;
};

function MediaItems(props: {
  items: readonly Media[];
  listRef: (element: HTMLUListElement) => void;
  browser: Browser;
}) {
  const workspace = useWorkspace();
  return (
    <ul
      ref={(element) => props.listRef(element)}
      class="media-list"
      aria-label="Media list"
      tabindex={-1}
    >
      <For each={props.items}>
        {(item) => (
          <li>
            <button
              class="btn btn-ghost btn-sm justify-start"
              aria-pressed={workspace.selected()?.id === item.id ? "true" : "false"}
              title={`${item.name} · ${mediaSummary(item)}`}
              onClick={() => props.browser.onChoose(item)}
            >
              <MediaThumbnail item={item} api={props.browser.api} server={workspace.server} />
              <span class="media-file-copy">
                <span class="sr-only">Select </span>
                <strong>{item.name}</strong>
                <span>
                  {formatLibraryDuration(item.durationMs)}
                  <Show when={props.browser.projectIds().has(item.id)}>
                    <span class="ml-1 font-semibold text-primary">In project</span>
                  </Show>
                </span>
                <small>{mediaSummary(item)}</small>
              </span>
            </button>
          </li>
        )}
      </For>
    </ul>
  );
}

function FolderBranch(props: {
  folder: EffectApiTypes.FolderPage["folders"][number];
  browser: Browser;
}) {
  const [open, setOpen] = createSignal(false);
  return (
    <li>
      <button
        class="folder btn btn-ghost btn-sm"
        aria-expanded={open() ? "true" : "false"}
        onClick={() => setOpen(!open())}
      >
        <Show when={open()} fallback={<ChevronRight size={15} aria-hidden="true" />}>
          <ChevronDown size={15} aria-hidden="true" />
        </Show>
        <Folder size={16} aria-hidden="true" />
        <span>{props.folder.label}</span>
      </button>
      <Show when={open()}>
        <FolderContents folderId={props.folder.id} browser={props.browser} />
      </Show>
    </li>
  );
}

function FolderContents(props: { folderId?: string; search?: LibrarySearch; browser: Browser }) {
  const { server } = useWorkspace();
  const revision = useAtomValue(() => server.mediaRevision);
  const [pagination, setPagination] = createSignal({
    revision: revision(),
    cursors: [] as string[],
  });
  const resources = createMemo(() =>
    [undefined, ...(pagination().revision === revision() ? pagination().cursors : [])].map(
      (cursor) => server.mediaTree(props.folderId, cursor, revision(), props.search),
    ),
  );
  const pages = useAtomValue(
    createMemo(() => {
      const current = resources();
      return Atom.make((get) => current.map((resource) => get(resource)));
    }),
  );
  const values = () => pages().flatMap((page) => Option.toArray(AsyncResult.value(page)));
  const failed = () => pages().some(AsyncResult.isFailure);
  const waiting = () => pages().some((page) => page.waiting);
  const nextCursor = () => values().at(-1)?.nextCursor;
  let mediaList!: HTMLUListElement;
  return (
    <div class="folder-contents">
      <ul class="folder-list" aria-label="Subfolders">
        <For each={values()[0]?.folders ?? []}>
          {(folder) => <FolderBranch folder={folder} browser={props.browser} />}
        </For>
      </ul>
      <MediaItems
        listRef={(element) => (mediaList = element)}
        items={values().flatMap((page) => page.items)}
        browser={props.browser}
      />
      <Show when={props.search && !waiting() && !failed() && !values()[0]?.items.length}>
        <p class="my-2 text-sm" role="status">
          No matching files.
        </p>
      </Show>
      <Show when={waiting()}>
        <p role="status">Loading media…</p>
      </Show>
      <Show when={failed()}>
        <p role="alert">Media could not be loaded. Try again.</p>
        <button
          class="btn btn-ghost btn-sm"
          onClick={() => resources().forEach((resource) => server.registry.refresh(resource))}
        >
          Retry
        </button>
      </Show>
      <LoadMoreButton
        label="Load more"
        cursor={nextCursor()}
        waiting={waiting()}
        unavailable={failed()}
        list={() => mediaList}
        onLoad={(cursor) =>
          setPagination({
            revision: revision(),
            cursors: [
              ...(pagination().revision === revision() ? pagination().cursors : []),
              cursor,
            ],
          })
        }
      />
    </div>
  );
}

export function LibraryView(props: { onChoose: (item: Media) => void }) {
  const [filter, setFilter] = createSignal("");
  const [rootOpen, setRootOpen] = createSignal(true);
  const workspace = useWorkspace();
  const { library, visibleMedia, selected, status, refreshMedia } = workspace;
  const state = useAtomValue(() => library.view);
  const { loadMore } = library;
  let rootMediaList!: HTMLUListElement;
  const [sort, setSort] = createSignal<LibrarySearch["sort"] | "">("");
  const [extension, setExtension] = createSignal("");
  const query = createMemo(() =>
    filter().trim() || sort() || extension()
      ? { q: filter().trim(), extension: extension(), sort: sort() || ("name" as const) }
      : undefined,
  );
  const projectIds = createMemo(
    () => new Set(workspace.projectItems().map((item) => item.media.id)),
  );
  const browser: Browser = {
    api: createApiClient(resolveBrowserConfiguration()),
    onChoose: (item) => props.onChoose(item),
    projectIds,
  };
  return (
    <section class="media-panel" aria-label="Media library">
      <div class="panel-heading">
        <h2>Media library</h2>
        <button
          class="icon-button btn btn-ghost btn-square btn-sm"
          title="Refresh media library"
          onClick={() => void refreshMedia()}
          disabled={state().refreshing || state().scanActive}
          aria-label="Refresh media"
        >
          <Show
            when={state().refreshing || state().scanActive}
            fallback={<RefreshCw size={16} aria-hidden="true" />}
          >
            <LoaderCircle class="spin" size={16} aria-hidden="true" />
          </Show>
        </button>
      </div>
      <Show
        when={
          status().startsWith("Media refresh") ||
          status() === "You are not allowed to refresh media."
        }
      >
        <p role="status">{status()}</p>
      </Show>
      <Show when={state().libraryError || state().scanError}>
        <p role="alert">{state().libraryError || state().scanError}</p>
      </Show>
      <Show
        when={
          state().scanActive ||
          state().importJob?.state === "failed" ||
          Boolean(state().importJob?.errorCode) ||
          Boolean(state().importJob?.validationErrors?.length)
        }
      >
        <Show when={state().scanActive}>
          <div class="library-scan-state" aria-label="Library scan" role="status">
            <LoaderCircle class="spin" size={16} aria-hidden="true" />
            <span>Indexing media…</span>
            <small>
              {state().importJob?.indexed ?? 0} indexed ·{" "}
              {Math.round((state().importJob?.progress ?? 0) * 100)}%
            </small>
            <button
              class="btn btn-ghost btn-xs"
              disabled={state().observationWaiting || state().cancellingImport}
              onClick={() => void library.cancelImport()}
            >
              Cancel
            </button>
          </div>
        </Show>
        <Show when={state().importJob?.state === "failed" || state().importJob?.errorCode}>
          <div
            class="alert alert-error flex flex-wrap items-center justify-between gap-2 [&>span]:min-w-0 [&>span]:wrap-anywhere"
            role="alert"
          >
            <span>
              Media indexing failed
              {state().importJob?.errorCode ? ` (${state().importJob!.errorCode})` : ""}. Refresh to
              try again.
            </span>
            <button
              class="btn btn-ghost btn-xs"
              type="button"
              disabled={state().refreshing || state().scanActive}
              onClick={() => void refreshMedia()}
            >
              Retry
            </button>
          </div>
        </Show>
        <For each={state().importJob?.validationErrors ?? []}>
          {(message) => (
            <p class="field-error" role="alert">
              {message}
            </p>
          )}
        </For>
      </Show>
      <Show when={state().scanWarning}>
        <p class="text-sm" role="status">
          {state().scanWarning}
        </p>
      </Show>
      <Show when={!selected() && visibleMedia().length === 0 && !state().libraryError}>
        <div class="library-setup" role="region" aria-label="Media library status">
          <p role="status">{state().libraryMessage}</p>
        </div>
      </Show>
      <label class="input input-sm w-full">
        <Search size={15} aria-hidden="true" />
        <input
          type="search"
          aria-label="Search library"
          placeholder="Search all folders"
          maxlength={255}
          value={filter()}
          onInput={(event) => {
            setRootOpen(true);
            setFilter(event.currentTarget.value);
          }}
        />
      </label>
      <div class="mt-1 flex gap-1">
        <select
          class="select select-sm min-w-0 flex-1"
          aria-label="Sort library"
          value={sort()}
          onChange={(event) => {
            const value = event.currentTarget.value;
            if (
              value === "" ||
              value === "name" ||
              value === "newest" ||
              value === "duration" ||
              value === "size"
            )
              setSort(value);
            setRootOpen(true);
          }}
        >
          <option value="">Folders</option>
          <option value="name">Name A–Z</option>
          <option value="newest">Newest</option>
          <option value="duration">Longest</option>
          <option value="size">Largest</option>
        </select>
        <select
          class="select select-sm w-24"
          aria-label="File type"
          value={extension()}
          onChange={(event) => {
            setExtension(event.currentTarget.value);
            setRootOpen(true);
          }}
        >
          <option value="">All types</option>
          <For
            each={["avi", "m2ts", "m4v", "mkv", "mov", "mp4", "mpeg", "mpg", "mts", "ts", "webm"]}
          >
            {(type) => <option value={type}>{type.toUpperCase()}</option>}
          </For>
        </select>
      </div>
      <button
        class="folder btn btn-ghost btn-sm mt-1"
        aria-expanded={rootOpen() ? "true" : "false"}
        aria-controls="all-media-contents"
        onClick={() => setRootOpen((open) => !open)}
      >
        <Show when={rootOpen()} fallback={<ChevronRight size={15} aria-hidden="true" />}>
          <ChevronDown size={15} aria-hidden="true" />
        </Show>
        <FolderOpen size={16} aria-hidden="true" />
        <span>{query() ? "Results" : "All media"}</span>
      </button>
      <Show when={rootOpen()}>
        <nav id="all-media-contents" class="file-tree" aria-label="Media folders">
          <Show when={query()} keyed>
            {(search) => <FolderContents search={search} browser={browser} />}
          </Show>
          <div hidden={Boolean(query())}>
            <Show when={state().folders.length}>
              <ul class="folder-list" aria-label="Virtual folders">
                <For each={state().folders}>
                  {(folder) => <FolderBranch folder={folder} browser={browser} />}
                </For>
              </ul>
            </Show>
            <MediaItems
              listRef={(element) => (rootMediaList = element)}
              items={visibleMedia()}
              browser={browser}
            />
          </div>
        </nav>
        <LoadMoreButton
          label="Load more"
          cursor={query() ? undefined : state().nextCursor}
          waiting={state().loadingMore}
          list={() => rootMediaList}
          onLoad={loadMore}
        />
      </Show>
      <footer class="library-totals">
        <Film size={14} aria-hidden="true" />
        {projectIds().size} {projectIds().size === 1 ? "file" : "files"} in project
      </footer>
    </section>
  );
}
