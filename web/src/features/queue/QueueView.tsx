import type * as EffectApiTypes from "../../generated/effect-api";
import { Notice } from "../../components/Notice";
import { For, Show, createEffect, createMemo, createSignal } from "solid-js";
import { ChevronDown, CircleAlert, LoaderCircle, RefreshCw } from "@lucide/solid";
import { useWorkspace } from "../../app/WorkspaceContext";
import { ExportJobCard, jobOutputNames } from "../export/ExportJobCard";
import { OutputDownload } from "../export/OutputDownload";
import { BatchDownload } from "../export/BatchDownload";
import { isBatchActive } from "../export/queueResponse";

type Batch = EffectApiTypes.Batch;
type Destination = EffectApiTypes.DestinationsResponse["destinations"][number];

function BatchCard(props: {
  batch: Batch;
  ordinal: number;
  hidden: boolean;
  now: number;
  destinations: () => Destination[];
  cancelBatch: (id: string) => void;
  cancelChildJob: (id: string, batchId?: string) => void;
  retryChildJob: (id: string, batchId?: string) => void;
  childJobPending: (id: string) => boolean;
}) {
  const jobsById = createMemo(() => new Map(props.batch.jobs.map((job) => [job.id, job])));
  const completedJobs = () => props.batch.jobs.filter((job) => job.state === "succeeded");
  const outputs = () => completedJobs().flatMap((job) => jobOutputNames(job));
  const allDownloadable = () =>
    props.batch.jobs.length > 0 &&
    props.batch.jobs.every(
      (job) =>
        job.state === "succeeded" &&
        job.result?.destinationKind === "download" &&
        Date.parse(job.result.retainUntil) > props.now,
    );
  const serverDestinations = () => [
    ...new Set(
      completedJobs()
        .filter(
          (job) =>
            job.result?.destinationKind !== undefined && job.result.destinationKind !== "download",
        )
        .map(
          (job) =>
            props.destinations().find((destination) => destination.id === job.result?.destinationId)
              ?.label ?? "the configured server destination",
        ),
    ),
  ];

  return (
    <article
      id={`queue-${props.batch.batchId}`}
      class="queue-batch"
      hidden={props.hidden}
      aria-label={`Export batch ${props.ordinal}`}
    >
      <header class="queue-batch-heading">
        <h3>{props.batch.jobs[0]?.mediaLabel ?? `Export ${props.ordinal}`}</h3>
        <span
          class={`badge badge-sm ${
            props.batch.state === "succeeded"
              ? "badge-success"
              : props.batch.state === "failed"
                ? "badge-error"
                : props.batch.state === "cancelled"
                  ? "badge-warning"
                  : "badge-neutral"
          }`}
        >
          {props.batch.state}
        </span>
      </header>
      <Show when={isBatchActive(props.batch)}>
        <div class="queue-batch-progress">
          <progress
            class="progress progress-primary"
            value={Math.round(props.batch.progress * 100)}
            max="100"
            aria-label={`Export batch ${props.ordinal} progress`}
          />
          <span>{Math.round(props.batch.progress * 100)}%</span>
        </div>
      </Show>
      <p class="queue-batch-summary">
        {props.batch.jobs.length} job{props.batch.jobs.length === 1 ? "" : "s"} · {outputs().length}{" "}
        output{outputs().length === 1 ? "" : "s"} published
      </p>

      <Show when={isBatchActive(props.batch)}>
        <div class="queue-batch-actions">
          <button
            class="btn btn-ghost btn-sm"
            type="button"
            onClick={() => void props.cancelBatch(props.batch.batchId)}
          >
            Cancel batch
          </button>
        </div>
      </Show>
      <For
        each={[
          ...new Set(
            completedJobs()
              .filter((job) => job.result?.destinationKind === "download")
              .map((job) => job.result!.retainUntil),
          ),
        ]}
      >
        {(until) => (
          <p class="export-muted-note">
            {Date.parse(until) > props.now ? "Download expires" : "Download expired"} ·{" "}
            {new Date(until).toLocaleString()}
          </p>
        )}
      </For>
      <Show when={allDownloadable() && outputs().length > 1}>
        <BatchDownload batchId={props.batch.batchId} outputCount={outputs().length} />
      </Show>
      <Show when={serverDestinations().length > 0}>
        <div class="queue-destination-notes" aria-label="Server destination results">
          <For each={serverDestinations()}>
            {(destination) => <p role="status">Clips created in {destination}.</p>}
          </For>
        </div>
      </Show>

      <Show when={allDownloadable() && outputs().length === 1}>
        <For
          each={completedJobs()
            .filter((job) => jobOutputNames(job).length)
            .map((job) => job.id)}
        >
          {(id) => (
            <Show when={jobOutputNames(jobsById().get(id)!)[0]}>
              {(name) => <OutputDownload jobId={id} position={0} name={name()} />}
            </Show>
          )}
        </For>
      </Show>
      <details>
        <summary class="cursor-pointer text-sm">Job details</summary>
        <div class="queue-job-list" aria-label="Export batch jobs">
          <For each={props.batch.jobs.map((job) => job.id)}>
            {(id, index) => (
              <ExportJobCard
                now={props.now}
                job={jobsById().get(id)!}
                ordinal={index() + 1}
                batchId={props.batch.batchId}
                destinations={props.destinations}
                childJobPending={props.childJobPending}
                onCancel={props.cancelChildJob}
                onRetry={props.retryChildJob}
              />
            )}
          </For>
        </div>
      </details>
      <Show when={props.batch.jobs.length === 0}>
        <p class="export-muted-note">This batch has no child jobs.</p>
      </Show>
    </article>
  );
}

