import { useAtomValue } from "@effect/atom-solid";
import { createEffect, createSignal, onSettled, For, Show } from "solid-js";
import { ArrowLeft } from "@lucide/solid";
import { canStreamPreview } from "../preview/model";
import {
  appearances,
  playbackRates,
  shortcutDefaults,
  shortcutActions,
  maxFilenameTemplateLength,
  mediaRootStatusPresentation,
  validFilenameTemplateLength,
  type AppSettings,
  type Appearance,
} from "./model";
import { useWorkspace } from "../../app/WorkspaceContext";
import { MCPSettings } from "./MCPSettings";

const allSections = [
  ["browser", "General"],
  ["exports", "Export"],
  ["library", "Media library"],
  ["destinations", "Destinations"],
  ["mcp", "MCP access"],
  ["processing", "Server"],
  ["diagnostics", "Diagnostics"],
] as const;

export function SettingsView(props: { onClose: () => void }) {
  const [section, setSection] = createSignal("browser");
  const browserSection = () => section() === "browser" || section() === "exports";
  createEffect(section, (id, previous) => {
    if (!previous) return;
    const heading = document.getElementById(`${id}-settings-heading`);
    heading?.focus({ preventScroll: true });
    heading?.scrollIntoView({ block: "start" });
  });
  let closeButton: HTMLButtonElement | undefined;
  onSettled(() => closeButton?.focus());
  const workspace = useWorkspace();
  const scan = useAtomValue(() => workspace.library.view);
  const rescanPending = () => scan().refreshing || scan().scanActive;
  const desktop = workspace.server.desktop;
  const local = desktop?.server === "";
  const sections = allSections.filter(([id]) => !local || id !== "mcp");
  const labelFor = (id: string, label: string) =>
    local && id === "processing" ? "Processing" : label;
  const {
    settings,
    appearance,
    serverSettingsStatus,
    libraryRoots,
    settingsRevision,
    runtimeSettings,
    settingsPending,
    serverSettingsLoading,
    loadServerSettings,
    saveSettings,
    resetBrowserPreferences,
    saveRuntimeSettings,
  } = workspace.settings;
  const { diagnostics, waveformVisible, setWaveformVisibility } = workspace.preview;
  return (
    <section class="settings-view" aria-labelledby="settings-heading">
      <header class="settings-heading">
        <h2 id="settings-heading">Settings</h2>
        <button
          class="btn btn-ghost btn-sm"
          type="button"
          aria-label="Back to editor"
          ref={(element) => (closeButton = element)}
          onClick={() => props.onClose()}
        >
          <ArrowLeft size={15} aria-hidden="true" /> Back to editor
        </button>
        <select
          class="select select-sm w-full"
          aria-label="Go to settings section"
          value={section()}
          onChange={(event) => setSection(event.currentTarget.value)}
        >
          <For each={sections}>
            {([id, label]) => <option value={id}>{labelFor(id, label)}</option>}
          </For>
        </select>
      </header>
      <nav class="settings-nav" aria-label="Settings sections">
        <For each={sections}>
          {([id, label]) => (
            <>
              <Show when={id === "mcp"}>
                <span class="settings-group">Administration</span>
              </Show>
              <button
                class="btn btn-ghost btn-sm justify-start"
                type="button"
                aria-current={section() === id ? "true" : undefined}
                onClick={() => setSection(id)}
              >
                {labelFor(id, label)}
              </button>
            </>
          )}
        </For>
      </nav>
      <div class="settings-content">
        <section hidden={section() !== "browser"} aria-labelledby="browser-settings-heading">
          <h3 id="browser-settings-heading" tabindex={-1}>
            General
          </h3>
          <div class="settings-pair grid gap-y-5 lg:grid-cols-2">
            <div>
              <h4>Appearance</h4>
              <label>
                Theme
                <select
                  class="select select-sm mt-1 w-full min-w-0"
                  value={appearance()}
                  onChange={(event) => {
                    const value = event.currentTarget.value as Appearance;
                    saveSettings({ appearance: value });
                  }}
                >
                  <For each={appearances}>
                    {(theme) => (
                      <option value={theme}>
                        {theme === "cmyk" ? "CMYK" : theme.charAt(0).toUpperCase() + theme.slice(1)}
                      </option>
                    )}
                  </For>
                </select>
              </label>
            </div>
            <div>
              <h4>Playback</h4>
              <label>
                Preview speed
                <select
                  class="select select-sm"
                  value={settings().playbackRate ?? 1}
                  onChange={(event) => {
                    const rate = playbackRates.find(
                      (rate) => rate === Number(event.currentTarget.value),
                    );
                    if (rate) saveSettings({ playbackRate: rate });
                  }}
                >
                  <For each={playbackRates}>{(rate) => <option value={rate}>{rate}×</option>}</For>
                </select>
              </label>
              <label class="min-h-11">
                <input
                  class="checkbox"
                  type="checkbox"
                  checked={settings().muted}
                  onChange={(event) => saveSettings({ muted: event.currentTarget.checked })}
                />
                Mute previews
              </label>
              <label class="min-h-11">
                <input
                  class="checkbox"
                  type="checkbox"
                  checked={waveformVisible()}
                  onChange={(event) => setWaveformVisibility(event.currentTarget.checked)}
                />
                Show waveform
              </label>
            </div>
          </div>
          <h4>Keyboard shortcuts</h4>
          <p class="control-help">Choosing a letter already in use swaps the two shortcuts.</p>
          <div class="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
            <For each={Object.values(shortcutActions)}>
              {(label, index) => (
                <label>
                  {label}
                  <select
                    class="select select-sm w-full"
                    value={(settings().shortcuts ?? shortcutDefaults).charAt(index())}
                    onChange={(event) => {
                      const keys = (settings().shortcuts ?? shortcutDefaults).split("");
                      const key = event.currentTarget.value;
                      const other = keys.indexOf(key);
                      if (other !== -1) keys[other] = keys[index()]!;
                      keys[index()] = key;
                      saveSettings({ shortcuts: keys.join("") });
                    }}
                  >
                    <For each={"ABCDEFGHIJKLMNOPQRSTUVWXYZ".split("")}>
                      {(key) => <option value={key}>{key}</option>}
                    </For>
                  </select>
                </label>
              )}
            </For>
          </div>
          <div class="settings-reset">
            <p>
              Reset appearance, shortcuts, playback, detection padding and export defaults for this{" "}
              {desktop ? "workspace" : "browser"}.
            </p>
            <button class="btn btn-sm" type="button" onClick={() => void resetBrowserPreferences()}>
              Reset {desktop ? "workspace" : "browser"} preferences
            </button>
          </div>
        </section>
        <section hidden={section() !== "exports"} aria-labelledby="exports-settings-heading">
          <h3 id="exports-settings-heading" tabindex={-1}>
            Export
          </h3>
          <p>These defaults apply to new media. Saved project options stay the same.</p>
          <div class="settings-pair grid gap-y-4 lg:grid-cols-2">
            <label>
              Cut strategy
              <select
                class="select select-sm mt-1 w-full min-w-0"
                value={settings().cutStrategy}
                onChange={(event) =>
                  saveSettings({
                    cutStrategy: event.currentTarget.value as AppSettings["cutStrategy"],
                  })
                }
              >
                <option value="stream_copy_preferred">Stream copy preferred</option>
                <option value="precise_reencode">Precise re-encode</option>
                <option value="hybrid_smart_cut">Hybrid smart cut</option>
              </select>
            </label>
            <label>
              Filename template
              <input
                class="input input-sm mt-1 w-full min-w-0"
                maxlength={maxFilenameTemplateLength}
                value={settings().filenameTemplate}
                onInput={(event) => {
                  const value = event.currentTarget.value;
                  if (!validFilenameTemplateLength(value)) {
                    event.currentTarget.value = settings().filenameTemplate;
                    return;
                  }
                  saveSettings({ filenameTemplate: value });
                }}
              />
            </label>
          </div>
        </section>
        <section hidden={section() !== "library"} aria-labelledby="library-settings-heading">
          <h3 id="library-settings-heading" tabindex={-1}>
            Media library
          </h3>
          <p>
            {local
              ? "Switch workspace to choose another media folder."
              : "The server sets media locations. Only aliases and availability are shown."}
          </p>
          <Show when={libraryRoots().length > 0} fallback={<p>No media roots configured.</p>}>
            <div class="library-roots" aria-label="Media roots">
              <For each={libraryRoots()}>
                {(root) => {
                  const presentation = mediaRootStatusPresentation(root);
                  return (
                    <div class="library-root">
                      <span>
                        Alias: <strong>{root.alias}</strong>
                      </span>
                      <span role="status">{presentation.status}</span>
                      <Show when={presentation.guidance}>
                        <span>{presentation.guidance}</span>
                      </Show>
                    </div>
                  );
                }}
              </For>
            </div>
          </Show>
          <div class="settings-actions">
            <button
              class="btn btn-ghost btn-sm"
              type="button"
              onClick={() => workspace.refreshMedia()}
              disabled={rescanPending() || settingsPending()}
            >
              {rescanPending() ? "Rescanning…" : "Rescan library"}
            </button>
            <p role="status">
              {scan().refreshError ||
                scan().scanError ||
                (rescanPending() ? "Scanning media…" : scan().scanWarning || scan().libraryMessage)}
            </p>
          </div>
        </section>
        <section
          hidden={section() !== "destinations"}
          aria-labelledby="destinations-settings-heading"
        >
          <h3 id="destinations-settings-heading" tabindex={-1}>
            Destinations
          </h3>
          <p>
            {local
              ? "Choose a folder or save beside each source in the Export panel."
              : "Destinations are deployment-managed and read-only."}{" "}
            Original media is never modified.
          </p>
          <ul aria-label="Destination settings">
            <For each={local ? workspace.export.destinations() : runtimeSettings()?.destinations}>
              {(destination) => (
                <li>
                  <strong>{destination.label}</strong>
                  <Show when={destination.description}>
                    <p>{destination.description}</p>
                  </Show>
                  <p>
                    {destination.kind === "download"
                      ? desktop
                        ? "Download"
                        : "Browser download"
                      : "Saved export"}{" "}
                    · Retention: {destination.retention ?? "durable"}
                  </p>
                </li>
              )}
            </For>
          </ul>
        </section>
        <Show when={section() === "mcp"}>
          <MCPSettings />
        </Show>
        <section
          hidden={section() !== "processing"}
          class="server-settings"
          aria-labelledby="processing-settings-heading"
        >
          <h3 id="processing-settings-heading" tabindex={-1}>
            {local ? "Processing" : "Server"}
          </h3>
          <p>
            Changes apply live. Export concurrency (1–64) also limits detection and library jobs:
            increases start more workers immediately; decreases let active jobs finish and keep
            queued work. Existing exports keep their saved options, but shared process and cache
            limits affect running work. Cache size covers the preview cache and each timeline asset
            separately, not a combined budget.
          </p>
          <fieldset
            class="fieldset border-0 p-0"
            disabled={settingsPending() || serverSettingsLoading() || !runtimeSettings()}
            aria-label="Server processing limits"
          >
            <h4>Export</h4>
            <label>
              Export concurrency{" "}
              <input
                class="input input-sm mt-1 w-full min-w-0"
                type="number"
                min="1"
                max="64"
                step="1"
                value={runtimeSettings()?.exportLimit ?? ""}
                onChange={(event) =>
                  void saveRuntimeSettings(
                    { exportLimit: event.currentTarget.valueAsNumber },
                    "Processing settings saved.",
                  )
                }
              />
            </label>
            <h4>Preview</h4>
            <label>
              Preview global concurrency{" "}
              <input
                class="input input-sm mt-1 w-full min-w-0"
                type="number"
                min="1"
                max="64"
                value={runtimeSettings()?.previewGlobalLimit ?? ""}
                onChange={(event) =>
                  void saveRuntimeSettings(
                    { previewGlobalLimit: event.currentTarget.valueAsNumber },
                    "Processing settings saved.",
                  )
                }
              />
            </label>
            <label>
              Preview before (seconds){" "}
              <input
                class="input input-sm mt-1 w-full min-w-0"
                type="number"
                min="0.001"
                step="0.1"
                value={
                  runtimeSettings()?.previewBeforeMs
                    ? runtimeSettings()!.previewBeforeMs! / 1000
                    : ""
                }
                onChange={(event) =>
                  void saveRuntimeSettings(
                    { previewBeforeMs: event.currentTarget.valueAsNumber * 1000 },
                    "Processing settings saved.",
                  )
                }
              />
            </label>
            <label>
              Preview after (seconds){" "}
              <input
                class="input input-sm mt-1 w-full min-w-0"
                type="number"
                min="0.001"
                step="0.1"
                value={
                  runtimeSettings()?.previewAfterMs ? runtimeSettings()!.previewAfterMs! / 1000 : ""
                }
                onChange={(event) =>
                  void saveRuntimeSettings(
                    { previewAfterMs: event.currentTarget.valueAsNumber * 1000 },
                    "Processing settings saved.",
                  )
                }
              />
            </label>
            <label>
              Preview maximum window (seconds){" "}
              <input
                class="input input-sm mt-1 w-full min-w-0"
                type="number"
                min="0.001"
                step="0.1"
                value={
                  runtimeSettings()?.previewMaxMs ? runtimeSettings()!.previewMaxMs! / 1000 : ""
                }
                onChange={(event) =>
                  void saveRuntimeSettings(
                    { previewMaxMs: event.currentTarget.valueAsNumber * 1000 },
                    "Processing settings saved.",
                  )
                }
              />
            </label>
            <label>
              Preview grid (seconds){" "}
              <input
                class="input input-sm mt-1 w-full min-w-0"
                type="number"
                min="0.001"
                step="0.1"
                value={
                  runtimeSettings()?.previewGridMs ? runtimeSettings()!.previewGridMs! / 1000 : ""
                }
                onChange={(event) =>
                  void saveRuntimeSettings(
                    { previewGridMs: event.currentTarget.valueAsNumber * 1000 },
                    "Processing settings saved.",
                  )
                }
              />
            </label>
            <h4>Library scan</h4>
            <label>
              Media scan file limit{" "}
              <input
                class="input input-sm mt-1 w-full min-w-0"
                type="number"
                min="1"
                value={runtimeSettings()?.mediaMaxFiles ?? ""}
                onChange={(event) =>
                  void saveRuntimeSettings(
                    { mediaMaxFiles: event.currentTarget.valueAsNumber },
                    "Processing settings saved.",
                  )
                }
              />
            </label>
            <label>
              Media scan depth limit{" "}
              <input
                class="input input-sm mt-1 w-full min-w-0"
                type="number"
                min="1"
                value={runtimeSettings()?.mediaMaxDepth ?? ""}
                onChange={(event) =>
                  void saveRuntimeSettings(
                    { mediaMaxDepth: event.currentTarget.valueAsNumber },
                    "Processing settings saved.",
                  )
                }
              />
            </label>
            <h4>Cache</h4>
            <label>
              Disposable cache size (MB){" "}
              <input
                class="input input-sm mt-1 w-full min-w-0"
                type="number"
                min="1"
                value={
                  runtimeSettings()?.cacheMaxBytes
                    ? runtimeSettings()!.cacheMaxBytes! / 1_000_000
                    : ""
                }
                onChange={(event) =>
                  void saveRuntimeSettings(
                    { cacheMaxBytes: event.currentTarget.valueAsNumber * 1_000_000 },
                    "Processing settings saved.",
                  )
                }
              />
            </label>
          </fieldset>
        </section>
        <section
          hidden={section() !== "diagnostics"}
          aria-labelledby="diagnostics-settings-heading"
        >
          <h3 id="diagnostics-settings-heading" tabindex={-1}>
            Diagnostics
          </h3>
          <h4>Preview</h4>
          <dl>
            <dt>MSE</dt>
            <dd>{canStreamPreview() ? "supported" : "unsupported"}</dd>
            <dt>Cache</dt>
            <dd>{diagnostics()?.cache ?? "—"}</dd>
            <dt>Request ID</dt>
            <dd>{diagnostics()?.requestId ?? "—"}</dd>
            <dt>Offset</dt>
            <dd>{diagnostics() ? `${diagnostics()!.offsetMs} ms` : "—"}</dd>
            <dt>Window</dt>
            <dd>
              {diagnostics()
                ? `${diagnostics()!.startMs} ms / ${diagnostics()!.durationMs} ms`
                : "—"}
            </dd>
            <dt>Response</dt>
            <dd>{diagnostics() ? `${diagnostics()!.elapsedMs} ms` : "—"}</dd>
          </dl>
          <p class="mt-5">Settings revision {settingsRevision()}</p>
        </section>
      </div>
      <footer class="settings-status">
        <p
          role="status"
          aria-busy={
            !browserSection() && (settingsPending() || serverSettingsLoading()) ? "true" : "false"
          }
        >
          {browserSection()
            ? desktop
              ? "These preferences only affect this workspace."
              : "These preferences only affect this browser."
            : serverSettingsStatus()}
        </p>
        <Show when={!browserSection()}>
          <button
            class="btn btn-ghost btn-sm"
            type="button"
            disabled={settingsPending() || serverSettingsLoading()}
            onClick={() => void loadServerSettings()}
          >
            Reload administrator settings
          </button>
        </Show>
      </footer>
    </section>
  );
}
