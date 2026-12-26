import type { NativeMediaApiClient } from "../../api";
import type * as EffectApiTypes from "../../generated/effect-api";
import { Cause, Effect } from "effect";
import type { Scope } from "effect/Scope";
import type { Segment } from "../segments/model";

export type Media = EffectApiTypes.Media;

export type PreviewDiagnostics = {
  cache: string;
  requestId: string;
  startMs: number;
  durationMs: number;
  offsetMs: number;
  elapsedMs: number;
};

export type PreviewPlaybackMode =
  | "whole-media"
  | "active-segment"
  | "active-segment-loop"
  | "ordered-segments";

export type PreviewRange = { startMs: number; endMs: number };

export const previewRange = (
  mode: PreviewPlaybackMode,
  durationMs: number,
  activeSegment?: Segment,
  segments: Segment[] = [],
  orderedIndex = 0,
): PreviewRange => {
  if (mode === "whole-media") return { startMs: 0, endMs: durationMs };
  if (mode === "active-segment" || mode === "active-segment-loop")
    return activeSegment
      ? { startMs: activeSegment.startMs, endMs: activeSegment.endMs }
      : { startMs: 0, endMs: durationMs };
  const segment = segments[orderedIndex];
  return segment
    ? { startMs: segment.startMs, endMs: segment.endMs }
    : { startMs: 0, endMs: durationMs };
};

const previewMime = 'video/mp4; codecs="avc1.42C01F, mp4a.40.2"';

export const clampMediaPosition = (positionMs: number, durationMs: number) =>
  Math.max(0, Math.min(durationMs, Math.round(Number.isFinite(positionMs) ? positionMs : 0)));

export const parseTimecode = (value: string) => {
  const match = /^(?:(\d+):)?(\d+):(\d{2})\.(\d{3})$/.exec(value.trim());
  if (!match || Number(match[3]) > 59 || (match[1] !== undefined && Number(match[2]) > 59))
    return undefined;
  const ms =
    Number(match[1] ?? 0) * 3600000 +
    Number(match[2]) * 60000 +
    Number(match[3]) * 1000 +
    Number(match[4]);
  return Number.isSafeInteger(ms) ? ms : undefined;
};

export const formatTime = (positionMs: number, durationMs: number) => {
  const ms = clampMediaPosition(positionMs, durationMs);
  const hours = Math.floor(ms / 3_600_000);
  const minutes = Math.floor(ms / 60_000) % 60;
  const seconds = Math.floor(ms / 1000) % 60;
  return `${hours ? `${String(hours).padStart(2, "0")}:` : ""}${String(minutes).padStart(2, "0")}:${String(seconds).padStart(2, "0")}.${String(ms % 1000).padStart(3, "0")}`;
};

export const watchedMediaPosition = (
  previewStartMs: number,
  currentTimeSeconds: number,
  durationMs: number,
) => clampMediaPosition(previewStartMs + currentTimeSeconds * 1000, durationMs);

export function browserSupportsPreview() {
  return typeof MediaSource !== "undefined" && MediaSource.isTypeSupported(previewMime);
}

export function canStreamPreview() {
  if (!browserSupportsPreview()) return false;
  const missing = window.VIDEOCUTLIST_CONFIG?.desktop?.tools?.missing;
  return !missing?.some((name) => ["libx264", "aac", "fps", "scale", "pad"].includes(name));
}

const headersToDiagnostics = (headers: Headers, elapsedMs: number): PreviewDiagnostics => ({
  cache: headers.get("X-Preview-Cache") ?? "unknown",
  requestId: headers.get("X-Request-ID") ?? "unknown",
  startMs: Number(headers.get("X-Preview-Start") ?? 0),
  durationMs: Number(headers.get("X-Preview-Duration") ?? 0),
  offsetMs: Number(headers.get("X-Preview-Offset") ?? 0),
  elapsedMs,
});

