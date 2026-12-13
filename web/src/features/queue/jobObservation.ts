import { Schema, Stream } from "effect";
import * as AsyncResult from "effect/reactivity/AsyncResult";
import * as Atom from "effect/reactivity/Atom";
import type * as AtomRegistry from "effect/reactivity/AtomRegistry";
import type { ApiClient } from "../../api";
import {
  Batch as BatchSchema,
  Job as JobSchema,
  type Batch,
  type Job,
} from "../../generated/effect-api";
import { isTerminalState } from "./jobState";
import { observeSnapshots } from "./jobStream";

export function createJobObservation<R>(
  api: ApiClient,
  registry: AtomRegistry.AtomRegistry,
  runtime: Atom.AtomRuntime<R>,
) {
  const locallyCancelledJobs = new Set<string>();
  const locallyCancelledBatches = new Set<string>();
  const jobAtoms = new Map<string, Atom.Atom<AsyncResult.AsyncResult<Job, Error>>>();
  const batchAtoms = new Map<string, Atom.Atom<AsyncResult.AsyncResult<Batch, Error>>>();
  const jobAtom = (id: string, initial?: Job) => {
    if (initial) initial = Schema.decodeUnknownSync(JobSchema)(initial);
    if (initial && initial.id !== id) throw new Error("Job snapshot does not match its identity.");
    let atom = jobAtoms.get(id);
    if (!atom) {
      const terminal = isTerminalState(initial?.state);
      if (initial && terminal) {
        atom = Atom.make(AsyncResult.success(initial));
      } else {
        let latestRevision = initial?.revision ?? 0;
        let terminal = false;
        const isValidSnapshot = (snapshot: Job) =>
          snapshot.id === id && snapshot.revision > latestRevision;
        const isTerminalSnapshot = (snapshot: Job) =>
          isValidSnapshot(snapshot) && isTerminalState(snapshot.state);
        atom = runtime.atom<Job, Error>(
          observeSnapshots<Job, Job>(
            api,
            `jobs/${encodeURIComponent(id)}/events`,
            JobSchema,
            isTerminalSnapshot,
          ).pipe(
            Stream.filter((snapshot) => {
              if (!isValidSnapshot(snapshot) || terminal) return false;
              const terminalSnapshot = isTerminalSnapshot(snapshot);
              if (locallyCancelledJobs.has(id) && !terminalSnapshot) return false;
              latestRevision = snapshot.revision;
              terminal = terminalSnapshot;
              return true;
            }),
          ),
          initial ? { initialValue: initial } : undefined,
        );
      }
      atom = Atom.keepAlive(atom);
      jobAtoms.set(id, atom);
    }
    return atom;
  };
  const equivalentBatch = Schema.toEquivalence(BatchSchema);
  const batchAtom = (id: string, initial?: Batch) => {
    if (initial) initial = Schema.decodeUnknownSync(BatchSchema)(initial);
    if (initial && initial.batchId !== id)
      throw new Error("Batch snapshot does not match its identity.");
    let atom = batchAtoms.get(id);
    if (!atom) {
      const latestRevisions = new Map(initial?.jobs.map((job) => [job.id, job.revision]) ?? []);
      let latestSnapshot = initial;
      let terminal = isTerminalState(initial?.state);
      const isValidSnapshot = (snapshot: Batch) =>
        snapshot.batchId === id &&
        (!latestSnapshot || !equivalentBatch(snapshot, latestSnapshot)) &&
        !snapshot.jobs.some((job) => job.revision < (latestRevisions.get(job.id) ?? 0));
      const isTerminalSnapshot = (snapshot: Batch) =>
        isValidSnapshot(snapshot) && isTerminalState(snapshot.state);
      atom = terminal
        ? Atom.make(AsyncResult.success(initial!))
        : runtime.atom<Batch, Error>(
            observeSnapshots<Batch, Batch>(
              api,
              `batches/${encodeURIComponent(id)}/events`,
              BatchSchema,
              isTerminalSnapshot,
            ).pipe(
              Stream.filter((snapshot) => {
                if (!isValidSnapshot(snapshot) || terminal) return false;
                const terminalSnapshot = isTerminalSnapshot(snapshot);
                if (locallyCancelledBatches.has(id) && !terminalSnapshot) return false;
                for (const job of snapshot.jobs) latestRevisions.set(job.id, job.revision);
                latestSnapshot = snapshot;
                terminal = terminalSnapshot;
                return true;
              }),
            ),
            initial ? { initialValue: initial } : undefined,
          );
      atom = Atom.keepAlive(atom);
      batchAtoms.set(id, atom);
    }
    return atom;
  };

  const observeJob = (id: string, initial?: Job) => {
    const atom = jobAtom(id, initial);
    registry.get(atom);
    return atom;
  };
  const observeBatch = (id: string, initial?: Batch) => {
    const atom = batchAtom(id, initial);
    registry.get(atom);
    return atom;
  };

  return {
    observeJob,
    observeBatch,
    setJobLocallyCancelled(id: string, cancelled: boolean) {
      if (cancelled) locallyCancelledJobs.add(id);
      else locallyCancelledJobs.delete(id);
    },
    setBatchLocallyCancelled(id: string, cancelled: boolean) {
      if (cancelled) locallyCancelledBatches.add(id);
      else locallyCancelledBatches.delete(id);
    },
  };
}
