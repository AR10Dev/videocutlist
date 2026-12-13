import { expect, it } from "@effect/vitest";
import { Effect } from "effect";
import { createApiClient } from "./api";

it("cancels a rejected media body instead of treating it as a thumbnail", async () => {
  let cancelled = false;
  const body = new ReadableStream({
    cancel() {
      cancelled = true;
    },
  });
  const api = createApiClient(
    { serverBaseUrl: "https://example.test/backend", authentication: { type: "none" } },
    async () => new Response(body, { status: 404 }),
  );
  await expect(Effect.runPromise(api.assetRequest("video", "thumbnails", {}))).rejects.toThrow(
    "Thumbnail request failed.",
  );
  expect(cancelled).toBe(true);
});
