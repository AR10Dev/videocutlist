import { createEffect, createSignal, For, Show } from "solid-js";
import {
  Archive,
  CircleAlert,
  Download,
  FolderOpen,
  LoaderCircle,
  RefreshCw,
  SlidersHorizontal,
} from "@lucide/solid";
import { maxFilenameTemplateLength } from "../settings/model";
import { useWorkspace } from "../../app/WorkspaceContext";
import { desktopBridge } from "../../desktop";
import { createExportPlan } from "./plan";
import { Notice } from "../../components/Notice";
import type { ExportContainer } from "../projects/model";

type Track = {
  index: number;
  type: string;
  codec: string;
  language?: string;
  disposition?: string[];
};

const trackTypeLabel = (type: string) =>
  type === "video" ? "Video" : type === "audio" ? "Audio" : "Subtitle";

const trackLabel = (track: Track) => `${trackTypeLabel(track.type)}: ${track.codec}`;

const trackDetails = (track: Track) => {
  const details = [track.language, ...(track.disposition ?? [])].filter(Boolean);
  return details.join(" · ");
};

type ExportViewProps = {
  onViewJob: (batchId: string) => void;
};

export function ExportView(props: ExportViewProps) {
  const workspace = useWorkspace();
  const { projectItems } = workspace;
  const { tracks } = workspace.editor;
  const {
    selectedExportItems,
    chooseExportItems,
    exportScope,
    chooseExportScope,
    exportItemIDs,
    exportStatus,
    exportPending,
    exportMode,
    exportSelection,
    cutStrategy,
    hybridSmartCutSupported,
    exportContainer,
    streamIndexes,
    destinationId,
    filenameTemplate,
    preflightError,
    retryPreflight,
    destinationsLoading,
    destinationsError,
    retryDestinations,
    exportJobLoading,
    exportProject,
    cancelExport,
  } = workspace.export;
  const exportFeature = workspace.export;

  const {
    summary,
    expectedOutputs,
    plannedContainerLabel,
    exportDestinationLabel,
    availableDestinations,
    itemDestinationId,
    automaticTracks,
    hiddenStreamIndexes,
    preflightFindings,
    exportActive,
    planBlocker,
    planReady,
  } = createExportPlan(workspace);
  const local = workspace.server.desktop?.server === "";
  const missing = workspace.server.desktop?.tools?.missing ?? [];
  const encodeUnavailable = missing.includes("libx264") || missing.includes("aac");
  const [presetName, setPresetName] = createSignal("");
  const selectedContainer = () => {
    if (exportScope() === "active") return exportContainer();
    const types = new Set(
      projectItems()
        .filter((item) => exportItemIDs().includes(item.id))
        .map((item) => item.exportOptions.container ?? "mkv"),
    );
    return types.size === 1 ? [...types][0] : "";
  };
  const [folderDraft, setFolderDraft] = createSignal<string>();
  const [folderError, setFolderError] = createSignal("");
  const [choosingFolder, setChoosingFolder] = createSignal(false);
  const subfolder = () =>
    destinationId() === "subfolder"
      ? "Exports"
      : exportFeature.locations().find((item) => item.id === destinationId())?.subfolder;
  const folderChanged = () =>
    !!subfolder() && folderDraft() !== undefined && folderDraft() !== subfolder();
  createEffect(
    () => [workspace.selected()?.id, destinationId()],
    ([media, destination], previous) => {
      if (previous && media === previous[0] && destination === previous[1]) return;
      setFolderDraft(undefined);
      setFolderError("");
    },
  );
  function chooseLocation(name: string) {
    if (choosingFolder()) return;
    setFolderError("");
    if (name === "Exports") {
      exportFeature.setDestination("subfolder");
      return;
    }
    setChoosingFolder(true);
    exportFeature
      .addLocation(name)
      .finally(() => setChoosingFolder(false))
      .catch((error: unknown) =>
        setFolderError(
          typeof error === "string"
            ? error
            : "Could not select that folder. Check the name and write access.",
        ),
      );
  }
  const submissionUnavailable = () =>
    !planReady() || exportPending() || exportActive() || folderChanged() || choosingFolder();
  const viewableBatch = () => {
    const id = exportFeature.batchId();
    return id && exportFeature.batches().some((batch) => batch.batchId === id) ? id : undefined;
  };
  const setTrack = (track: Track, checked: boolean) => {
    const all = streamIndexes().length ? streamIndexes() : tracks().map((item) => item.index);
    exportFeature.setStreams(
      checked ? [...new Set([...all, track.index])] : all.filter((index) => index !== track.index),
    );
  };

  return (
    <section class="export-panel" aria-labelledby="export-heading">
      <header class="task-heading">
        <h2 id="export-heading">Export</h2>
        <Show when={workspace.selected() && exportItemIDs().length}>
          <span class="text-right text-sm">
            {expectedOutputs()} {expectedOutputs() === 1 ? "clip" : "clips"} ·{" "}
            {plannedContainerLabel()} · {exportDestinationLabel()}
          </span>
        </Show>
      </header>

      <Show when={workspace.selected()} fallback={<EmptyExportState />}>
        <Show when={destinationsError()}>
          {(message) => (
            <Notice variant="error">
              <CircleAlert size={16} aria-hidden="true" />
              <span>{message()}</span>
              <button class="btn btn-ghost btn-xs" type="button" onClick={retryDestinations}>
                <RefreshCw size={14} aria-hidden="true" /> Retry
              </button>
            </Notice>
          )}
        </Show>
        <Show when={preflightError()}>
          {(message) => (
            <Notice variant="error">
              <CircleAlert size={16} aria-hidden="true" /> <span>{message()}</span>
              <button class="btn btn-ghost btn-xs" type="button" onClick={retryPreflight}>
                <RefreshCw size={14} aria-hidden="true" /> Retry export checks
              </button>
            </Notice>
          )}
        </Show>

        <Show when={projectItems().length > 1}>
          <fieldset class="export-items" aria-label="Export scope">
            <legend>Export</legend>
            <div class="export-scope-modes" role="radiogroup" aria-label="Export scope mode">
              <label>
                <input
                  class="radio radio-sm"
                  type="radio"
                  name="export-scope-mode"
                  value="active"
                  checked={exportScope() === "active"}
                  onChange={() => chooseExportScope("active")}
                />
                <span>This video</span>
              </label>
              <label>
                <input
                  class="radio radio-sm"
                  type="radio"
                  name="export-scope-mode"
                  value="selected"
                  checked={exportScope() === "selected"}
                  onChange={() => chooseExportScope("selected")}
                />
                <span>Selected videos</span>
              </label>
            </div>
            <Show when={exportScope() === "selected"} fallback={null}>
              <ul class="list export-item-checklist" aria-label="Project items to export">
                <For each={projectItems()}>
                  {(item, index) => (
                    <li class="list-row export-item-row">
                      <label class="export-item-choice">
                        <input
                          class="checkbox checkbox-sm"
                          type="checkbox"
                          checked={selectedExportItems().includes(item.id)}
                          onChange={(event) =>
                            chooseExportItems((ids) =>
                              event.currentTarget.checked
                                ? [...new Set([...ids, item.id])]
                                : ids.filter((id) => id !== item.id),
                            )
                          }
                        />
                        <span>
                          <strong>{item.media.name}</strong>
                          <small>
                            {item.timeline.present.segments.length} cut
                            {item.timeline.present.segments.length === 1 ? "" : "s"}
                          </small>
                        </span>
                      </label>
                      <label class="export-item-destination">
                        <span>Destination</span>
                        <select
                          class="select select-sm w-full min-w-0"
                          aria-label={`Destination for ${item.media.name} clip ${index() + 1}`}
                          value={itemDestinationId(item.id)}
                          onChange={(event) =>
                            exportFeature.setItemDestination(item.id, event.currentTarget.value)
                          }
                        >
                          <Show
                            when={
                              !availableDestinations().some(
                                (d) => d.id === itemDestinationId(item.id),
                              )
                            }
                          >
                            <option value={itemDestinationId(item.id)} disabled>
                              Unavailable
                            </option>
                          </Show>
                          <For each={availableDestinations()}>
                            {(destination) => (
                              <option value={destination.id}>{destination.label}</option>
                            )}
                          </For>
                        </select>
                      </label>
                    </li>
                  )}
                </For>
              </ul>
              <div class="controls">
                <button
                  class="btn btn-ghost btn-xs"
                  type="button"
                  onClick={() => chooseExportItems(projectItems().map((item) => item.id))}
                >
                  Select all
                </button>
                <button
                  class="btn btn-ghost btn-xs"
                  type="button"
                  onClick={() => chooseExportItems([])}
                >
                  Select none
                </button>
              </div>
            </Show>
          </fieldset>
        </Show>

        <Show when={exportScope() === "selected"}>
          <p class="export-muted-note">
            Container applies to checked videos. Other settings and presets edit{" "}
            {workspace.selected()?.name}.
          </p>
        </Show>
        <div class="option-fields">
          <label>
            Output container
            <select
              class="select select-sm w-full min-w-0"
              aria-label="Output container"
              disabled={!exportItemIDs().length}
              value={selectedContainer()}
              onChange={(event) =>
                exportFeature.setContainer(event.currentTarget.value as ExportContainer)
              }
            >
              <Show when={!selectedContainer()}>
                <option value="" disabled>
                  {exportItemIDs().length ? "Mixed" : "Select videos"}
                </option>
              </Show>
              <option value="mkv">MKV (default)</option>
              <option value="mp4">MP4</option>
              <option value="mov">MOV</option>
            </select>
          </label>
          <label>
            Processing
            <select
              class="select select-sm w-full min-w-0"
              aria-label="Processing"
              value={cutStrategy()}
              onChange={(event) =>
                exportFeature.setStrategy(
                  event.currentTarget.value as Parameters<typeof exportFeature.setStrategy>[0],
                )
              }
            >
              <option
                value="stream_copy_preferred"
                title="Fastest; non-keyframe cuts are not frame-exact."
              >
                Fast copy
              </option>
              <option
                disabled={encodeUnavailable}
                value="precise_reencode"
                title="Re-encodes for precise cut boundaries."
              >
                Precise encode
              </option>
              <option
                value="hybrid_smart_cut"
                title="Precise boundaries for compatible H.264 MKV sources."
                disabled={encodeUnavailable || hybridSmartCutSupported() === false}
              >
                Hybrid smart cut
                {hybridSmartCutSupported() === false ? " (unavailable)" : ""}
              </option>
            </select>
          </label>
        </div>
        <Show when={encodeUnavailable}>
          <p>Precise and hybrid cuts need libx264 and AAC. Check Settings → Media tools.</p>
        </Show>
        <div class="export-destination-field">
          <label class="grid min-w-0 gap-1">
            {exportScope() === "selected" && projectItems().length > 1
              ? `Destination for ${workspace.selected()?.name}`
              : "Destination"}
            <Show when={availableDestinations().length > 0}>
              <select
                class="select select-sm w-full min-w-0"
                aria-label="Destination"
                disabled={destinationsLoading() || choosingFolder()}
                value={destinationId()}
                onChange={(event) => exportFeature.setDestination(event.currentTarget.value)}
              >
                <Show when={!availableDestinations().some((d) => d.id === destinationId())}>
                  <option value={destinationId()} disabled>
                    Unavailable — choose a destination
                  </option>
                </Show>
                <For each={availableDestinations()}>
                  {(destination) => <option value={destination.id}>{destination.label}</option>}
                </For>
              </select>
            </Show>
          </label>
          <Show when={local}>
            <Show when={subfolder()}>
              <form
                class="flex items-end gap-2"
                onSubmit={(event) => {
                  event.preventDefault();
                  const draft = folderDraft();
                  if (folderChanged() && draft?.trim()) chooseLocation(draft);
                }}
              >
                <label class="grid min-w-0 flex-1 gap-1">
                  Folder name
                  <input
                    class="input input-sm w-full"
                    disabled={choosingFolder()}
                    maxlength={128}
                    value={folderDraft() ?? subfolder()}
                    onInput={(event) => {
                      setFolderDraft(event.currentTarget.value);
                      setFolderError("");
                    }}
                  />
                </label>
                <button
                  class="btn btn-sm"
                  type="submit"
                  disabled={!folderChanged() || !folderDraft()?.trim() || choosingFolder()}
                >
                  Apply
                </button>
              </form>
              <Show when={folderChanged()}>
                <p>Apply a single folder name to use it beside each source.</p>
              </Show>
            </Show>
            <button
              type="button"
              class="btn btn-sm"
              disabled={choosingFolder() || destinationsLoading()}
              onClick={() => chooseLocation("")}
            >
              <FolderOpen size={16} aria-hidden="true" /> Browse for a custom folder
            </button>
            <Show when={folderError()}>
              <Notice variant="error">{folderError()}</Notice>
            </Show>
            <label class="text-sm">
              <input
                class="checkbox checkbox-sm"
                type="checkbox"
                checked={exportFeature.rememberDestination()}
                onChange={(event) =>
                  exportFeature.setRememberDestination(event.currentTarget.checked)
                }
              />
              Remember this choice for new videos
            </label>
            <Show when={summary().some((item) => item.outputs > 0)}>
              <div class="grid min-w-0 gap-1 rounded-field bg-base-200 p-2 text-xs">
                <strong>Output preview</strong>
                <ul class="grid max-h-28 gap-1 overflow-auto" aria-label="Output preview">
                  <For each={summary()} keyed={(item) => item.id}>
                    {(item) => (
                      <Show when={item().filenamePreviews[0]}>
                        {(filename) => (
                          <li>
                            <OutputPreview
                              mediaId={item().mediaId}
                              destination={itemDestinationId(item().id)}
                              filename={filename()}
                            />
                          </li>
                        )}
                      </Show>
                    )}
                  </For>
                </ul>
                <span class="export-muted-note">
                  First clip per video. Each filename gets a unique suffix.
                </span>
              </div>
            </Show>
          </Show>
        </div>

        <details>
          <summary class="cursor-pointer text-sm">Export presets</summary>
          <p class="export-muted-note">
            Save processing, container, arrangement, cut selection and naming for reuse. Tracks and
            folders stay unchanged.
          </p>
          <For each={exportFeature.presets()}>
            {(preset) => (
              <div class="flex items-center gap-1">
                <button
                  type="button"
                  class="btn btn-sm grow truncate"
                  onClick={() => exportFeature.applyPreset(preset.name)}
                >
                  Apply {preset.name}
                </button>
                <button
                  type="button"
                  class="btn btn-sm btn-ghost"
                  aria-label={`Remove preset ${preset.name}`}
                  onClick={() => exportFeature.removePreset(preset.name)}
                >
                  Remove
                </button>
              </div>
            )}
          </For>
          <form
            class="flex gap-1"
            onSubmit={(event) => {
              event.preventDefault();
              exportFeature.savePreset(presetName().trim());
              setPresetName("");
            }}
          >
            <input
              aria-label="Preset name"
              placeholder="Preset name"
              class="input input-sm min-w-0"
              maxlength={50}
              value={presetName()}
              onInput={(e) => setPresetName(e.currentTarget.value)}
            />
            <button
              class="btn btn-sm"
              disabled={
                !presetName().trim() ||
                exportFeature.presets().some((p) => p.name === presetName().trim())
              }
            >
              Save preset
            </button>
          </form>
        </details>
        <details class="export-options">
          <summary>
            <SlidersHorizontal size={15} aria-hidden="true" /> Export options
          </summary>
          <div class="option-fields">
            <label>
              Output arrangement
              <select
                class="select select-sm w-full min-w-0"
                aria-label="Output arrangement"
                value={exportMode()}
                onChange={(event) =>
                  exportFeature.setMode(event.currentTarget.value as "merge" | "separate")
                }
              >
                <option value="merge">One file per video</option>
                <option value="separate">One file per cut</option>
              </select>
            </label>

            <label>
              What to export
              <select
                class="select select-sm w-full min-w-0"
                aria-label="What to export"
                value={exportSelection()}
                onChange={(event) =>
                  exportFeature.setSelection(event.currentTarget.value as "segments" | "gaps")
                }
              >
                <option value="segments">Included cuts</option>
                <option value="gaps">Gaps between cuts</option>
              </select>
            </label>
            <Show when={exportSelection() === "gaps"}>
              <p class="control-help">Without cuts, this exports the entire video.</p>
            </Show>

            <details class="export-track-fieldset">
              <summary>Tracks ({automaticTracks() ? "auto" : "custom"})</summary>
              <Show when={!automaticTracks()}>
                <button
                  class="btn btn-ghost btn-xs"
                  type="button"
                  onClick={() => exportFeature.setStreams([])}
                >
                  Use automatic tracks
                </button>
              </Show>
              <Show
                when={tracks().length > 0}
                fallback={
                  <p class="export-muted-note">
                    No supported stream metadata is available for this media item.
                  </p>
                }
              >
                <div class="export-track-list">
                  <For each={tracks()}>
                    {(track) => {
                      const checked = () =>
                        automaticTracks() || streamIndexes().includes(track.index);
                      return (
                        <label class="stream-row">
                          <input
                            class="checkbox checkbox-sm"
                            type="checkbox"
                            aria-label={trackLabel(track)}
                            checked={checked()}
                            disabled={
                              checked() && (streamIndexes().length || tracks().length) === 1
                            }
                            onChange={(event) => setTrack(track, event.currentTarget.checked)}
                          />
                          <span>
                            <strong>{trackLabel(track)}</strong>
                            <small>{trackDetails(track)}</small>
                          </span>
                        </label>
                      );
                    }}
                  </For>
                </div>
              </Show>
              <Show when={hiddenStreamIndexes().length > 0}>
                <Notice variant="warning">
                  <CircleAlert size={15} aria-hidden="true" />
                  <span>
                    Saved stream selection includes unavailable stream
                    {hiddenStreamIndexes().length === 1 ? "" : "s"}{" "}
                    {hiddenStreamIndexes().join(", ")}. Server preflight will block this export
                    until the selection is corrected.
                  </span>
                </Notice>
              </Show>
            </details>

            <details class="export-naming-details">
              <summary>Advanced naming</summary>
              <div class="export-filename-preview">
                <div class="export-subheading">
                  <strong>Filename preview</strong>
                  <code>{filenameTemplate() || "{source}-{segment}.{ext}"}</code>
                </div>
                <Show when={summary().some((item) => item.filenamePreviews.length > 0)}>
                  <ul aria-label="Filename previews">
                    <For each={summary()} keyed={(item) => item.id}>
                      {(item) => (
                        <For each={item().filenamePreviews}>
                          {(filename) => (
                            <li>
                              <code>{filename}</code>
                            </li>
                          )}
                        </For>
                      )}
                    </For>
                  </ul>
                </Show>
              </div>

              <label>
                Filename template
                <input
                  class="input input-sm w-full min-w-0"
                  maxlength={maxFilenameTemplateLength}
                  value={filenameTemplate()}
                  onInput={(event) => {
                    if (!exportFeature.setTemplate(event.currentTarget.value))
                      event.currentTarget.value = filenameTemplate();
                  }}
                />
              </label>
              <p class="control-help">
                Tokens: <code>{"{source}"}</code>, <code>{"{date}"}</code>, <code>{"{time}"}</code>,{" "}
                <code>{"{segment}"}</code>, <code>{"{mode}"}</code>, <code>{"{ext}"}</code>. The
                server rejects unknown or malformed tokens.
              </p>
            </details>
          </div>
        </details>

        <For each={preflightFindings()}>
          {(finding) => (
            <Notice variant={finding.severity === "blocked" ? "error" : "warning"}>
              {finding.message}
            </Notice>
          )}
        </For>
        <div class="export-submit-row">
          <Show
            when={
              !destinationsError() &&
              !exportPending() &&
              planBlocker() &&
              !preflightFindings().some((finding) => finding.message === planBlocker())
            }
          >
            <p role="status">{planBlocker()}</p>
          </Show>
          <div class="controls">
            <button
              class="btn btn-primary aria-disabled:cursor-not-allowed aria-disabled:opacity-50"
              type="button"
              aria-disabled={submissionUnavailable() ? "true" : undefined}
              onClick={() => {
                if (!submissionUnavailable()) void exportProject();
              }}
            >
              <Download size={16} aria-hidden="true" /> Create clips
            </button>
            <Show when={exportActive()}>
              <button class="btn btn-ghost" type="button" onClick={() => void cancelExport()}>
                Cancel export
              </button>
            </Show>
          </div>
        </div>

        <div
          class={
            exportStatus()
              ? "alert alert-info alert-soft flex flex-wrap items-center gap-2 p-2 text-sm"
              : "contents"
          }
        >
          <Show when={exportStatus() && (exportPending() || exportActive() || exportJobLoading())}>
            <LoaderCircle class="spin shrink-0" size={17} aria-hidden="true" />
          </Show>
          <p
            class={exportStatus() ? "min-w-0 wrap-anywhere" : "sr-only"}
            role="status"
            aria-label="Export status"
          >
            {exportStatus()}
          </p>
          <Show when={viewableBatch() && exportStatus() && !exportPending()}>
            <button
              class="btn btn-ghost btn-sm"
              type="button"
              onClick={() => {
                const id = viewableBatch();
                if (id) props.onViewJob(id);
              }}
            >
              View job
            </button>
          </Show>
        </div>
      </Show>
    </section>
  );
}

