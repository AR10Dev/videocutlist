import { useAtomValue } from "@effect/atom-solid";
import { Cause, Effect } from "effect";
import * as AsyncResult from "effect/reactivity/AsyncResult";
import * as Atom from "effect/reactivity/Atom";
import type * as EffectApiTypes from "../../generated/effect-api";
import { ApiFailure, apiErrorEnvelope } from "../../api";
import { readServerAtom, runServerMutation, type ServerState } from "../../app/server";

type ExportPreflight = EffectApiTypes.ExportPreflight;
const preflightFailureMessage = (failure: unknown): string => {
  if (failure instanceof ApiFailure)
    return `Export preflight failed (${failure.status}). Try again.`;
  const error = apiErrorEnvelope(failure);
  return error
    ? `Export preflight failed (${error.code}): ${error.message} (request ${error.requestId})`
    : "Export preflight could not be reached. Try again.";
};

export function createExportPreflight(server: ServerState, preflightKey: Atom.Atom<string>) {
  const preflightMutation = server.generatedApi.mutation("default", "preflightExport");
  const { resultAtom, ...commands } = createPreflightState(server, preflightKey, (request) =>
    runServerMutation(server.registry, preflightMutation, {
      params: { projectId: request.projectId },
      payload: request.input,
    }),
  );
  const observedPreflight = useAtomValue(() => resultAtom);
  const preflightResult = () => {
    observedPreflight();
    return server.registry.get(resultAtom);
  };
  return {
    ...commands,
    preflightResult,
    preflight: () => {
      const result = preflightResult();
      return AsyncResult.isSuccess(result) ? result.value : undefined;
    },
    preflightPending: () => preflightResult().waiting,
    preflightError: () => {
      const result = preflightResult();
      return AsyncResult.isFailure(result) && !Cause.hasInterruptsOnly(result.cause)
        ? preflightFailureMessage(Cause.squash(result.cause))
        : "";
    },
  };
}

type PreflightRequest = { projectId: string; input: EffectApiTypes.ExportInput };
type PreflightContext = PreflightRequest & { dirty: boolean; valid: boolean };

export function createPreflightState<R>(
  server: Pick<ServerState, "registry"> & { runtime: Atom.AtomRuntime<R> },
  preflightKey: Atom.Atom<string>,
  preflightRequest: (request: PreflightRequest) => Effect.Effect<ExportPreflight, unknown>,
) {
  const { registry, runtime } = server;
  const preflightIntent = Atom.keepAlive(
    Atom.make<{ mode: "automatic" } | { mode: "submission" | "checked"; key?: string }>({
      mode: "automatic",
    }),
  );
  const automaticPreflight = Atom.keepAlive(
    runtime.atom<ExportPreflight | undefined, unknown>((get) => {
      const key = get(preflightKey);
      const intent = get(preflightIntent);
      let context: PreflightContext;
      try {
        context = JSON.parse(key) as PreflightContext;
      } catch (cause) {
        return Effect.fail(new Error("Invalid export preflight context.", { cause }));
      }
      if (
        !context.valid ||
        context.dirty ||
        intent.mode === "submission" ||
        (intent.mode === "checked" && intent.key === key)
      )
        return Effect.succeed<ExportPreflight | undefined>(undefined);
      return Effect.andThen(Effect.sleep(250), preflightRequest(context));
    }),
  );
  const preflightCommand = Atom.keepAlive(
    runtime.fn(
      (request: PreflightRequest & { key: string }, get): ReturnType<typeof preflightRequest> => {
        if (get(preflightKey) !== request.key) return Effect.interrupt;

        get.subscribe(preflightKey, (key) => {
          if (key !== request.key) registry.set(preflightCommand, Atom.Interrupt);
        });
        return preflightRequest(request);
      },
    ),
  );
  const resultAtom = Atom.make((get) => {
    const intent = get(preflightIntent);
    const result =
      intent.mode !== "automatic" && intent.key === get(preflightKey)
        ? get(preflightCommand)
        : get(automaticPreflight);

    return result.waiting
      ? AsyncResult.initial<ExportPreflight | undefined, unknown>(true)
      : result;
  });
  const suspendAutomaticPreflight = () => {
    registry.set(preflightIntent, { mode: "submission" });

    registry.get(automaticPreflight);
    registry.set(preflightCommand, Atom.Reset);
  };
  const freshPreflight = (request: PreflightRequest) =>
    Effect.suspend(() => {
      const key = registry.get(preflightKey);
      registry.set(preflightIntent, { mode: "submission", key });
      registry.set(preflightCommand, { ...request, key });
      return readServerAtom(server, preflightCommand);
    });
  const cancelPreflight = () => {
    registry.set(preflightIntent, { mode: "checked", key: registry.get(preflightKey) });
    registry.get(automaticPreflight);
    registry.set(preflightCommand, Atom.Reset);
  };
  const retryPreflight = () => {
    if (registry.get(preflightIntent).mode === "submission") return;
    registry.set(preflightIntent, { mode: "automatic" });
    registry.refresh(automaticPreflight);
  };

  const finishPreflight = () => {
    const intent = registry.get(preflightIntent);
    if (intent.mode === "submission")
      registry.set(preflightIntent, { mode: "checked", key: intent.key });
  };
  return {
    resultAtom,
    finishPreflight,
    suspendAutomaticPreflight,
    freshPreflight,
    cancelPreflight,
    retryPreflight,
  };
}