export function observePreviewPlayer(
  player: HTMLVideoElement,
  observe: (
    event: "position" | "ended" | "playing" | "pause" | "ready" | "emptied" | "error" | "waiting",
  ) => void,
) {
  return Effect.acquireRelease(
    Effect.sync(() => {
      let active = true;
      let seeking = false;
      const listeners: Array<[string, EventListener]> = [];
      const listen = (name: string, f: () => void) => {
        const listener = () => {
          if (active) f();
        };
        player.addEventListener(name, listener);
        listeners.push([name, listener]);
      };
      listen("seeking", () => {
        seeking = true;
      });
      listen("seeked", () => {
        seeking = false;
      });
      listen("timeupdate", () => {
        if (!seeking) observe("position");
      });
      for (const event of ["ended", "playing", "pause", "emptied", "error", "waiting"] as const) {
        listen(event, () => observe(event));
      }
      listen("loadeddata", () => observe("ready"));
      return () => {
        active = false;
        listeners.forEach(([name, listener]) => player.removeEventListener(name, listener));
      };
    }),
    (release) => Effect.sync(release),
  );
}

export const previewMediaRequest =
  (api: NativeMediaApiClient, mediaId: string, params: URLSearchParams) => (signal: AbortSignal) =>
    api.mediaRequest(`media/${encodeURIComponent(mediaId)}/preview?${params}`, { signal });

