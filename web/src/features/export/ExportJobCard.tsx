import { isActiveState } from "../queue/jobState";
import type * as EffectApiTypes from "../../generated/effect-api";
import { createSignal, For, Show } from "solid-js";
import {
  AlertTriangle,
  CheckCircle2,
  CircleAlert,
  Download,
  LoaderCircle,
  RotateCcw,
  X,
} from "@lucide/solid";
import { desktopBridge } from "../../desktop";
import { useWorkspace } from "../../app/WorkspaceContext";
import { containerLabel } from "./labels";
import { OutputDownload } from "./OutputDownload";

type Job = EffectApiTypes.Job;
type Destination = EffectApiTypes.DestinationsResponse["destinations"][number];

export const jobOutputNames = (job: Job): string[] =>
  job.result?.outputNames
    ? [...job.result.outputNames]
    : job.result?.outputName
      ? [job.result.outputName]
      : [];

const formatBytes = (bytes: number) => {
  if (!Number.isFinite(bytes) || bytes < 0) return "—";
  if (bytes < 1000) return `${bytes.toLocaleString()} bytes`;
  const units = ["KB", "MB", "GB", "TB"];
  let value = bytes;
  let unit = "bytes";
  for (const next of units) {
    value /= 1000;
    unit = next;
    if (value < 1000 || next === units.at(-1)) break;
  }
  return `${value.toFixed(value >= 100 ? 0 : value >= 10 ? 1 : 2)} ${unit}`;
};

const destinationKindLabel = (value?: string) => {
  switch (value) {
    case "download":
      return "Browser download";
    case "archive":
      return "Server archive";
    case "source_adjacent":
      return "Beside source (configured)";
    default:
      return "Not reported";
  }
};

function destinationLabel(
  destinations: readonly Destination[],
  id: string | undefined,
  kind: string | undefined,
) {
  return (
    destinations.find((destination) => destination.id === id)?.label ?? destinationKindLabel(kind)
  );
}

