import { createSignal, Show, untrack } from "solid-js";
import { desktopBridge, type MediaToolsStatus } from "../../desktop";

export function MediaTools(props: { active?: MediaToolsStatus | null; onReady?: () => void }) {
  const bridge = desktopBridge()!;
  const [tools, setTools] = createSignal(untrack(() => props.active));
  const [busy, setBusy] = createSignal(false);
  const [notice, setNotice] = createSignal("");
  const [error, setError] = createSignal("");

  async function run(source: string) {
    if (busy()) return;
    setBusy(true);
    setError("");
    setNotice("");
    try {
      if (source === "open") return await bridge.OpenToolsFolder();
      const result = await bridge.MediaTools(source);
      if (!result) return;
      if (source && props.active) {
        setNotice(
          `Saved ${result.source} tools for the next local workspace. Reopen this workspace to switch.`,
        );
      } else {
        setTools(result);
        setNotice(source ? "Verified and saved for local workspaces." : "Installation verified.");
      }
      props.onReady?.();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : String(cause));
    } finally {
      setBusy(false);
    }
  }

  return (
    <div class="grid min-w-0 gap-3 py-3 text-sm" aria-busy={busy() ? "true" : "false"}>
      <Show when={tools()}>
        {(current) => (
          <>
            <strong>
              {current().source === "bundled"
                ? "Bundled with VideoCutList"
                : current().source === "custom"
                  ? "Custom folder"
                  : "System installation"}
            </strong>
            <dl class="grid min-w-0 grid-cols-[minmax(0,1fr)_minmax(0,2fr)] wrap-anywhere gap-x-4 gap-y-2">
              <dt>FFmpeg {current().versions.ffmpeg}</dt>
              <dd class="wrap-anywhere font-mono text-xs">{current().paths.ffmpeg}</dd>
              <dt>FFprobe {current().versions.ffprobe}</dt>
              <dd class="wrap-anywhere font-mono text-xs">{current().paths.ffprobe}</dd>
            </dl>
            <Show
              when={current().missing.length}
              fallback={<p>Preview, detection and export components available.</p>}
            >
              <p class="alert alert-warning alert-soft">
                Limited functionality. Missing: {current().missing.join(", ")}.
              </p>
            </Show>
          </>
        )}
      </Show>
      <div class="flex flex-wrap gap-2">
        <button type="button" class="btn btn-sm" disabled={busy()} onClick={() => void run("")}>
          Verify installation
        </button>
        <Show when={props.active}>
          <button
            type="button"
            class="btn btn-sm"
            disabled={busy()}
            onClick={() => void run("open")}
          >
            Open tools folder
          </button>
        </Show>
      </div>
      <p>
        Automatic uses the bundled tools when included, otherwise the system tools. Choose only a
        folder you trust: both programs will run on this device.
      </p>
      <div class="flex flex-wrap gap-2">
        <button
          type="button"
          class="btn btn-sm"
          disabled={busy()}
          onClick={() => void run("automatic")}
        >
          Use automatic
        </button>
        <button
          type="button"
          class="btn btn-sm"
          disabled={busy()}
          onClick={() => void run("system")}
        >
          Use system tools
        </button>
        <button
          type="button"
          class="btn btn-sm"
          disabled={busy()}
          onClick={() => void run("custom")}
        >
          Locate installation…
        </button>
      </div>
      <Show when={error()}>
        <p role="alert" class="alert alert-soft alert-error wrap-anywhere">
          {error()}
        </p>
      </Show>
      <Show when={notice()}>
        <p role="status">{notice()}</p>
      </Show>
    </div>
  );
}