export function QueueView(props: { target?: { batchId: string } }) {
  const workspace = useWorkspace();
  const { batches, destinations, cancelBatch, cancelChildJob, retryChildJob, childJobPending } =
    workspace.export;
  const batchById = createMemo(() => new Map(batches().map((batch) => [batch.batchId, batch])));
  const [now, setNow] = createSignal(Date.now());
  createEffect(
    () => {
      const time = now();
      let deadline = Infinity;
      for (const batch of batches())
        for (const { result } of batch.jobs) {
          if (result?.destinationKind !== "download") continue;
          const expiry = Date.parse(result.retainUntil);
          if (expiry > time) deadline = Math.min(expiry, deadline);
        }
      return deadline;
    },
    (deadline) => {
      if (!Number.isFinite(deadline)) return;
      const timer = setTimeout(
        () => setNow(Date.now()),
        Math.max(1, Math.min(deadline - Date.now(), 2147483647)),
      );
      return () => clearTimeout(timer);
    },
  );
  const [historyOpen, setHistoryOpen] = createSignal(false);
  const recent = createMemo(() => batches().find((batch) => !isBatchActive(batch))?.batchId);
  const isHistory = (batch: Batch) => !isBatchActive(batch) && batch.batchId !== recent();
  createEffect(
    () => props.target,
    (target) => {
      if (!target) return;
      const batch = batchById().get(target.batchId);
      if (!batch) return;
      if (isHistory(batch)) setHistoryOpen(true);
      const frame = requestAnimationFrame(() => {
        const details = document
          .getElementById(`queue-${target.batchId}`)
          ?.querySelector<HTMLDetailsElement>(":scope > details");
        if (!details) return;
        details.open = true;
        details.querySelector("summary")?.focus();
      });
      return () => cancelAnimationFrame(frame);
    },
  );
  // Keep batch cards in one keyed list so moving to History does not cancel downloads.
  const rows = createMemo(() => {
    const current = batches()
      .filter(isBatchActive)
      .map((batch) => batch.batchId);
    const latest = recent();
    if (latest) current.push(latest);
    const history = batches()
      .filter(isHistory)
      .map((batch) => batch.batchId);
    return history.length ? [...current, null, ...history] : current;
  });

  return (
    <section class="queue-panel" aria-label="Export queue">
      <header class="queue-heading-row">
        <h2>{batches().filter(isBatchActive).length} active</h2>
        <button
          class="btn btn-ghost btn-sm btn-square"
          type="button"
          title="Refresh export queue"
          aria-label="Refresh export queue"
          disabled={workspace.export.batchesRefreshing()}
          onClick={workspace.export.refreshBatches}
        >
          <RefreshCw
            class={workspace.export.batchesRefreshing() ? "spin" : undefined}
            size={15}
            aria-hidden="true"
          />
        </button>
      </header>
      <Show when={workspace.export.batchesError()}>
        {(message) => (
          <Notice variant="error">
            <CircleAlert size={16} aria-hidden="true" />
            <span>{message()}</span>
            <button
              class="btn btn-ghost btn-xs"
              type="button"
              onClick={workspace.export.refreshBatches}
            >
              Retry
            </button>
          </Notice>
        )}
      </Show>
      <Show when={workspace.export.batchesLoading() && !batches().length}>
        <div class="export-loading" role="status" aria-busy="true">
          <LoaderCircle class="spin" size={16} aria-hidden="true" /> Loading export queue…
        </div>
      </Show>
      <Show
        when={batches().length > 0}
        fallback={
          <Show when={!workspace.export.batchesLoading()}>
            <p role="status">No export jobs yet. Submitted clips will appear here.</p>
          </Show>
        }
      >
        <div class="queue-batch-list">
          <For each={rows()}>
            {(id, index) =>
              id === null ? (
                <button
                  class="btn btn-ghost btn-sm justify-between"
                  type="button"
                  aria-expanded={historyOpen() ? "true" : "false"}
                  onClick={() => setHistoryOpen(!historyOpen())}
                >
                  History{" "}
                  <ChevronDown
                    size={15}
                    class={historyOpen() ? "rotate-180" : undefined}
                    aria-hidden="true"
                  />
                </button>
              ) : (
                <BatchCard
                  now={now()}
                  batch={batchById().get(id)!}
                  hidden={isHistory(batchById().get(id)!) && !historyOpen()}
                  ordinal={index() + 1 - Number(isHistory(batchById().get(id)!))}
                  destinations={destinations}
                  cancelBatch={cancelBatch}
                  cancelChildJob={cancelChildJob}
                  retryChildJob={retryChildJob}
                  childJobPending={childJobPending}
                />
              )
            }
          </For>
          <Show when={workspace.export.olderError()}>
            {(error) => <p role="alert">{error()}</p>}
          </Show>
          <Show when={workspace.export.nextCursor()}>
            <button
              class="btn btn-sm btn-ghost"
              type="button"
              disabled={workspace.export.olderPending()}
              onClick={() => {
                setHistoryOpen(true);
                workspace.export.loadOlder();
              }}
            >
              {workspace.export.olderPending() ? "Loading…" : "Load older exports"}
            </button>
          </Show>
        </div>
      </Show>
    </section>
  );
}