export function ExportJobCard(props: {
  job: Job;
  ordinal: number;
  batchId?: string;
  destinations: () => Destination[];
  now: number;
  childJobPending?: (id: string) => boolean;
  onCancel?: (id: string, batchId?: string) => void;
  onRetry?: (id: string, batchId?: string) => void;
}) {
  const desktop = useWorkspace().server.desktop;
  const [folderError, setFolderError] = createSignal(false);
  const openFolder = async () => {
    const bridge = desktopBridge();
    if (!bridge || desktop?.server !== "") return;
    setFolderError(false);
    try {
      await bridge.OpenOutputFolder(desktop.id, props.job.id);
    } catch {
      setFolderError(true);
    }
  };
  const outputs = () => jobOutputNames(props.job);
  const running = () => isActiveState(props.job.state);
  const destinationKind = () => props.job.result?.destinationKind;
  const downloadable = () =>
    props.job.state === "succeeded" &&
    destinationKind() === "download" &&
    Date.parse(props.job.result!.retainUntil) > props.now;
  const warningDetails = () => props.job.warningDetails ?? [];
  const warnings = () => [
    ...new Set(
      warningDetails().length
        ? warningDetails().map((warning) => warning.message)
        : (props.job.warnings ?? []),
    ),
  ];
  const outputFailures = () => props.job.result?.outputFailures ?? [];
  const destination = () =>
    destinationLabel(props.destinations(), props.job.result?.destinationId, destinationKind());
  const actionPending = () => props.childJobPending?.(props.job.id) ?? false;

  return (
    <article class="export-job-card" aria-label={`Export job ${props.ordinal}`}>
      <header class="export-job-card-heading">
        <div>
          <h4>
            {props.job.mediaLabel ?? props.job.projectItemId ?? `Export job ${props.ordinal}`}
          </h4>
        </div>
        <span
          class={`badge badge-sm ${
            props.job.state === "succeeded"
              ? "badge-success"
              : props.job.state === "failed"
                ? "badge-error"
                : props.job.state === "cancelled"
                  ? "badge-warning"
                  : "badge-neutral"
          }`}
        >
          {props.job.state}
        </span>
      </header>

      <Show when={running()}>
        <div class="export-job-progress" aria-label={`Export job ${props.ordinal} status`}>
          <progress
            class="progress progress-primary"
            value={Math.round((props.job.progress ?? 0) * 100)}
            max="100"
            aria-label={`Export job ${props.ordinal} progress`}
          />
          <span>{Math.round((props.job.progress ?? 0) * 100)}%</span>
          <Show when={props.job.state === "running"}>
            <LoaderCircle class="spin" size={14} aria-label="Export running" />
          </Show>
        </div>
      </Show>

      <Show when={props.job.errorCode}>
        {(code) => (
          <div class="alert alert-error alert-soft" role="alert">
            <CircleAlert size={16} aria-hidden="true" />
            <span>Export failed: {code()}.</span>
          </div>
        )}
      </Show>

      <Show when={props.job.result}>
        {(result) => (
          <div class="export-job-result">
            <div class="export-result-heading">
              <h5>
                <Download size={15} aria-hidden="true" /> Output
              </h5>
              <span class="font-medium">
                {props.job.verified ? (
                  <>
                    <CheckCircle2 size={14} class="text-success" aria-hidden="true" /> Verified
                  </>
                ) : (
                  <>
                    <AlertTriangle size={14} class="text-warning" aria-hidden="true" /> Review
                    required
                  </>
                )}
              </span>
            </div>
            <p class="export-job-summary">
              {containerLabel(result().container ?? props.job.container)} · {destination()} ·{" "}
              {formatBytes(result().sizeBytes)}
            </p>
            <Show
              when={outputs().length > 0}
              fallback={<p class="export-muted-note">The server did not publish an output name.</p>}
            >
              <ul class="export-output-list" aria-label={`Export job ${props.ordinal} outputs`}>
                <For each={outputs()}>
                  {(name, position) => (
                    <li>
                      <code>{name}</code>
                      <Show when={downloadable()}>
                        <OutputDownload jobId={props.job.id} position={position()} name={name} />
                      </Show>
                    </li>
                  )}
                </For>
              </ul>
            </Show>
            <Show
              when={
                desktop?.server === "" &&
                (destinationKind() === "archive" || destinationKind() === "source_adjacent")
              }
            >
              <button type="button" class="btn btn-sm" onClick={() => void openFolder()}>
                Open output folder
              </button>
              <Show when={folderError()}>
                <p role="alert">Cannot open the folder. Check that the clips still exist.</p>
              </Show>
            </Show>
            <Show when={outputFailures().length > 0}>
              <div class="alert alert-warning alert-soft" role="alert">
                <AlertTriangle size={16} aria-hidden="true" />
                <div>
                  <strong>
                    {outputFailures().length} output failure
                    {outputFailures().length === 1 ? "" : "s"}
                  </strong>
                  <ul class="export-detail-list">
                    <For each={outputFailures()}>
                      {(failure) => (
                        <li>
                          Cut {failure.segment}: {failure.message} ({failure.code})
                        </li>
                      )}
                    </For>
                  </ul>
                </div>
              </div>
            </Show>
          </div>
        )}
      </Show>

      <Show when={warnings().length}>
        <details class="export-job-subdetails collapse collapse-arrow">
          <summary
            class="collapse-title"
            aria-label={`${warnings().length} warnings and review notes`}
          >
            ⚠ {warnings().length}
          </summary>
          <div class="collapse-content">
            <ul class="export-detail-list">
              <For each={warnings()}>{(warning) => <li>{warning}</li>}</For>
            </ul>
          </div>
        </details>
      </Show>

      <Show when={running() && props.onCancel}>
        <div class="export-job-actions">
          <button
            class="btn btn-ghost btn-sm"
            type="button"
            disabled={actionPending()}
            aria-busy={actionPending() ? "true" : "false"}
            onClick={() => void props.onCancel?.(props.job.id, props.batchId)}
          >
            <Show when={actionPending()} fallback={<X size={15} aria-hidden="true" />}>
              <span class="loading loading-spinner loading-xs" aria-hidden="true" />
            </Show>{" "}
            Cancel job
          </button>
        </div>
      </Show>
      <Show when={props.job.state === "failed" && props.job.type === "export" && props.onRetry}>
        <div class="export-job-actions">
          <button
            class="btn btn-ghost btn-sm"
            type="button"
            disabled={actionPending()}
            aria-busy={actionPending() ? "true" : "false"}
            onClick={() => props.onRetry?.(props.job.id, props.batchId)}
          >
            <Show when={actionPending()} fallback={<RotateCcw size={15} aria-hidden="true" />}>
              <span class="loading loading-spinner loading-xs" aria-hidden="true" />
            </Show>{" "}
            Retry job
          </button>
        </div>
      </Show>
    </article>
  );
}
