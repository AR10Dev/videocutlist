import * as Effect from "effect/Effect";
import { readServerAtom, type ServerState } from "../../app/server";
import type { Media } from "../preview/model";

export function frameNavigation(server: ServerState) {
  let window: { etag: string; kind: string; times: readonly number[] } | undefined;
  return async (
    media: Media,
    positionMs: number,
    direction: -1 | 1,
    kind: "frame" | "keyframe",
  ) => {
    const adjacent = (times: readonly number[]) =>
      direction < 0
        ? times.findLast((time) => time < positionMs)
        : times.find((time) => time > positionMs);
    if (
      window?.etag === media.etag &&
      window.kind === kind &&
      positionMs >= (window.times[0] ?? Infinity) &&
      positionMs <= (window.times.at(-1) ?? -1)
    ) {
      const time = adjacent(window.times);
      if (time !== undefined) return time;
    }
    const query = server.generatedApi.query("default", "getFrameWindow", {
      params: { mediaId: media.id },
      query: { positionMs, kind, sourceFingerprint: media.etag },
      timeToLive: "0 seconds",
    });
    const { timestamps } = await Effect.runPromise(readServerAtom(server, query));
    window = { etag: media.etag, kind, times: timestamps };
    return adjacent(timestamps);
  };
}
