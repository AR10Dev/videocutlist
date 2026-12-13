import { Effect } from "effect";
import type { ServerState } from "../../app/server";
import type { ApiClient } from "../../api";
import type { Media } from "../../generated/effect-api";
import { maxAssetDurationMs } from "../preview/assets";

export function libraryThumbnail(server: ServerState, api: ApiClient, item: Media) {
  return server.runtime.atom(
    Effect.gen(function* () {
      const blob = yield* api.assetRequest(item.id, "thumbnails", {
        startMs: 0,
        durationMs: Math.max(1, Math.min(item.durationMs, maxAssetDurationMs)),
        count: 1,
        width: 240,
      });
      return yield* Effect.acquireRelease(
        Effect.try(() => URL.createObjectURL(blob)),
        (url) => Effect.sync(() => URL.revokeObjectURL(url)),
      );
    }),
  );
}