function OutputPreview(props: { mediaId: string; destination: string; filename: string }) {
  const workspace = useWorkspace();
  const desktop = workspace.server.desktop;
  const [source, setSource] = createSignal("");
  createEffect(
    () => props.mediaId,
    (id) => {
      let current = true;
      setSource("");
      if (desktop?.server === "") {
        void desktopBridge()
          ?.SourceFolder(desktop.id, id)
          .then(
            (folder) => {
              if (current) setSource(folder);
            },
            () => {},
          );
      }
      return () => {
        current = false;
      };
    },
  );
  const preview = () => {
    const id = props.destination;
    if (id === "download") return "Download · " + props.filename;
    const location = workspace.export.locations().find((item) => item.id === id);
    const folder = id === "server" ? desktop?.exports : location?.folder || source();
    const child = id === "subfolder" ? "Exports" : location?.subfolder;
    const separator = folder?.includes("\\") ? "\\" : "/";
    return [folder?.replace(/[\\/]$/, "") ?? "", child, props.filename]
      .filter(Boolean)
      .join(separator);
  };
  return <code class="wrap-anywhere">{preview()}</code>;
}

function EmptyExportState() {
  return (
    <div class="export-empty-state" role="status">
      <Archive size={20} aria-hidden="true" />
      <div>
        <strong>Choose media to build an export</strong>
        <p>The export plan appears after a media item is active in the project.</p>
      </div>
    </div>
  );
}