export function streamPreview(
  video: HTMLVideoElement,
  request: (signal: AbortSignal) => Promise<Response>,
  onDiagnostics: (diagnostics: PreviewDiagnostics) => void,
  onError: (error: Error) => void,
  shouldPlay: () => boolean = () => true,
  nextRequest?: (endMs: number) => ((signal: AbortSignal) => Promise<Response>) | undefined,
): Effect.Effect<void, never, Scope> {
  const failure = (message: string) =>
    new Error(
      message.includes("not supported")
        ? message
        : `${message} Timeline markers remain available for editing.`,
    );
  let disposed = false;
  return Effect.gen(function* () {
    yield* Effect.addFinalizer(() =>
      Effect.sync(() => {
        disposed = true;
      }),
    );
    yield* Effect.scoped(
      Effect.gen(function* () {
        const mediaSource = yield* Effect.try({
          try: () => new MediaSource(),
          catch: () => failure("Preview is not supported by this browser."),
        });
        const objectURL = yield* Effect.acquireRelease(
          Effect.try({
            try: () => URL.createObjectURL(mediaSource),
            catch: () => failure("Preview could not be started. Try again."),
          }),
          (objectURL) =>
            Effect.sync(() => {
              if (video.src === objectURL) {
                video.removeAttribute("src");
                video.load();
              }
              URL.revokeObjectURL(objectURL);
            }),
        );
        yield* Effect.try({
          try: () => {
            video.src = objectURL;
          },
          catch: () => failure("Preview could not be started. Try again."),
        });
        const sourceBuffer = yield* Effect.callback<SourceBuffer, Error>((resume) => {
          const open = () => {
            try {
              resume(Effect.succeed(mediaSource.addSourceBuffer(previewMime)));
            } catch {
              resume(Effect.fail(failure("Preview is not supported by this browser.")));
            }
          };
          mediaSource.addEventListener("sourceopen", open, { once: true });
          return Effect.sync(() => mediaSource.removeEventListener("sourceopen", open));
        });
        let completed = false;
        let seekApplied = false;
        let previewOffsetMs = 0;
        const queued: Uint8Array<ArrayBuffer>[] = [];
        let signalFailure: (message: string) => void = () => undefined;
        const appendNext = () => {
          if (disposed || sourceBuffer.updating) return;
          if (queued.length === 0) {
            if (completed && mediaSource.readyState === "open") {
              try {
                mediaSource.endOfStream();
              } catch {
                signalFailure("Preview could not be completed. Try again.");
              }
            }
            return;
          }
          try {
            sourceBuffer.appendBuffer(queued.shift()!);
          } catch {
            signalFailure("Preview data could not be played. Try again.");
          }
        };
        const updateEnd = () => {
          if (disposed) return;
          if (!seekApplied) {
            const target = previewOffsetMs / 1000;
            const buffered = sourceBuffer.buffered;
            for (let index = 0; !buffered || index < buffered.length; index += 1) {
              if (!buffered || (buffered.start(index) <= target && target <= buffered.end(index))) {
                seekApplied = true;
                video.currentTime = target;
                if (shouldPlay())
                  void video.play().catch(() => {
                    if (!disposed)
                      onError(
                        failure(
                          "Playback could not start. Wait for the preview to load and try again.",
                        ),
                      );
                  });
                break;
              }
            }
          }
          appendNext();
        };
        yield* Effect.acquireRelease(
          Effect.sync(() => {
            sourceBuffer.addEventListener("updateend", updateEnd);
            sourceBuffer.addEventListener("error", sourceError);
          }),
          () =>
            Effect.sync(() => {
              sourceBuffer.removeEventListener("updateend", updateEnd);
              sourceBuffer.removeEventListener("error", sourceError);
            }),
        );
        function sourceError() {
          signalFailure("Preview data could not be played. Try again.");
        }
        const readWindow = (windowRequest: typeof request) =>
          Effect.gen(function* () {
            const started = performance.now();

            const response = yield* Effect.tryPromise({
              try: async (signal) => {
                const response = await windowRequest(signal);
                if (disposed || signal.aborted)
                  await response.body?.cancel().catch(() => undefined);
                return response;
              },
              catch: () => failure("Preview data could not be read. Try again."),
            });
            const reader = yield* Effect.acquireRelease(
              Effect.sync(() => response.body?.getReader()),
              (reader) =>
                Effect.promise(async () => {
                  if (!reader) return;
                  await reader.cancel().catch(() => undefined);
                  reader.releaseLock();
                }),
            );
            if (!response.ok)
              return yield* Effect.fail(failure("Preview request failed. Try again."));
            if (!reader)
              return yield* Effect.fail(failure("Preview returned no playable data. Try again."));
            const diagnostics = headersToDiagnostics(
              response.headers,
              Math.round(performance.now() - started),
            );
            return { reader, diagnostics };
          });
        const streaming = Effect.gen(function* () {
          let windowRequest: typeof request | undefined = request;
          let initial: PreviewDiagnostics | undefined;
          let endMs = 0;
          while (windowRequest) {
            const currentRequest = windowRequest;
            yield* Effect.scoped(
              Effect.gen(function* () {
                const { reader, diagnostics } = yield* readWindow(currentRequest);
                const previousEndMs = endMs;
                endMs = diagnostics.startMs + diagnostics.durationMs;
                if (endMs <= previousEndMs)
                  return yield* Effect.fail(
                    failure("Preview returned a non-advancing window. Try again."),
                  );
                if (!initial) {
                  initial = diagnostics;
                  previewOffsetMs = diagnostics.offsetMs;
                } else {
                  sourceBuffer.timestampOffset = (diagnostics.startMs - initial.startMs) / 1000;
                }
                if (!disposed)
                  onDiagnostics({
                    ...diagnostics,
                    startMs: initial.startMs,
                    durationMs: endMs - initial.startMs,
                    offsetMs: initial.offsetMs,
                  });
                while (true) {
                  const next = yield* Effect.tryPromise({
                    try: () => reader.read(),
                    catch: () => failure("Preview data could not be read. Try again."),
                  });
                  if (next.done) break;
                  queued.push(next.value);
                  appendNext();
                }
                while (sourceBuffer.updating || queued.length > 0) yield* Effect.sleep(10);
              }),
            );

            while (
              nextRequest &&
              (!shouldPlay() || (endMs - initial!.startMs) / 1000 - video.currentTime > 8)
            )
              yield* Effect.sleep(100);
            windowRequest = nextRequest?.(endMs);
            if (windowRequest && video.currentTime > 30) {
              sourceBuffer.remove(0, video.currentTime - 30);
              while (sourceBuffer.updating) yield* Effect.sleep(10);
            }
          }
          completed = true;
          appendNext();
          return yield* Effect.never;
        });
        const failureEvents = Effect.callback<never, Error>((resume) => {
          signalFailure = (message) => resume(Effect.fail(failure(message)));
          return Effect.sync(() => {
            signalFailure = () => undefined;
          });
        });
        return yield* Effect.raceFirst(streaming, failureEvents);
      }),
    ).pipe(
      Effect.catchCause((cause) =>
        Effect.sync(() => {
          if (!disposed && !Cause.hasInterrupts(cause)) {
            const error = Cause.squash(cause);
            onError(
              error instanceof Error
                ? error
                : failure("Preview data could not be read. Try again."),
            );
          }
        }),
      ),
    );
  });
}
