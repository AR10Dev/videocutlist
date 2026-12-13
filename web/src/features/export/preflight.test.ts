import { expect, it } from "@effect/vitest";
import { Clock, Effect, Layer } from "effect";
import * as Atom from "effect/reactivity/Atom";
import * as AtomRegistry from "effect/reactivity/AtomRegistry";
import { TestClock } from "effect/testing";
import type { ExportInput, ExportPreflight } from "../../generated/effect-api";
import { createPreflightState } from "./preflight";

it.effect("debounces preflight and discards the superseded response", () =>
  Effect.gen(function* () {
    const clock = yield* TestClock.testClockWith(Effect.succeed);
    const registry = yield* Effect.acquireRelease(
      Effect.sync(() => AtomRegistry.make()),
      (registry) => Effect.sync(() => registry.dispose()),
    );
    const keyFor = (container: ExportInput["container"]) =>
      JSON.stringify({
        projectId: "project-test",
        input: { mode: "merge", selection: "segments", cutStrategy: "precise_reencode", container },
        valid: true,
        dirty: false,
      });
    const key = Atom.make(keyFor("mkv"));
    const requests = new Map<
      ExportInput["container"],
      { signal: AbortSignal; respond: (response: ExportPreflight) => void }
    >();
    const { resultAtom } = createPreflightState(
      { registry, runtime: Atom.runtime(Layer.succeed(Clock.Clock, clock)) },
      key,
      ({ input }) =>
        Effect.callback<ExportPreflight>((resume, signal) => {
          requests.set(input.container, {
            signal,
            respond: (response) => resume(Effect.succeed(response)),
          });
        }),
    );
    yield* Effect.acquireRelease(
      Effect.sync(() => registry.mount(resultAtom)),
      (unmount) => Effect.sync(unmount),
    );

    yield* clock.adjust(249);
    expect(requests.size).toBe(0);
    yield* clock.adjust(1);
    const original = requests.get("mkv");
    expect(original).toBeDefined();
    if (!original) return;

    registry.set(key, keyFor("mp4"));
    expect(registry.get(resultAtom).waiting).toBe(true);
    yield* clock.adjust(250);
    const latest = requests.get("mp4");
    expect(latest).toBeDefined();
    if (!latest) return;
    expect(original.signal.aborted).toBe(true);

    const allowed = { allowed: true, selection: [0], findings: [] };
    latest.respond(allowed);
    expect(yield* AtomRegistry.getResult(registry, resultAtom, { suspendOnWaiting: true })).toEqual(
      allowed,
    );
    original.respond({ allowed: false, selection: [], findings: [] });
    expect(yield* AtomRegistry.getResult(registry, resultAtom, { suspendOnWaiting: true })).toEqual(
      allowed,
    );
  }),
);
